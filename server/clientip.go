package main

import (
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// proxyResolver 决定「客户端 IP」怎么取。
// 默认不信任任何转发头：只有 TCP 对端落在 TRUSTED_PROXIES 的 CIDR 内时才解析
// X-Forwarded-For，并且从右往左取第一个非可信地址（最右侧可信链的下一跳）。
// 这样外部直接打进来的请求无法通过伪造 X-Forwarded-For 改变限流 key。
type proxyResolver struct {
	trusted []*net.IPNet
}

func newProxyResolver(raw string) proxyResolver {
	var trusted []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			// 允许写单个 IP，自动补全为 /32 或 /128。
			if ip := net.ParseIP(entry); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				if _, network, err := net.ParseCIDR(entry + "/" + strconv.Itoa(bits)); err == nil {
					trusted = append(trusted, network)
				}
			}
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			trusted = append(trusted, network)
		}
	}
	return proxyResolver{trusted: trusted}
}

func proxyResolverFromEnv() proxyResolver {
	return newProxyResolver(os.Getenv("TRUSTED_PROXIES"))
}

func (p proxyResolver) isTrusted(ip string) bool {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, network := range p.trusted {
		if network.Contains(parsed) {
			return true
		}
	}
	return false
}

// clientIP 返回用于限流与审计的客户端地址。
func (p proxyResolver) clientIP(r *http.Request) string {
	remote := remoteIP(r.RemoteAddr)
	if len(p.trusted) == 0 || !p.isTrusted(remote) {
		// 没有配置可信代理，或对端本身不可信：转发头一律忽略。
		return remote
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			if p.isTrusted(candidate) {
				continue
			}
			return candidate
		}
		// 整条链都是可信代理：退化为最左侧。
		if first := strings.TrimSpace(parts[0]); first != "" {
			return first
		}
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}
	return remote
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

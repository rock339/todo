package main

import (
	"net/http"
	"strings"
)

// corsPolicy is built from CORS_ALLOWED_ORIGINS (comma separated).
// Empty means same-origin only: no CORS headers are emitted for cross-site calls.
type corsPolicy struct {
	allowed  map[string]struct{}
	wildcard bool
}

func parseCORSOrigins(raw string) corsPolicy {
	policy := corsPolicy{allowed: map[string]struct{}{}}
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(part)
		if origin == "" {
			continue
		}
		if origin == "*" {
			policy.wildcard = true
			continue
		}
		policy.allowed[strings.TrimRight(origin, "/")] = struct{}{}
	}
	return policy
}

func (p corsPolicy) originAllowed(origin string) bool {
	if origin == "" {
		return false
	}
	if p.wildcard {
		return true
	}
	_, ok := p.allowed[strings.TrimRight(origin, "/")]
	return ok
}

func withCORS(next http.Handler, policy corsPolicy) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		header := w.Header()
		header.Add("Vary", "Origin")
		if origin != "" && policy.originAllowed(origin) {
			header.Set("Access-Control-Allow-Origin", origin)
			header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			header.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
			header.Set("Access-Control-Max-Age", "86400")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && !policy.originAllowed(origin) {
				// 未命中白名单的预检直接失败，避免浏览器继续发送真实请求。
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

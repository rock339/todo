package main

import (
	"compress/gzip"
	"net/http"
	"strings"
)

// contentSecurityPolicy 允许应用自身资源、内联样式（React 的行内 style）与同源 API，
// 同时禁止被 iframe 嵌套与执行外部脚本。
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"manifest-src 'self'; " +
	"worker-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// withSecurityHeaders 为所有响应补上基础安全头；配合反向代理使用时也不冲突。
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

// shouldGzip 只压缩文本类响应；图片等已压缩内容再压没有收益。
func shouldGzip(contentType string) bool {
	contentType = strings.ToLower(contentType)
	switch {
	case strings.HasPrefix(contentType, "text/"):
		return true
	case strings.HasPrefix(contentType, "application/json"):
		return true
	case strings.HasPrefix(contentType, "application/javascript"):
		return true
	case strings.HasPrefix(contentType, "application/manifest+json"):
		return true
	case strings.HasPrefix(contentType, "image/svg+xml"):
		return true
	}
	return false
}

// gzipResponseWriter 在真正写响应时根据已设置的 Content-Type 决定是否压缩，
// 这样静态文件与 JSON 走同一条中间件，无需预先缓冲整个响应。
type gzipResponseWriter struct {
	http.ResponseWriter
	gz        *gzip.Writer
	decided   bool
	compress  bool
	wroteBody bool
}

func (w *gzipResponseWriter) decide(code int) {
	if w.decided {
		return
	}
	w.decided = true
	header := w.Header()
	// 204/304 无响应体；206 是 Range 响应，压缩会破坏语义。
	if code < 200 || code == http.StatusNoContent ||
		code == http.StatusNotModified || code == http.StatusPartialContent {
		return
	}
	if header.Get("Content-Encoding") == "" && shouldGzip(header.Get("Content-Type")) {
		w.compress = true
		header.Del("Content-Length")
		header.Set("Content-Encoding", "gzip")
		header.Add("Vary", "Accept-Encoding")
	}
}

func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.decided {
		return
	}
	w.decide(code)
	w.ResponseWriter.WriteHeader(code)
}

func (w *gzipResponseWriter) Write(data []byte) (int, error) {
	if !w.decided {
		w.decide(http.StatusOK)
		if w.compress {
			w.ResponseWriter.WriteHeader(http.StatusOK)
		}
		// 未压缩时不显式 WriteHeader，保留 net/http 对未知类型的 Content-Type 嗅探。
	}
	w.wroteBody = true
	if w.compress {
		return w.gz.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

// withGzip 对带 Accept-Encoding: gzip 的请求压缩文本响应。
// HEAD 与 Range 请求直接放行，避免内容长度与分段语义错乱。
func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			r.Header.Get("Range") != "" ||
			!strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		gz := gzip.NewWriter(w)
		wrapped := &gzipResponseWriter{ResponseWriter: w, gz: gz}
		defer func() {
			if wrapped.compress && wrapped.wroteBody {
				_ = gz.Close()
			}
		}()
		next.ServeHTTP(wrapped, r)
	})
}

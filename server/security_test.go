package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// 登录限流/锁定、邮箱验证与 CORS 白名单的测试。

type captureSender struct {
	mu    sync.Mutex
	to    []string
	links []string
}

func (c *captureSender) SendVerification(to, link string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.to = append(c.to, to)
	c.links = append(c.links, link)
	return nil
}

func (c *captureSender) lastLink(t *testing.T) string {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.links) == 0 {
		t.Fatalf("no verification email sent")
	}
	return c.links[len(c.links)-1]
}

func tokenFromLink(t *testing.T, link string) string {
	t.Helper()
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatalf("parse verification link %q: %v", link, err)
	}
	token := parsed.Query().Get("token")
	if token == "" {
		t.Fatalf("verification link missing token: %s", link)
	}
	return token
}

func newTestServerWithSender(t *testing.T, sender EmailSender, corsOrigins string) *httptest.Server {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "todo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	srv := httptest.NewServer(newHandlerWith(store, t.TempDir(), sender, "http://example.test", parseCORSOrigins(corsOrigins)))
	t.Cleanup(func() {
		srv.Close()
		store.Close()
	})
	return srv
}

func defaultSettings() Settings {
	return Settings{
		SiteName:          "测试站点",
		AllowRegistration: true,
		SessionDays:       30,
		MaxLoginAttempts:  5,
		LockoutMinutes:    15,
	}
}

func TestEmailVerificationFlow(t *testing.T) {
	sender := &captureSender{}
	srv := newTestServerWithSender(t, sender, "")
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")

	// 管理员在初始化时已视为已验证。
	if admin.User == nil || !admin.User.EmailVerified {
		t.Fatalf("admin should be verified: %+v", admin.User)
	}

	registerUser(t, base, "user@example.com", "password123")
	link := sender.lastLink(t)
	if !strings.Contains(link, "http://example.test/verify?token=") {
		t.Fatalf("unexpected verification link: %s", link)
	}
	token := tokenFromLink(t, link)

	status, raw := doAuth(t, base, "/api/auth/verify-email", map[string]string{"token": token}, "")
	if status != http.StatusOK {
		t.Fatalf("verify status = %d body=%s", status, raw)
	}
	var verified struct {
		User *User `json:"user"`
	}
	if err := json.Unmarshal(raw, &verified); err != nil {
		t.Fatalf("decode verify: %v", err)
	}
	if verified.User == nil || !verified.User.EmailVerified {
		t.Fatalf("user not verified: %+v", verified.User)
	}

	// Token 单次使用。
	if status, _ := doAuth(t, base, "/api/auth/verify-email", map[string]string{"token": token}, ""); status != http.StatusNotFound {
		t.Fatalf("reused token status = %d, want 404", status)
	}
	// 非法 token。
	if status, _ := doAuth(t, base, "/api/auth/verify-email", map[string]string{"token": "nope"}, ""); status != http.StatusNotFound {
		t.Fatalf("invalid token status = %d, want 404", status)
	}

	// 已通过验证的账号再申请重发会冲突。
	userToken := loginAs(t, base, "user@example.com", "password123").Token
	if status, raw := doAuth(t, base, "/api/auth/verification/resend", nil, userToken); status != http.StatusConflict {
		t.Fatalf("resend verified status = %d body=%s", status, raw)
	} else if body := decodeAPIError(t, raw); body.Code != "ALREADY_VERIFIED" {
		t.Fatalf("code = %q", body.Code)
	}

	// 管理员列表能看到验证状态。
	var page struct {
		Users []User `json:"users"`
	}
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/users?query=user@example.com", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("admin users status = %d body=%s", status, raw)
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	if len(page.Users) != 1 || !page.Users[0].EmailVerified {
		t.Fatalf("admin users missing verified flag: %+v", page.Users)
	}
}

func TestEmailVerificationRequiredForSync(t *testing.T) {
	sender := &captureSender{}
	srv := newTestServerWithSender(t, sender, "")
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	userToken := registerUser(t, base, "user@example.com", "password123")

	// 默认不要求验证，同步可用。
	if status, _ := doSync(t, base, userToken, SyncRequest{Cursor: 0, BatchID: "before"}); status != http.StatusOK {
		t.Fatalf("sync before enabling verification status = %d", status)
	}

	settings := defaultSettings()
	settings.RequireEmailVerification = true
	if status, raw := doJSON(t, http.MethodPut, base+"/api/admin/settings", settings, admin.Token); status != http.StatusOK {
		t.Fatalf("enable verification status = %d body=%s", status, raw)
	}

	// 未验证账号同步被拒绝，但可以重发验证邮件。
	status, raw := doJSON(t, http.MethodPost, base+"/api/sync",
		SyncRequest{Cursor: 0, BatchID: "blocked"}, userToken)
	if status != http.StatusForbidden {
		t.Fatalf("unverified sync status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "EMAIL_NOT_VERIFIED" {
		t.Fatalf("code = %q", body.Code)
	}
	if status, raw := doAuth(t, base, "/api/auth/verification/resend", nil, userToken); status != http.StatusAccepted {
		t.Fatalf("resend status = %d body=%s", status, raw)
	}
	token := tokenFromLink(t, sender.lastLink(t))
	if status, _ := doAuth(t, base, "/api/auth/verify-email", map[string]string{"token": token}, ""); status != http.StatusOK {
		t.Fatalf("verify status = %d", status)
	}
	if status, _ := doSync(t, base, userToken, SyncRequest{Cursor: 0, BatchID: "after"}); status != http.StatusOK {
		t.Fatalf("verified sync status = %d", status)
	}

	// 管理员账号在开启验证后仍然可以正常调用后台。
	if status, _ := doJSON(t, http.MethodGet, base+"/api/admin/stats", nil, admin.Token); status != http.StatusOK {
		t.Fatalf("admin stats status = %d", status)
	}
}

func TestLoginLockoutAndAdminUnlock(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	registerUser(t, base, "user@example.com", "password123")

	for attempt := 1; attempt <= 4; attempt++ {
		status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
			"email": "user@example.com", "password": "wrong-password",
		}, "")
		if status != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", attempt, status)
		}
	}
	// 第 5 次失败触发锁定。
	status, raw := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "user@example.com", "password": "wrong-password",
	}, "")
	if status != http.StatusTooManyRequests {
		t.Fatalf("lock status = %d body=%s, want 429", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "ACCOUNT_LOCKED" {
		t.Fatalf("lock code = %q", body.Code)
	}
	// 锁定期间即使密码正确也拒绝。
	if status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "user@example.com", "password": "password123",
	}, ""); status != http.StatusTooManyRequests {
		t.Fatalf("correct password while locked status = %d", status)
	}

	// 管理员重置密码会解锁。
	var page struct {
		Users []User `json:"users"`
	}
	_, raw = doJSON(t, http.MethodGet, base+"/api/admin/users?query=user@example.com", nil, admin.Token)
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	if len(page.Users) != 1 {
		t.Fatalf("user not found: %+v", page.Users)
	}
	if status, _ := doAuth(t, base, "/api/admin/users/"+page.Users[0].ID+"/password",
		map[string]string{"password": "resetpass123"}, admin.Token); status != http.StatusOK {
		t.Fatalf("admin reset status = %d", status)
	}
	loginAs(t, base, "user@example.com", "resetpass123")

	// 成功登录会清零失败计数：再失败 4 次后仍能登录。
	for attempt := 1; attempt <= 4; attempt++ {
		if status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
			"email": "user@example.com", "password": "wrong-password",
		}, ""); status != http.StatusUnauthorized {
			t.Fatalf("post-reset attempt %d status = %d", attempt, status)
		}
	}
	loginAs(t, base, "user@example.com", "resetpass123")
}

func TestLoginIPRateLimit(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	ensureAdmin(t, base)

	// 未知邮箱不会触发账号锁定，但会消耗 IP 配额（20 次 / 5 分钟）。
	for attempt := 1; attempt <= 20; attempt++ {
		email := fmt.Sprintf("ghost%d@example.com", attempt)
		status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
			"email": email, "password": "password123",
		}, "")
		if status != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", attempt, status)
		}
	}
	status, raw := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "another-ghost@example.com", "password": "password123",
	}, "")
	if status != http.StatusTooManyRequests {
		t.Fatalf("rate limit status = %d body=%s, want 429", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "TOO_MANY_REQUESTS" && body.Code != "ACCOUNT_LOCKED" {
		t.Fatalf("code = %q", body.Code)
	}
}

func TestCORSWhitelist(t *testing.T) {
	// 默认不配置白名单：跨域预检被拒绝。
	srv := newTestServer(t)
	status, _ := preflight(t, srv.URL, "https://evil.example")
	if status != http.StatusForbidden {
		t.Fatalf("default cross-origin preflight status = %d, want 403", status)
	}

	t.Setenv("CORS_ALLOWED_ORIGINS", "*")
	wildcard := newTestServer(t)
	status, headers := preflightWithHeaders(t, wildcard.URL, "https://evil.example")
	if status != http.StatusNoContent {
		t.Fatalf("wildcard preflight status = %d", status)
	}
	if headers.Get("Access-Control-Allow-Origin") != "https://evil.example" {
		t.Fatalf("wildcard allow-origin = %q", headers.Get("Access-Control-Allow-Origin"))
	}

	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.com, https://admin.example.com")
	allowlist := newTestServer(t)
	status, headers = preflightWithHeaders(t, allowlist.URL, "https://app.example.com")
	if status != http.StatusNoContent || headers.Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("allowlist preflight = %d %q", status, headers.Get("Access-Control-Allow-Origin"))
	}
	if status, _ := preflight(t, allowlist.URL, "https://evil.example"); status != http.StatusForbidden {
		t.Fatalf("non-allowlisted preflight status = %d, want 403", status)
	}
}

func preflight(t *testing.T, base, origin string) (int, http.Header) {
	t.Helper()
	return preflightWithHeaders(t, base, origin)
}

func preflightWithHeaders(t *testing.T, base, origin string) (int, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodOptions, base+"/api/sync", nil)
	if err != nil {
		t.Fatalf("new preflight: %v", err)
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Access-Control-Request-Method", "POST")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, res.Header.Clone()
}

package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// 密码长度、最后管理员并发保护、HTTP 安全头/压缩/缓存的回归测试。

func TestPasswordLengthLimit(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	// 初始化管理员时超长密码必须被拒绝，而不是触发 bcrypt 错误变成 500。
	tooLong := strings.Repeat("密", 30) // 90 字节
	status, raw := doAuth(t, base, "/api/setup/init", map[string]string{
		"email": "admin@example.com", "password": tooLong, "siteName": "测试",
	}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("setup with long password status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("setup code = %q, want PASSWORD_TOO_LONG", body.Code)
	}

	setupAdmin(t, base, "admin@example.com", "password123")

	status, raw = doAuth(t, base, "/api/auth/register", map[string]string{
		"email": "long@example.com", "password": tooLong,
	}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("register with long password status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("register code = %q, want PASSWORD_TOO_LONG", body.Code)
	}

	// 恰好 72 字节（24 个中文字符）仍可用。
	exact := strings.Repeat("密", 24)
	if status, raw := doAuth(t, base, "/api/auth/register", map[string]string{
		"email": "exact@example.com", "password": exact,
	}, ""); status != http.StatusOK {
		t.Fatalf("register with 72-byte password status = %d body=%s", status, raw)
	}

	// 改密与管理员重置同样要返回 400，而不是 500。
	session := loginAs(t, base, "exact@example.com", exact)
	status, raw = doAuth(t, base, "/api/auth/password", map[string]string{
		"currentPassword": exact, "newPassword": tooLong,
	}, session.Token)
	if status != http.StatusBadRequest {
		t.Fatalf("change password status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("change password code = %q", body.Code)
	}

	// 登录时超长密码按凭据错误处理，不能 500。
	status, _ = doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "exact@example.com", "password": tooLong,
	}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("login with long password status = %d, want 401", status)
	}
}

func activeAdminCount(t *testing.T, store *Store) int {
	t.Helper()
	var count int
	if err := store.db.QueryRow(
		`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`,
	).Scan(&count); err != nil {
		t.Fatalf("count active admins: %v", err)
	}
	return count
}

func TestLastAdminProtectionSequentialAndConcurrent(t *testing.T) {
	t.Run("last admin cannot be demoted disabled or deleted", func(t *testing.T) {
		store, err := Open(filepath.Join(t.TempDir(), "todo.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		admin, _, err := store.SetupAdmin("only@example.com", "password123", "test", "test", "test")
		if err != nil {
			t.Fatal(err)
		}
		userRole := RoleUser
		disabled := true
		if _, err := store.UpdateUser(admin, admin.ID, nil, &userRole, nil); !errors.Is(err, ErrCannotModifySelf) {
			t.Fatalf("self demote error = %v, want ErrCannotModifySelf", err)
		}
		// actor=nil 模拟另一个管理员；单管理员场景仍必须被最后管理员规则拦截。
		if _, err := store.UpdateUser(nil, admin.ID, nil, &userRole, nil); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("demote error = %v, want ErrLastAdmin", err)
		}
		if _, err := store.UpdateUser(nil, admin.ID, &disabled, nil, nil); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("disable error = %v, want ErrLastAdmin", err)
		}
		if err := store.DeleteUser(nil, admin.ID); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("delete error = %v, want ErrLastAdmin", err)
		}
		if activeAdminCount(t, store) != 1 {
			t.Fatal("admin row should be intact")
		}
	})

	cases := []struct {
		name   string
		action string
	}{
		{"concurrent demotions", "demote"},
		{"concurrent disables", "disable"},
		{"concurrent deletes", "delete"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := Open(filepath.Join(t.TempDir(), "todo.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			first, _, err := store.SetupAdmin("first@example.com", "password123", "test", "test", "test")
			if err != nil {
				t.Fatal(err)
			}
			secondUser, _, err := store.Register("second@example.com", "password123")
			if err != nil {
				t.Fatal(err)
			}
			adminRole := RoleAdmin
			if _, err := store.UpdateUser(first, secondUser.ID, nil, &adminRole, nil); err != nil {
				t.Fatal(err)
			}
			second, err := store.UserByID(secondUser.ID)
			if err != nil {
				t.Fatal(err)
			}

			start := make(chan struct{})
			errs := make(chan error, 2)
			var wg sync.WaitGroup
			for _, actor := range []*User{first, second} {
				actor := actor
				targetID := second.ID
				if actor.ID == second.ID {
					targetID = first.ID
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					switch tc.action {
					case "demote":
						userRole := RoleUser
						_, err := store.UpdateUser(actor, targetID, nil, &userRole, nil)
						errs <- err
					case "disable":
						disabled := true
						_, err := store.UpdateUser(actor, targetID, &disabled, nil, nil)
						errs <- err
					case "delete":
						errs <- store.DeleteUser(actor, targetID)
					}
				}()
			}
			close(start)
			wg.Wait()
			close(errs)

			var okCount, protected int
			for err := range errs {
				switch {
				case err == nil:
					okCount++
				case errors.Is(err, ErrLastAdmin):
					protected++
				default:
					t.Fatalf("unexpected concurrent error: %v", err)
				}
			}
			if okCount != 1 || protected != 1 {
				t.Fatalf("successes=%d protected=%d, want 1/1", okCount, protected)
			}
			if got := activeAdminCount(t, store); got != 1 {
				t.Fatalf("active admins = %d, want 1", got)
			}
			// 删除成功的一侧必须连同会话一起清理，不能留下孤儿数据。
			var orphan int
			if err := store.db.QueryRow(
				`SELECT COUNT(*) FROM sessions WHERE user_id NOT IN (SELECT id FROM users)`,
			).Scan(&orphan); err != nil {
				t.Fatal(err)
			}
			if orphan != 0 {
				t.Fatalf("orphan sessions = %d", orphan)
			}
		})
	}
}

func getWithEncoding(t *testing.T, target, acceptEncoding string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Accept-Encoding", acceptEncoding)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if res.Header.Get("Content-Encoding") == "gzip" {
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		defer reader.Close()
		raw, err = io.ReadAll(reader)
		if err != nil {
			t.Fatalf("gunzip body: %v", err)
		}
	}
	return res, string(raw)
}

func TestHTTPHardeningHeadersCompressionAndCache(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	index := "<!doctype html><html><head><title>t</title></head><body>hello-index</body></html>"
	asset := strings.Repeat("console.log('asset');\n", 200)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app-abc123.js"), []byte(asset), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := Open(filepath.Join(t.TempDir(), "todo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	srv := httptest.NewServer(newHandler(store, dir))
	defer srv.Close()

	// 首页：安全头 + 可压缩的 HTML。
	res, body := getWithEncoding(t, srv.URL+"/", "gzip")
	if body != index {
		t.Fatalf("index body mismatch: %q", body)
	}
	if got := res.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("index Content-Encoding = %q, want gzip", got)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing X-Content-Type-Options")
	}
	if res.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing X-Frame-Options")
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("unexpected CSP: %q", csp)
	}

	// 哈希资源：gzip + 强缓存，内容完整。
	res, body = getWithEncoding(t, srv.URL+"/assets/app-abc123.js", "gzip")
	if body != asset {
		t.Fatalf("asset body mismatch: got %d bytes", len(body))
	}
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("asset should be gzipped")
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("asset Cache-Control = %q, want immutable", cc)
	}

	// 明确不支持 gzip 时不压缩。
	res, _ = getWithEncoding(t, srv.URL+"/assets/app-abc123.js", "identity")
	if got := res.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("identity request Content-Encoding = %q, want empty", got)
	}

	// JSON 接口同样压缩。
	res, body = getWithEncoding(t, srv.URL+"/api/health", "gzip")
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("health should be gzipped")
	}
	if !strings.Contains(body, `"ok":true`) {
		t.Fatalf("health body = %q", body)
	}
}

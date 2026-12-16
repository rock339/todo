package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func openHardeningStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "hardening.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func createTwoAdmins(t *testing.T, store *Store) (*User, *User) {
	t.Helper()
	first, _, err := store.SetupAdmin("admin-a@example.com", "password123", "测试", "", "")
	if err != nil {
		t.Fatalf("setup admin a: %v", err)
	}
	second, _, err := store.Register("admin-b@example.com", "password123")
	if err != nil {
		t.Fatalf("register admin b: %v", err)
	}
	second, err = store.UpdateUser(first, second.ID, nil, ptr(RoleAdmin), nil)
	if err != nil {
		t.Fatalf("promote admin b: %v", err)
	}
	return first, second
}

func ptr[T any](value T) *T { return &value }

func TestPasswordLengthLimit(t *testing.T) {
	for _, valid := range []string{strings.Repeat("a", 72), strings.Repeat("密", 24)} {
		if _, err := hashPassword(valid); err != nil {
			t.Fatalf("hashPassword(%d bytes): %v", len(valid), err)
		}
	}
	for _, tooLong := range []string{strings.Repeat("a", 73), strings.Repeat("密", 25)} {
		if _, err := hashPassword(tooLong); !errors.Is(err, ErrPasswordTooLong) {
			t.Fatalf("hashPassword(%d bytes) error = %v, want ErrPasswordTooLong", len(tooLong), err)
		}
	}

	store := openHardeningStore(t)
	user, _, err := store.SetupAdmin("admin@example.com", "password123", "测试", "", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, _, err := store.Login(user.Email, strings.Repeat("a", 73), "", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("long login error = %v, want ErrInvalidCredentials", err)
	}
	if err := store.ChangePassword(user.ID, "password123", strings.Repeat("密", 25)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("long new password error = %v, want ErrPasswordTooLong", err)
	}
	if err := store.ChangePassword(user.ID, strings.Repeat("a", 73), "newpassword123"); !errors.Is(err, ErrInvalidPassword) {
		t.Fatalf("long current password error = %v, want ErrInvalidPassword", err)
	}
	if _, _, err := store.Register("long@example.com", strings.Repeat("a", 73)); !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("long registration error = %v, want ErrPasswordTooLong", err)
	}
}

func TestPasswordTooLongHTTPResponses(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	longPassword := strings.Repeat("密", 25)

	status, raw := doAuth(t, base, "/api/setup/init", map[string]string{
		"email": "admin@example.com", "password": longPassword,
	}, "")
	if status != http.StatusBadRequest {
		t.Fatalf("setup long password status = %d body=%s", status, raw)
	}
	if code := decodeAPIError(t, raw).Code; code != "PASSWORD_TOO_LONG" {
		t.Fatalf("setup error code = %q", code)
	}

	admin := setupAdmin(t, base, "admin@example.com", "password123")
	status, raw = doAuth(t, base, "/api/auth/register", map[string]string{
		"email": "long@example.com", "password": longPassword,
	}, "")
	if status != http.StatusBadRequest || decodeAPIError(t, raw).Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("register long password status = %d body=%s", status, raw)
	}

	registerUser(t, base, "user@example.com", "password123")
	status, raw = doJSON(t, http.MethodPost, base+"/api/auth/login", map[string]string{
		"email": "user@example.com", "password": strings.Repeat("a", 73),
	}, "")
	if status != http.StatusUnauthorized || decodeAPIError(t, raw).Code != "UNAUTHORIZED" {
		t.Fatalf("long login status = %d body=%s", status, raw)
	}

	status, raw = doJSON(t, http.MethodPost, base+"/api/auth/password", map[string]string{
		"currentPassword": "password123", "newPassword": longPassword,
	}, admin.Token)
	if status != http.StatusBadRequest || decodeAPIError(t, raw).Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("change password status = %d body=%s", status, raw)
	}

	var users struct {
		Users []User `json:"users"`
	}
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/users?query=user@example.com", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("list users status = %d body=%s", status, raw)
	}
	if err := json.Unmarshal(raw, &users); err != nil || len(users.Users) != 1 {
		t.Fatalf("decode users: %v raw=%s", err, raw)
	}
	status, raw = doJSON(t, http.MethodPost,
		base+"/api/admin/users/"+users.Users[0].ID+"/password",
		map[string]string{"password": longPassword}, admin.Token)
	if status != http.StatusBadRequest || decodeAPIError(t, raw).Code != "PASSWORD_TOO_LONG" {
		t.Fatalf("admin reset long password status = %d body=%s", status, raw)
	}
}

func TestPasswordResetResolutionConcurrent(t *testing.T) {
	store := openHardeningStore(t)
	admin, _, err := store.SetupAdmin("admin@example.com", "password123", "测试", "", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	user, _, err := store.Register("user@example.com", "password123")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	created, err := store.CreateResetRequest(user.Email)
	if err != nil || !created {
		t.Fatalf("create reset request created=%v err=%v", created, err)
	}
	requests, _, err := store.ListResetRequests("pending", 10, 0)
	if err != nil || len(requests) != 1 {
		t.Fatalf("list reset requests: len=%d err=%v", len(requests), err)
	}

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i, password := range []string{"reset-pass-a", "reset-pass-b"} {
		go func(index int, newPassword string) {
			defer wg.Done()
			<-start
			_, err := store.ResolveResetRequest(requests[0].ID, newPassword, admin.ID)
			errs[index] = err
		}(i, password)
	}
	close(start)
	wg.Wait()

	successes := 0
	conflicts := 0
	for _, err := range errs {
		switch {
		case err == nil:
			successes++
		case err != nil && err.Error() == "该重置申请已处理":
			conflicts++
		default:
			t.Fatalf("unexpected resolve error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d errs=%v", successes, conflicts, errs)
	}
	resolved, _, err := store.ListResetRequests("resolved", 10, 0)
	if err != nil || len(resolved) != 1 {
		t.Fatalf("resolved requests len=%d err=%v", len(resolved), err)
	}
}

func TestLoginFailureCountConcurrent(t *testing.T) {
	store := openHardeningStore(t)
	_, _, err := store.SetupAdmin("admin@example.com", "password123", "测试", "", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	user, _, err := store.Register("user@example.com", "password123")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := store.UpdateSettings(Settings{
		SiteName: "测试", AllowRegistration: true, SessionDays: 30,
		RequireEmailVerification: false, MaxLoginAttempts: 5, LockoutMinutes: 15,
	}); err != nil {
		t.Fatalf("update settings: %v", err)
	}

	const attempts = 5
	start := make(chan struct{})
	errs := make([]error, attempts)
	var wg sync.WaitGroup
	wg.Add(attempts)
	for i := 0; i < attempts; i++ {
		go func(index int) {
			defer wg.Done()
			<-start
			_, _, err := store.Login(user.Email, "wrong-password", "", "")
			errs[index] = err
		}(i)
	}
	close(start)
	wg.Wait()

	locked := 0
	for _, err := range errs {
		var lockErr *AccountLockedError
		if errors.As(err, &lockErr) {
			locked++
		} else if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("unexpected login error: %v", err)
		}
	}
	if locked != 1 {
		t.Fatalf("locked responses = %d, want exactly 1; errs=%v", locked, errs)
	}
	var failed int
	var lockedUntil int64
	if err := store.db.QueryRow(
		`SELECT failed_attempts, locked_until FROM users WHERE id = ?`, user.ID,
	).Scan(&failed, &lockedUntil); err != nil {
		t.Fatalf("read login counters: %v", err)
	}
	if failed != 0 || lockedUntil <= nowMillis() {
		t.Fatalf("failed=%d lockedUntil=%d", failed, lockedUntil)
	}
}

func TestHTTPHardeningHeadersCompressionAndCache(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/range":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte(`{"part":true}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"message":"` + strings.Repeat("待办", 80) + `"}`))
		}
	})
	handler := withSecurityHeaders(withGzip(next))

	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	for name, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "no-referrer",
		"Content-Encoding":       "gzip",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP = %q", csp)
	}
	reader, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	body, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("decompressed body=%q err=%v", body, err)
	}
	_ = reader.Close()

	for _, test := range []struct {
		method string
		path   string
		range_ string
	}{
		{http.MethodHead, "/api/test", ""},
		{http.MethodGet, "/api/test", "bytes=0-3"},
		{http.MethodGet, "/empty", ""},
		{http.MethodGet, "/range", ""},
	} {
		req = httptest.NewRequest(test.method, test.path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		if test.range_ != "" {
			req.Header.Set("Range", test.range_)
		}
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Fatalf("%s %s Content-Encoding = %q", test.method, test.path, got)
		}
	}

	for _, test := range []struct {
		path string
		want string
	}{
		{"assets/index-hashed.js", "public, max-age=31536000, immutable"},
		{"sw.js", "no-cache"},
		{"index.html", ""},
	} {
		recorder := httptest.NewRecorder()
		setStaticHeaders(recorder, test.path)
		if got := recorder.Header().Get("Cache-Control"); test.path == "index.html" {
			if got != test.want {
				t.Fatalf("%s Cache-Control = %q", test.path, got)
			}
		} else if got != test.want {
			t.Fatalf("%s Cache-Control = %q, want %q", test.path, got, test.want)
		}
	}
}

func TestLastAdminProtectionConcurrent(t *testing.T) {
	for _, mode := range []string{"disable", "demote", "delete"} {
		t.Run(mode, func(t *testing.T) {
			store := openHardeningStore(t)
			first, second := createTwoAdmins(t, store)

			start := make(chan struct{})
			errs := make([]error, 2)
			var wg sync.WaitGroup
			wg.Add(2)
			operations := []func() error{
				func() error {
					_, err := store.UpdateUser(first, second.ID, ptr(true), nil, nil)
					return err
				},
				func() error {
					_, err := store.UpdateUser(second, first.ID, ptr(true), nil, nil)
					return err
				},
			}
			if mode == "demote" {
				operations = []func() error{
					func() error {
						_, err := store.UpdateUser(first, second.ID, nil, ptr(RoleUser), nil)
						return err
					},
					func() error {
						_, err := store.UpdateUser(second, first.ID, nil, ptr(RoleUser), nil)
						return err
					},
				}
			}
			if mode == "delete" {
				operations = []func() error{
					func() error { return store.DeleteUser(first, second.ID) },
					func() error { return store.DeleteUser(second, first.ID) },
				}
			}
			for i := range operations {
				go func(index int) {
					defer wg.Done()
					<-start
					errs[index] = operations[index]()
				}(i)
			}
			close(start)
			wg.Wait()

			successes := 0
			lastAdminErrors := 0
			for _, err := range errs {
				switch {
				case err == nil:
					successes++
				case errors.Is(err, ErrLastAdmin):
					lastAdminErrors++
				default:
					t.Fatalf("unexpected concurrent error: %v", err)
				}
			}
			if successes != 1 || lastAdminErrors != 1 {
				t.Fatalf("results successes=%d lastAdmin=%d errs=%v", successes, lastAdminErrors, errs)
			}

			var activeAdmins int
			if err := store.db.QueryRow(
				`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`,
			).Scan(&activeAdmins); err != nil {
				t.Fatalf("count active admins: %v", err)
			}
			if activeAdmins != 1 {
				t.Fatalf("active admins = %d, want 1", activeAdmins)
			}
			var orphanSessions int
			if err := store.db.QueryRow(
				`SELECT COUNT(*) FROM sessions AS s LEFT JOIN users AS u ON u.id = s.user_id WHERE u.id IS NULL`,
			).Scan(&orphanSessions); err != nil {
				t.Fatalf("count orphan sessions: %v", err)
			}
			if orphanSessions != 0 {
				t.Fatalf("orphan sessions = %d", orphanSessions)
			}
		})
	}
}

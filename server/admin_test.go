package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"testing"
)

// 账户生命周期、会话、权限边界、系统设置与审计的 httptest 覆盖。

type authPayload struct {
	Token string `json:"token"`
	Email string `json:"email"`
	Role  string `json:"role"`
	User  *User  `json:"user"`
}

func doAuth(t *testing.T, base, path string, payload any, token string) (int, []byte) {
	t.Helper()
	return doJSON(t, http.MethodPost, base+path, payload, token)
}

func setupAdmin(t *testing.T, base, email, password string) authPayload {
	t.Helper()
	status, raw := doAuth(t, base, "/api/setup/init", map[string]string{
		"email": email, "password": password, "siteName": "测试站点",
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("setup status = %d body=%s", status, raw)
	}
	var out authPayload
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	if out.Token == "" || out.Role != RoleAdmin {
		t.Fatalf("unexpected setup payload: %+v", out)
	}
	return out
}

func loginAs(t *testing.T, base, email, password string) authPayload {
	t.Helper()
	status, raw := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": email, "password": password,
	}, "")
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, raw)
	}
	var out authPayload
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	return out
}

func TestSetupFlowOnlyOnce(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	status, raw := doJSON(t, http.MethodGet, base+"/api/setup/status", nil, "")
	if status != http.StatusOK {
		t.Fatalf("setup status = %d body=%s", status, raw)
	}
	var state struct {
		NeedsSetup        bool   `json:"needsSetup"`
		SiteName          string `json:"siteName"`
		AllowRegistration bool   `json:"allowRegistration"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("decode setup status: %v", err)
	}
	if !state.NeedsSetup || !state.AllowRegistration {
		t.Fatalf("unexpected initial state: %+v", state)
	}

	// 初始化之前不能自助注册，否则会出现没有管理员的实例。
	status, raw = doAuth(t, base, "/api/auth/register", map[string]string{
		"email": "early@example.com", "password": "password123",
	}, "")
	if status != http.StatusConflict {
		t.Fatalf("register before setup status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "SETUP_REQUIRED" {
		t.Fatalf("code = %q", body.Code)
	}

	if status, _ := doAuth(t, base, "/api/setup/init", map[string]string{
		"email": "admin@example.com", "password": "short",
	}, ""); status != http.StatusBadRequest {
		t.Fatalf("weak password setup status = %d, want 400", status)
	}

	admin := setupAdmin(t, base, "admin@example.com", "password123")
	if admin.Email != "admin@example.com" {
		t.Fatalf("admin email = %q", admin.Email)
	}

	status, raw = doJSON(t, http.MethodGet, base+"/api/setup/status", nil, "")
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("decode setup status: %v", err)
	}
	if state.NeedsSetup {
		t.Fatalf("setup should be complete: %+v", state)
	}
	if state.SiteName != "测试站点" {
		t.Fatalf("siteName = %q", state.SiteName)
	}

	// 二次初始化必须被拒绝。
	status, raw = doAuth(t, base, "/api/setup/init", map[string]string{
		"email": "second@example.com", "password": "password123",
	}, "")
	if status != http.StatusConflict {
		t.Fatalf("second setup status = %d, want 409 body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "ALREADY_INITIALIZED" {
		t.Fatalf("code = %q", body.Code)
	}

	// me 返回角色。
	status, raw = doJSON(t, http.MethodGet, base+"/api/auth/me", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("me status = %d body=%s", status, raw)
	}
	var me struct {
		User *User `json:"user"`
	}
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if me.User == nil || me.User.Role != RoleAdmin || me.User.Email != "admin@example.com" {
		t.Fatalf("unexpected me: %+v", me.User)
	}

	// 注册的新账号一律是普通用户。
	userToken := registerUser(t, base, "user@example.com", "password123")
	status, raw = doJSON(t, http.MethodGet, base+"/api/auth/me", nil, userToken)
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatalf("decode user me: %v", err)
	}
	if me.User == nil || me.User.Role != RoleUser {
		t.Fatalf("registered user role = %+v", me.User)
	}
}

func TestChangePasswordAndSessionManagement(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	second := loginAs(t, base, "admin@example.com", "password123")

	// 两个会话：一个当前，一个其他设备。
	status, raw := doJSON(t, http.MethodGet, base+"/api/sessions", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("sessions status = %d body=%s", status, raw)
	}
	var sessionList struct {
		Sessions []SessionInfo `json:"sessions"`
		Total    int           `json:"total"`
	}
	if err := json.Unmarshal(raw, &sessionList); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if sessionList.Total != 2 || len(sessionList.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %+v", sessionList)
	}
	current := 0
	for _, session := range sessionList.Sessions {
		if session.Current {
			current++
		}
		if session.ID == "" || session.ExpiresAt <= 0 || session.CreatedAt <= 0 {
			t.Fatalf("session metadata missing: %+v", session)
		}
	}
	if current != 1 {
		t.Fatalf("current session markers = %d", current)
	}

	// 当前密码错误。
	status, raw = doAuth(t, base, "/api/auth/password", map[string]string{
		"currentPassword": "wrong-password", "newPassword": "newpassword123",
	}, admin.Token)
	if status != http.StatusBadRequest {
		t.Fatalf("wrong current password status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "INVALID_PASSWORD" {
		t.Fatalf("code = %q", body.Code)
	}

	// 修改成功会吊销其他会话，但保留当前会话。
	status, raw = doAuth(t, base, "/api/auth/password", map[string]string{
		"currentPassword": "password123", "newPassword": "newpassword123",
	}, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("change password status = %d body=%s", status, raw)
	}
	var changed struct {
		RevokedSessions int64 `json:"revokedSessions"`
	}
	if err := json.Unmarshal(raw, &changed); err != nil {
		t.Fatalf("decode change password: %v", err)
	}
	if changed.RevokedSessions != 1 {
		t.Fatalf("revoked = %d, want 1", changed.RevokedSessions)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, second.Token); status != http.StatusUnauthorized {
		t.Fatalf("revoked session still valid: %d", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, admin.Token); status != http.StatusOK {
		t.Fatalf("current session should stay valid: %d", status)
	}

	// 旧密码失效，新密码可登录。
	if status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "admin@example.com", "password": "password123",
	}, ""); status != http.StatusUnauthorized {
		t.Fatalf("old password still works: %d", status)
	}
	third := loginAs(t, base, "admin@example.com", "newpassword123")

	// 退出其他设备。
	status, raw = doJSON(t, http.MethodDelete, base+"/api/sessions", nil, third.Token)
	if status != http.StatusOK {
		t.Fatalf("revoke others status = %d body=%s", status, raw)
	}
	var revoked struct {
		Revoked int64 `json:"revoked"`
	}
	if err := json.Unmarshal(raw, &revoked); err != nil {
		t.Fatalf("decode revoke: %v", err)
	}
	if revoked.Revoked != 1 {
		t.Fatalf("revoked others = %d, want 1", revoked.Revoked)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, admin.Token); status != http.StatusUnauthorized {
		t.Fatalf("old session should be revoked: %d", status)
	}

	// 单独吊销一个会话。
	fourth := loginAs(t, base, "admin@example.com", "newpassword123")
	status, raw = doJSON(t, http.MethodGet, base+"/api/sessions", nil, third.Token)
	if err := json.Unmarshal(raw, &sessionList); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	var otherID string
	for _, session := range sessionList.Sessions {
		if !session.Current {
			otherID = session.ID
		}
	}
	if otherID == "" {
		t.Fatalf("no other session to revoke: %+v", sessionList.Sessions)
	}
	if status, _ := doJSON(t, http.MethodDelete, base+"/api/sessions/"+otherID, nil, third.Token); status != http.StatusNoContent {
		t.Fatalf("revoke one status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, fourth.Token); status != http.StatusUnauthorized {
		t.Fatalf("revoked single session still valid: %d", status)
	}

	// 注销当前会话。
	if status, _ := doAuth(t, base, "/api/auth/logout", nil, third.Token); status != http.StatusNoContent {
		t.Fatalf("logout status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, third.Token); status != http.StatusUnauthorized {
		t.Fatalf("logged out session still valid: %d", status)
	}
}

func TestForgetPasswordAndAdminReset(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	registerUser(t, base, "user@example.com", "password123")

	// 未知邮箱也返回 202，避免枚举。
	for _, email := range []string{"user@example.com", "ghost@example.com"} {
		status, _ := doAuth(t, base, "/api/auth/forgot", map[string]string{"email": email}, "")
		if status != http.StatusAccepted {
			t.Fatalf("forgot %s status = %d, want 202", email, status)
		}
	}

	status, raw := doJSON(t, http.MethodGet, base+"/api/admin/reset-requests?status=pending", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("reset requests status = %d body=%s", status, raw)
	}
	var pending struct {
		Requests []ResetRequest `json:"requests"`
		Total    int            `json:"total"`
	}
	if err := json.Unmarshal(raw, &pending); err != nil {
		t.Fatalf("decode reset requests: %v", err)
	}
	if pending.Total != 1 || len(pending.Requests) != 1 {
		t.Fatalf("pending reset requests = %+v", pending)
	}
	requestID := pending.Requests[0].ID

	// 普通用户不能读取或处理重置申请。
	userToken := loginAs(t, base, "user@example.com", "password123").Token
	if status, _ := doJSON(t, http.MethodGet, base+"/api/admin/reset-requests", nil, userToken); status != http.StatusForbidden {
		t.Fatalf("user reading reset requests status = %d", status)
	}
	if status, _ := doAuth(t, base, "/api/admin/reset-requests/"+requestID+"/resolve",
		map[string]string{"password": "hackedpassword"}, userToken); status != http.StatusForbidden {
		t.Fatalf("user resolving reset status = %d", status)
	}

	// 管理员发放临时密码。
	status, raw = doAuth(t, base, "/api/admin/reset-requests/"+requestID+"/resolve",
		map[string]string{"password": "temppassword123"}, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("resolve status = %d body=%s", status, raw)
	}
	if status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "user@example.com", "password": "password123",
	}, ""); status != http.StatusUnauthorized {
		t.Fatalf("old password still works after reset: %d", status)
	}
	loginAs(t, base, "user@example.com", "temppassword123")

	// 重复处理同一申请会冲突。
	if status, _ := doAuth(t, base, "/api/admin/reset-requests/"+requestID+"/resolve",
		map[string]string{"password": "anotherpass123"}, admin.Token); status != http.StatusConflict {
		t.Fatalf("second resolve status = %d, want 409", status)
	}
	if status, _ := doAuth(t, base, "/api/admin/reset-requests/missing/resolve",
		map[string]string{"password": "anotherpass123"}, admin.Token); status != http.StatusNotFound {
		t.Fatalf("missing request status = %d, want 404", status)
	}
}

func TestAdminPermissionsAndUserLifecycle(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	registerUser(t, base, "user@example.com", "password123")
	userToken := loginAs(t, base, "user@example.com", "password123").Token

	// 普通用户访问管理接口一律 403。
	for _, path := range []string{"/api/admin/users", "/api/admin/settings", "/api/admin/audit", "/api/admin/stats"} {
		status, raw := doJSON(t, http.MethodGet, base+path, nil, userToken)
		if status != http.StatusForbidden {
			t.Fatalf("GET %s status = %d body=%s", path, status, raw)
		}
		if body := decodeAPIError(t, raw); body.Code != "FORBIDDEN" {
			t.Fatalf("GET %s code = %q", path, body.Code)
		}
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/admin/users", nil, ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous admin status = %d, want 401", status)
	}

	// 分页。
	status, raw := doJSON(t, http.MethodGet, base+"/api/admin/users?limit=1&offset=0", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("users status = %d body=%s", status, raw)
	}
	var page struct {
		Users  []User `json:"users"`
		Total  int    `json:"total"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	if page.Total != 2 || len(page.Users) != 1 || page.Limit != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/admin/users?limit=0", nil, admin.Token); status != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/admin/users?offset=-1", nil, admin.Token); status != http.StatusBadRequest {
		t.Fatalf("invalid offset status = %d", status)
	}

	// 找到普通用户 id。
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/users?query=user@example.com", nil, admin.Token)
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode filtered users: %v", err)
	}
	if len(page.Users) != 1 {
		t.Fatalf("filtered users = %+v", page.Users)
	}
	userID := page.Users[0].ID

	// 停用后：登录 403，旧 token 也 403。
	status, raw = doJSON(t, http.MethodPatch, base+"/api/admin/users/"+userID,
		map[string]any{"disabled": true}, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("disable status = %d body=%s", status, raw)
	}
	var patched struct {
		User *User `json:"user"`
	}
	if err := json.Unmarshal(raw, &patched); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if patched.User == nil || !patched.User.Disabled {
		t.Fatalf("user not disabled: %+v", patched.User)
	}
	status, raw = doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "user@example.com", "password": "password123",
	}, "")
	if status != http.StatusForbidden {
		t.Fatalf("disabled login status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "ACCOUNT_DISABLED" {
		t.Fatalf("disabled code = %q", body.Code)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, userToken); status != http.StatusUnauthorized {
		t.Fatalf("disabled token status = %d, want 401（停用会同时吊销会话）", status)
	}

	// 恢复后可登录。
	if status, _ := doJSON(t, http.MethodPatch, base+"/api/admin/users/"+userID,
		map[string]any{"disabled": false}, admin.Token); status != http.StatusOK {
		t.Fatalf("enable status = %d", status)
	}
	userToken = loginAs(t, base, "user@example.com", "password123").Token

	// 提权为管理员，再降回普通用户。
	if status, _ := doJSON(t, http.MethodPatch, base+"/api/admin/users/"+userID,
		map[string]any{"role": "admin"}, admin.Token); status != http.StatusOK {
		t.Fatalf("promote status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodPatch, base+"/api/admin/users/"+userID,
		map[string]any{"role": "user"}, admin.Token); status != http.StatusOK {
		t.Fatalf("demote status = %d", status)
	}

	// 不能停用或降级自己。
	meID := admin.User.ID
	if status, raw := doJSON(t, http.MethodPatch, base+"/api/admin/users/"+meID,
		map[string]any{"disabled": true}, admin.Token); status != http.StatusConflict {
		t.Fatalf("disable self status = %d body=%s", status, raw)
	}
	if status, _ := doJSON(t, http.MethodPatch, base+"/api/admin/users/"+meID,
		map[string]any{"role": "user"}, admin.Token); status != http.StatusConflict {
		t.Fatalf("demote self status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodDelete, base+"/api/admin/users/"+meID, nil, admin.Token); status != http.StatusConflict {
		t.Fatalf("delete self status = %d", status)
	}

	// 管理员重置他人密码。
	status, _ = doAuth(t, base, "/api/admin/users/"+userID+"/password",
		map[string]string{"password": "resetpass123"}, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("admin reset password status = %d", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/me", nil, userToken); status != http.StatusUnauthorized {
		t.Fatalf("sessions not revoked after admin reset: %d", status)
	}

	// 删除用户并确认数据级联清理。
	userToken = loginAs(t, base, "user@example.com", "resetpass123").Token
	mustSync(t, base, userToken, SyncRequest{
		Cursor: 0, BatchID: "user-list",
		Changes: SyncChanges{Lists: []List{{ID: "ul1", Name: "私有", Color: "#111", CreatedAt: t0, UpdatedAt: t0}}},
	})
	if status, _ := doJSON(t, http.MethodDelete, base+"/api/admin/users/"+userID, nil, admin.Token); status != http.StatusNoContent {
		t.Fatalf("delete user status = %d", status)
	}
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/users?query=user@example.com", nil, admin.Token)
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode deleted user page: %v", err)
	}
	if page.Total != 0 {
		t.Fatalf("deleted user still listed: %+v", page)
	}
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/stats", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("stats status = %d body=%s", status, raw)
	}
	var stats struct {
		Stats map[string]int64 `json:"stats"`
	}
	if err := json.Unmarshal(raw, &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Stats["users"] != 1 || stats.Stats["lists"] != 0 {
		t.Fatalf("cascade delete left data: %+v", stats.Stats)
	}
}

func TestLastAdminProtectionSequentialAndConcurrent(t *testing.T) {
	t.Run("single admin cannot be demoted disabled or deleted", func(t *testing.T) {
		store, err := Open(t.TempDir() + "/todo.db")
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
		// actor=nil 用于模拟另一个管理员发起的操作；单管理员时仍必须被最后管理员规则拦截。
		if _, err := store.UpdateUser(nil, admin.ID, nil, &userRole, nil); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("demote last admin error = %v, want ErrLastAdmin", err)
		}
		if _, err := store.UpdateUser(nil, admin.ID, &disabled, nil, nil); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("disable last admin error = %v, want ErrLastAdmin", err)
		}
		if err := store.DeleteUser(nil, admin.ID); !errors.Is(err, ErrLastAdmin) {
			t.Fatalf("delete last admin error = %v, want ErrLastAdmin", err)
		}
	})

	tests := []struct {
		name   string
		action string
	}{
		{name: "concurrent demotions", action: "demote"},
		{name: "concurrent disables", action: "disable"},
		{name: "concurrent deletes", action: "delete"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, err := Open(t.TempDir() + "/todo.db")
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

			var successes, protected int
			for err := range errs {
				switch {
				case err == nil:
					successes++
				case errors.Is(err, ErrLastAdmin):
					protected++
				default:
					t.Fatalf("unexpected concurrent error: %v", err)
				}
			}
			if successes != 1 || protected != 1 {
				t.Fatalf("successes=%d protected=%d, want 1/1", successes, protected)
			}
			admins, err := store.countActiveAdminsForTest()
			if err != nil {
				t.Fatal(err)
			}
			if admins != 1 {
				t.Fatalf("active admins = %d, want exactly 1", admins)
			}
		})
	}
}

func (s *Store) countActiveAdminsForTest() (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&count)
	return count, err
}

func TestAdminSettingsAndRegistrationToggle(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")
	userToken := registerUser(t, base, "another@example.com", "password123")

	status, raw := doJSON(t, http.MethodGet, base+"/api/admin/settings", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("get settings status = %d body=%s", status, raw)
	}
	var envelope struct {
		Settings Settings `json:"settings"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if !envelope.Settings.AllowRegistration || envelope.Settings.SessionDays != 30 {
		t.Fatalf("unexpected defaults: %+v", envelope.Settings)
	}

	// 参数校验。
	valid := Settings{
		SiteName: "ok", AllowRegistration: true, SessionDays: 30,
		MaxLoginAttempts: 5, LockoutMinutes: 15,
	}
	if !envelope.Settings.RequireEmailVerification && envelope.Settings.MaxLoginAttempts != 5 {
		t.Fatalf("unexpected security defaults: %+v", envelope.Settings)
	}
	invalid := []Settings{
		{SiteName: "", AllowRegistration: true, SessionDays: 30, MaxLoginAttempts: 5, LockoutMinutes: 15},
		{SiteName: "ok", AllowRegistration: true, SessionDays: 0, MaxLoginAttempts: 5, LockoutMinutes: 15},
		{SiteName: "ok", AllowRegistration: true, SessionDays: 400, MaxLoginAttempts: 5, LockoutMinutes: 15},
		{SiteName: "ok", AllowRegistration: true, SessionDays: 30, MaxLoginAttempts: 0, LockoutMinutes: 15},
		{SiteName: "ok", AllowRegistration: true, SessionDays: 30, MaxLoginAttempts: 5, LockoutMinutes: 0},
	}
	for _, payload := range invalid {
		if status, _ := doJSON(t, http.MethodPut, base+"/api/admin/settings", payload, admin.Token); status != http.StatusBadRequest {
			t.Fatalf("invalid settings %+v status = %d", payload, status)
		}
	}

	// 关闭注册。
	valid.SiteName = "生产站点"
	valid.AllowRegistration = false
	valid.SessionDays = 7
	status, raw = doJSON(t, http.MethodPut, base+"/api/admin/settings", valid, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("update settings status = %d body=%s", status, raw)
	}
	status, raw = doAuth(t, base, "/api/auth/register", map[string]string{
		"email": "new@example.com", "password": "password123",
	}, "")
	if status != http.StatusForbidden {
		t.Fatalf("closed registration status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "REGISTRATION_CLOSED" {
		t.Fatalf("code = %q", body.Code)
	}

	// setup/status 暴露站点名与开关。
	_, raw = doJSON(t, http.MethodGet, base+"/api/setup/status", nil, "")
	var state struct {
		SiteName          string `json:"siteName"`
		AllowRegistration bool   `json:"allowRegistration"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if state.SiteName != "生产站点" || state.AllowRegistration {
		t.Fatalf("status not updated: %+v", state)
	}

	// 新会话有效期跟随设置：7 天。
	session := loginAs(t, base, "admin@example.com", "password123")
	_, raw = doJSON(t, http.MethodGet, base+"/api/sessions", nil, session.Token)
	var sessions struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &sessions); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	ttl := sessions.Sessions[0].ExpiresAt - sessions.Sessions[0].CreatedAt
	if ttl < 6*24*3600*1000 || ttl > 8*24*3600*1000 {
		t.Fatalf("session ttl = %d ms, want about 7 days", ttl)
	}

	// 普通用户不能改设置。
	if status, _ := doJSON(t, http.MethodPut, base+"/api/admin/settings", Settings{
		SiteName: "hacked", AllowRegistration: true, SessionDays: 30,
		MaxLoginAttempts: 5, LockoutMinutes: 15,
	}, userToken); status != http.StatusForbidden {
		t.Fatalf("user update settings status = %d", status)
	}
}

func TestAuditLogRecordsSecurityEvents(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")

	loginAs(t, base, "admin@example.com", "password123")
	if status, _ := doAuth(t, base, "/api/auth/login", map[string]string{
		"email": "admin@example.com", "password": "wrong-password",
	}, ""); status != http.StatusUnauthorized {
		t.Fatalf("failed login status = %d", status)
	}
	registerUser(t, base, "user@example.com", "password123")

	status, raw := doJSON(t, http.MethodGet, base+"/api/admin/audit?limit=50", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("audit status = %d body=%s", status, raw)
	}
	var page struct {
		Entries []AuditEntry `json:"entries"`
		Total   int          `json:"total"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode audit: %v", err)
	}
	actions := map[string]bool{}
	for _, entry := range page.Entries {
		actions[entry.Action] = true
		if entry.CreatedAt <= 0 {
			t.Fatalf("audit entry missing timestamp: %+v", entry)
		}
	}
	for _, want := range []string{"setup.completed", "auth.login", "auth.login_failed", "auth.register"} {
		if !actions[want] {
			t.Fatalf("audit missing %s: %+v", want, actions)
		}
	}

	// 按 action 过滤 + 分页。
	status, raw = doJSON(t, http.MethodGet, base+"/api/admin/audit?action=auth.login&limit=1", nil, admin.Token)
	if status != http.StatusOK {
		t.Fatalf("filtered audit status = %d body=%s", status, raw)
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode filtered audit: %v", err)
	}
	if page.Total < 1 || len(page.Entries) != 1 || page.Entries[0].Action != "auth.login" {
		t.Fatalf("filtered audit = %+v", page)
	}

	if status, _ := doJSON(t, http.MethodGet,
		base+"/api/admin/audit?action="+url.QueryEscape("auth.login"), nil,
		loginAs(t, base, "user@example.com", "password123").Token); status != http.StatusForbidden {
		t.Fatalf("user audit status = %d", status)
	}
}

func TestErrorEnvelopeHasStableCodes(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	setupAdmin(t, base, "admin@example.com", "password123")

	cases := []struct {
		name    string
		method  string
		path    string
		payload any
		token   string
		want    int
		code    string
	}{
		{"invalid json", http.MethodPost, "/api/auth/login", "{bad", "", http.StatusBadRequest, "INVALID_JSON"},
		{"missing token", http.MethodGet, "/api/auth/me", nil, "", http.StatusUnauthorized, "UNAUTHORIZED"},
		{"method", http.MethodGet, "/api/sync", nil, "", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var status int
			var raw []byte
			if tc.name == "invalid json" {
				status, raw = doJSON(t, tc.method, base+tc.path, nil, tc.token)
				// 空 body 是合法 JSON 解码失败，同样是 INVALID_JSON。
			} else {
				status, raw = doJSON(t, tc.method, base+tc.path, tc.payload, tc.token)
			}
			if status != tc.want {
				t.Fatalf("status = %d, want %d body=%s", status, tc.want, raw)
			}
			if body := decodeAPIError(t, raw); body.Code != tc.code || body.Error == "" {
				t.Fatalf("envelope = %+v, want code %s", body, tc.code)
			}
		})
	}

	// 同步参数错误也带 code。
	admin := loginAs(t, base, "admin@example.com", "password123")
	status, raw := doJSON(t, http.MethodPost, base+"/api/sync",
		SyncRequest{Cursor: -1, BatchID: "b"}, admin.Token)
	if status != http.StatusBadRequest {
		t.Fatalf("negative cursor status = %d body=%s", status, raw)
	}
	if body := decodeAPIError(t, raw); body.Code != "INVALID_CURSOR" {
		t.Fatalf("cursor code = %q", body.Code)
	}
}

func TestDeepPaginationBoundaries(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	admin := setupAdmin(t, base, "admin@example.com", "password123")

	// 创建 3 个账号，验证分页切片与总数。
	for i := 0; i < 3; i++ {
		registerUser(t, base, fmt.Sprintf("user%d@example.com", i), "password123")
	}
	var page struct {
		Users []User `json:"users"`
		Total int    `json:"total"`
	}
	for _, tc := range []struct {
		query  string
		offset int
		want   int
	}{
		{"limit=2&offset=0", 0, 2},
		{"limit=2&offset=2", 2, 2},
		{"limit=2&offset=4", 4, 0},
		{"limit=100&offset=0", 0, 4},
	} {
		status, raw := doJSON(t, http.MethodGet, base+"/api/admin/users?"+tc.query, nil, admin.Token)
		if status != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", tc.query, status, raw)
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatalf("decode %s: %v", tc.query, err)
		}
		if page.Total != 4 || len(page.Users) != tc.want {
			t.Fatalf("%s -> total=%d len=%d want len=%d", tc.query, page.Total, len(page.Users), tc.want)
		}
	}
}

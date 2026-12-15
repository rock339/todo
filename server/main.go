package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const maxRequestBody = 8 << 20 // 8 MiB is plenty for a sync batch

type apiServer struct {
	store         *Store
	sender        EmailSender
	publicBaseURL string
	limiter       *loginRateLimiter
	forgotLimiter *loginRateLimiter
	proxy         proxyResolver
}

// newHandler wires the API routes with defaults suitable for `go run` and tests.
func newHandler(store *Store, webDir string) http.Handler {
	publicBase := strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL"))
	if publicBase == "" {
		publicBase = "http://localhost:8080"
	}
	return newHandlerWith(store, webDir, LogEmailSender{}, publicBase, parseCORSOrigins(os.Getenv("CORS_ALLOWED_ORIGINS")))
}

func newHandlerWith(store *Store, webDir string, sender EmailSender, publicBaseURL string, policy corsPolicy) http.Handler {
	api := &apiServer{
		store:         store,
		sender:        sender,
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
		limiter:       newLoginRateLimiter(20, 5*time.Minute),
		forgotLimiter: newLoginRateLimiter(10, 15*time.Minute),
		proxy:         proxyResolverFromEnv(),
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/health", api.handleHealth)
	mux.HandleFunc("/api/setup/status", api.handleSetupStatus)
	mux.HandleFunc("/api/setup/init", api.handleSetupInit)

	mux.HandleFunc("/api/auth/register", api.handleRegister)
	mux.HandleFunc("/api/auth/login", api.handleLogin)
	mux.HandleFunc("/api/auth/logout", api.handleLogout)
	mux.HandleFunc("/api/auth/me", api.handleMe)
	mux.HandleFunc("/api/auth/password", api.handleChangePassword)
	mux.HandleFunc("/api/auth/forgot", api.handleForgot)
	mux.HandleFunc("/api/auth/verify-email", api.handleVerifyEmail)
	mux.HandleFunc("/api/auth/verification/resend", api.handleResendVerification)

	mux.HandleFunc("/api/sessions", api.handleSessions)
	mux.HandleFunc("/api/sessions/", api.handleSessionByID)

	mux.HandleFunc("/api/admin/users", api.handleAdminUsers)
	mux.HandleFunc("/api/admin/users/", api.handleAdminUserByID)
	mux.HandleFunc("/api/admin/settings", api.handleAdminSettings)
	mux.HandleFunc("/api/admin/audit", api.handleAdminAudit)
	mux.HandleFunc("/api/admin/reset-requests", api.handleAdminResetRequests)
	mux.HandleFunc("/api/admin/reset-requests/", api.handleAdminResetRequestByID)
	mux.HandleFunc("/api/admin/stats", api.handleAdminStats)

	mux.HandleFunc("/api/sync", api.handleSync)
	mux.HandleFunc("/api/", api.handleAPINotFound)
	mux.Handle("/", staticHandler(webDir))
	return withSecurityHeaders(withGzip(withCORS(mux, policy)))
}

func main() {
	webDefault := os.Getenv("WEB_DIR")
	if webDefault == "" {
		webDefault = "../dist"
	}
	webDir := flag.String("web", webDefault, "directory containing the built frontend")
	flag.Parse()

	port := envOr("PORT", "8080")
	dbPath := envOr("DB_PATH", "./todo.db")

	store, err := Open(dbPath)
	if err != nil {
		log.Fatalf("open database %s: %v", dbPath, err)
	}
	defer store.Close()

	bootstrapAdmin(store)

	addr := ":" + strings.TrimPrefix(port, ":")
	absDB, _ := filepath.Abs(dbPath)
	absWeb, _ := filepath.Abs(*webDir)
	publicBase := envOr("PUBLIC_BASE_URL", "http://localhost:"+strings.TrimPrefix(port, ":"))
	corsPolicy := parseCORSOrigins(os.Getenv("CORS_ALLOWED_ORIGINS"))
	if len(corsPolicy.allowed) == 0 && !corsPolicy.wildcard {
		log.Printf("CORS：仅允许同源请求（可用 CORS_ALLOWED_ORIGINS 配置白名单）")
	} else if corsPolicy.wildcard {
		log.Printf("CORS：允许所有来源（CORS_ALLOWED_ORIGINS=*），生产环境不建议")
	} else {
		log.Printf("CORS：白名单 %d 个来源", len(corsPolicy.allowed))
	}
	log.Printf("todo-sync listening on http://0.0.0.0%s db=%s web=%s public=%s", addr, absDB, absWeb, publicBase)
	if needed, _ := store.SetupNeeded(); needed {
		log.Printf("尚未初始化管理员：打开 http://localhost%s/ 完成引导，或设置 TODO_ADMIN_EMAIL / TODO_ADMIN_PASSWORD 自动创建", addr)
	}
	handler := newHandlerWith(store, *webDir, LogEmailSender{}, publicBase, corsPolicy)
	// 显式设置超时，避免慢连接或超大请求头长期占用连接。
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

// bootstrapAdmin optionally creates the first admin from environment variables so
// container deployments can start unattended. Without env vars the web wizard is used.
func bootstrapAdmin(store *Store) {
	needed, err := store.SetupNeeded()
	if err != nil || !needed {
		return
	}
	email := strings.TrimSpace(os.Getenv("TODO_ADMIN_EMAIL"))
	password := os.Getenv("TODO_ADMIN_PASSWORD")
	if email == "" || password == "" {
		return
	}
	user, _, err := store.SetupAdmin(email, password, os.Getenv("TODO_SITE_NAME"), "bootstrap", "startup")
	if err != nil {
		log.Printf("bootstrap admin failed: %v", err)
		return
	}
	store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "setup.bootstrap",
		Detail: "created from environment variables", IP: "startup",
	})
	log.Printf("已通过环境变量创建管理员 %s", user.Email)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// ---- 统一响应 ----

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("write response: %v", err)
	}
}

// apiError is the stable error envelope: error is human readable, code is stable.
type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, apiError{Error: message, Code: errorCodeFor(status, message)})
}

// errorCodeFor maps legacy error strings to stable codes without changing messages.
func errorCodeFor(status int, message string) string {
	if strings.HasPrefix(message, ErrFieldTooLong.Error()) {
		return "FIELD_TOO_LONG"
	}
	switch message {
	case ErrUnauthorized.Error():
		return "UNAUTHORIZED"
	case ErrAccountDisabled.Error():
		return "ACCOUNT_DISABLED"
	case ErrInvalidEmail.Error():
		return "INVALID_EMAIL"
	case ErrWeakPassword.Error():
		return "WEAK_PASSWORD"
	case ErrPasswordTooLong.Error():
		return "PASSWORD_TOO_LONG"
	case ErrEmailTaken.Error():
		return "EMAIL_TAKEN"
	case ErrRegistrationClosed.Error():
		return "REGISTRATION_CLOSED"
	case ErrSetupRequired.Error():
		return "SETUP_REQUIRED"
	case ErrAlreadyInitialized.Error():
		return "ALREADY_INITIALIZED"
	case ErrNotFound.Error():
		return "NOT_FOUND"
	case ErrLastAdmin.Error():
		return "LAST_ADMIN"
	case ErrCannotModifySelf.Error():
		return "CANNOT_MODIFY_SELF"
	case ErrInvalidPassword.Error():
		return "INVALID_PASSWORD"
	case ErrEmailNotVerified.Error():
		return "EMAIL_NOT_VERIFIED"
	case ErrSyncResponseTooLarge.Error():
		return "SYNC_RESPONSE_TOO_LARGE"
	case ErrAlreadyVerified.Error():
		return "ALREADY_VERIFIED"
	case "账号已锁定，请稍后重试":
		return "ACCOUNT_LOCKED"
	case "invalid json":
		return "INVALID_JSON"
	case "invalid cursor":
		return "INVALID_CURSOR"
	case "invalid batchId":
		return "INVALID_BATCH_ID"
	case "method not allowed":
		return "METHOD_NOT_ALLOWED"
	}
	switch status {
	case http.StatusBadRequest:
		return "BAD_REQUEST"
	case http.StatusForbidden:
		return "FORBIDDEN"
	case http.StatusNotFound:
		return "NOT_FOUND"
	case http.StatusConflict:
		return "CONFLICT"
	case http.StatusTooManyRequests:
		return "TOO_MANY_REQUESTS"
	case http.StatusInternalServerError:
		return "INTERNAL_ERROR"
	}
	return "ERROR"
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

// clientIP 见 clientip.go：默认只认 TCP 对端地址，配置 TRUSTED_PROXIES 后才解析转发头。
func (a *apiServer) clientIP(r *http.Request) string {
	return a.proxy.clientIP(r)
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return ""
}

// authenticate resolves the bearer token, writing a 401/403 response when it fails.
func (a *apiServer) authenticate(w http.ResponseWriter, r *http.Request) (*User, string, bool) {
	token := bearerToken(r)
	user, err := a.store.Authenticate(token)
	if err != nil {
		if errors.Is(err, ErrAccountDisabled) {
			writeError(w, http.StatusForbidden, ErrAccountDisabled.Error())
			return nil, "", false
		}
		if !errors.Is(err, ErrUnauthorized) {
			log.Printf("authenticate: %v", err)
		}
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, "", false
	}
	return user, token, true
}

func (a *apiServer) requireAdmin(w http.ResponseWriter, r *http.Request) (*User, string, bool) {
	user, token, ok := a.authenticate(w, r)
	if !ok {
		return nil, "", false
	}
	if !user.IsAdmin() {
		writeError(w, http.StatusForbidden, "需要管理员权限")
		return nil, "", false
	}
	return user, token, true
}

// requireVerified rejects business endpoints for unverified accounts when the
// instance has requireEmailVerification enabled.
func (a *apiServer) requireVerified(w http.ResponseWriter, r *http.Request) (*User, string, bool) {
	user, token, ok := a.authenticate(w, r)
	if !ok {
		return nil, "", false
	}
	settings, err := a.store.Settings()
	if err != nil {
		log.Printf("load settings: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return nil, "", false
	}
	if settings.RequireEmailVerification && !user.EmailVerified {
		writeError(w, http.StatusForbidden, ErrEmailNotVerified.Error())
		return nil, "", false
	}
	return user, token, true
}

// pageParams parses limit/offset with sane defaults (limit 20, max 100).
func pageParams(w http.ResponseWriter, r *http.Request) (limit, offset int, ok bool) {
	limit = 20
	offset = 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			writeError(w, http.StatusBadRequest, "limit 需为 1-100 的整数")
			return 0, 0, false
		}
		limit = value
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			writeError(w, http.StatusBadRequest, "offset 需为非负整数")
			return 0, 0, false
		}
		offset = value
	}
	return limit, offset, true
}

// ---- 健康检查与初始化 ----

func (a *apiServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *apiServer) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	needed, err := a.store.SetupNeeded()
	if err != nil {
		log.Printf("setup status: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	settings, err := a.store.Settings()
	if err != nil {
		log.Printf("setup settings: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needsSetup":        needed,
		"siteName":          settings.SiteName,
		"allowRegistration": settings.AllowRegistration,
	})
}

type setupRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	SiteName string `json:"siteName"`
}

func (a *apiServer) handleSetupInit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req setupRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, token, err := a.store.SetupAdmin(req.Email, req.Password, req.SiteName, r.UserAgent(), a.clientIP(r))
	if err != nil {
		switch {
		case errors.Is(err, ErrAlreadyInitialized):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrInvalidEmail), errors.Is(err, ErrWeakPassword):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			log.Printf("setup init: %v", err)
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "setup.completed",
		TargetID: user.ID, TargetEmail: user.Email, IP: a.clientIP(r),
	})
	writeJSON(w, http.StatusCreated, authResponse{
		Token: token, Email: user.Email, Role: user.Role, User: user,
	})
}

// ---- 鉴权 ----

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authResponse struct {
	Token string `json:"token"`
	Email string `json:"email"`
	Role  string `json:"role"`
	User  *User  `json:"user,omitempty"`
}

func (a *apiServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var creds credentials
	if !decodeJSON(w, r, &creds) {
		return
	}
	user, token, err := a.store.Register(creds.Email, creds.Password)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidEmail), errors.Is(err, ErrWeakPassword), errors.Is(err, ErrPasswordTooLong):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrEmailTaken):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrRegistrationClosed):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, ErrSetupRequired):
			writeError(w, http.StatusConflict, err.Error())
		default:
			log.Printf("register: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "auth.register",
		TargetID: user.ID, TargetEmail: user.Email, IP: a.clientIP(r),
	})
	a.sendVerification(user)
	writeJSON(w, http.StatusOK, authResponse{
		Token: token, Email: user.Email, Role: user.Role, User: user,
	})
}

func (a *apiServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ip := a.clientIP(r)
	if allowed, retryAfter := a.limiter.allow(ip); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "登录尝试过于频繁，请稍后再试")
		return
	}
	var creds credentials
	if !decodeJSON(w, r, &creds) {
		return
	}
	user, token, err := a.store.Login(creds.Email, creds.Password, r.UserAgent(), ip)
	if err != nil {
		a.limiter.fail(ip)
		var locked *AccountLockedError
		if errors.As(err, &locked) {
			seconds := int(locked.RetryAfter.Seconds())
			if seconds < 1 {
				seconds = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			a.store.Audit(AuditEntry{
				ActorEmail: normalizeEmail(creds.Email), Action: "auth.account_locked",
				Detail: "retry after " + strconv.Itoa(seconds) + "s", IP: ip,
			})
			writeError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			a.store.Audit(AuditEntry{
				ActorEmail: normalizeEmail(creds.Email), Action: "auth.login_failed",
				Detail: "invalid credentials", IP: ip,
			})
			writeError(w, http.StatusUnauthorized, "unauthorized")
		case errors.Is(err, ErrAccountDisabled):
			a.store.Audit(AuditEntry{
				ActorEmail: normalizeEmail(creds.Email), Action: "auth.login_failed",
				Detail: "account disabled", IP: ip,
			})
			writeError(w, http.StatusForbidden, ErrAccountDisabled.Error())
		default:
			log.Printf("login: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	a.limiter.reset(ip)
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "auth.login",
		TargetID: user.ID, TargetEmail: user.Email, IP: ip,
	})
	writeJSON(w, http.StatusOK, authResponse{
		Token: token, Email: user.Email, Role: user.Role, User: user,
	})
}

func (a *apiServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	user, token, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteSession(token); err != nil {
		log.Printf("logout: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "auth.logout", IP: a.clientIP(r),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (a *apiServer) handleMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	user, _, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (a *apiServer) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	user, token, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	var req changePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := a.store.ChangePassword(user.ID, req.CurrentPassword, req.NewPassword); err != nil {
		switch {
		case errors.Is(err, ErrInvalidPassword):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrWeakPassword), errors.Is(err, ErrPasswordTooLong):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			log.Printf("change password: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	revoked, _ := a.store.RevokeOtherSessions(user.ID, token)
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "auth.password_changed",
		Detail: "revoked " + strconv.FormatInt(revoked, 10) + " other sessions", IP: a.clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"revokedSessions": revoked})
}

type forgotRequest struct {
	Email string `json:"email"`
}

// handleForgot always returns 202 so callers cannot probe which emails exist.
// Without SMTP the request shows up in the admin console, where an admin issues a
// temporary password.
func (a *apiServer) handleForgot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ip := a.clientIP(r)
	if allowed, retryAfter := a.forgotLimiter.allow(ip); !allowed {
		seconds := int(retryAfter.Seconds())
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "找回密码请求过于频繁，请稍后再试")
		return
	}
	a.forgotLimiter.fail(ip)
	var req forgotRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	created, err := a.store.CreateResetRequest(req.Email)
	if err != nil {
		log.Printf("forgot password: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if created {
		a.store.Audit(AuditEntry{
			ActorEmail: normalizeEmail(req.Email), Action: "auth.forgot_requested",
			TargetEmail: normalizeEmail(req.Email), IP: a.clientIP(r),
		})
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

type verifyEmailRequest struct {
	Token string `json:"token"`
}

func (a *apiServer) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req verifyEmailRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := a.store.VerifyEmail(req.Token)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "验证链接无效或已过期")
			return
		}
		log.Printf("verify email: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "auth.email_verified",
		TargetID: user.ID, TargetEmail: user.Email, IP: a.clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (a *apiServer) handleResendVerification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	user, _, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	if user.EmailVerified {
		writeError(w, http.StatusConflict, ErrAlreadyVerified.Error())
		return
	}
	a.sendVerification(user)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "email": user.Email})
}

// sendVerification issues a token and hands the link to the configured sender.
// Delivery failures never break registration; they are only logged.
func (a *apiServer) sendVerification(user *User) {
	if a.sender == nil {
		return
	}
	token, err := a.store.CreateEmailVerification(user.ID, user.Email)
	if err != nil {
		log.Printf("create email verification: %v", err)
		return
	}
	link := a.publicBaseURL + "/verify?token=" + url.QueryEscape(token)
	if err := a.sender.SendVerification(user.Email, link); err != nil {
		log.Printf("send email verification to %s: %v", user.Email, err)
	}
}

// ---- 会话 ----

func (a *apiServer) handleSessions(w http.ResponseWriter, r *http.Request) {
	user, token, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		sessions, err := a.store.ListSessions(user.ID, token)
		if err != nil {
			log.Printf("list sessions: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions, "total": len(sessions)})
	case http.MethodDelete:
		revoked, err := a.store.RevokeOtherSessions(user.ID, token)
		if err != nil {
			log.Printf("revoke sessions: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		a.store.Audit(AuditEntry{
			ActorID: user.ID, ActorEmail: user.Email, Action: "sessions.revoke_others",
			Detail: "revoked " + strconv.FormatInt(revoked, 10), IP: a.clientIP(r),
		})
		writeJSON(w, http.StatusOK, map[string]any{"revoked": revoked})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *apiServer) handleSessionByID(w http.ResponseWriter, r *http.Request) {
	user, _, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	sessionID := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	if sessionID == "" || strings.Contains(sessionID, "/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err := a.store.RevokeSession(user.ID, sessionID); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		log.Printf("revoke session: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: user.ID, ActorEmail: user.Email, Action: "sessions.revoke",
		TargetID: sessionID, IP: a.clientIP(r),
	})
	w.WriteHeader(http.StatusNoContent)
}

// ---- 管理后台 ----

func (a *apiServer) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit, offset, ok := pageParams(w, r)
	if !ok {
		return
	}
	users, total, err := a.store.ListUsers(r.URL.Query().Get("query"), limit, offset)
	if err != nil {
		log.Printf("admin users: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users": users, "total": total, "limit": limit, "offset": offset,
	})
}

type userPatch struct {
	Disabled    *bool   `json:"disabled"`
	Role        *string `json:"role"`
	DisplayName *string `json:"displayName"`
}

func (a *apiServer) handleAdminUserByID(w http.ResponseWriter, r *http.Request) {
	admin, _, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/admin/users/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	userID := parts[0]

	switch {
	case len(parts) == 2 && parts[1] == "password":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Password string `json:"password"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		if err := a.store.AdminSetPassword(userID, body.Password); err != nil {
			switch {
			case errors.Is(err, ErrNotFound):
				writeError(w, http.StatusNotFound, "not found")
			case errors.Is(err, ErrWeakPassword), errors.Is(err, ErrPasswordTooLong):
				writeError(w, http.StatusBadRequest, err.Error())
			default:
				log.Printf("admin set password: %v", err)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
			return
		}
		a.store.Audit(AuditEntry{
			ActorID: admin.ID, ActorEmail: admin.Email, Action: "admin.password_reset",
			TargetID: userID, IP: a.clientIP(r),
		})
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	case len(parts) == 1:
		switch r.Method {
		case http.MethodPatch:
			var patch userPatch
			if !decodeJSON(w, r, &patch) {
				return
			}
			if patch.Disabled == nil && patch.Role == nil && patch.DisplayName == nil {
				writeError(w, http.StatusBadRequest, "没有需要更新的字段")
				return
			}
			user, err := a.store.UpdateUser(admin, userID, patch.Disabled, patch.Role, patch.DisplayName)
			if err != nil {
				switch {
				case errors.Is(err, ErrNotFound):
					writeError(w, http.StatusNotFound, "not found")
				case errors.Is(err, ErrCannotModifySelf), errors.Is(err, ErrLastAdmin):
					writeError(w, http.StatusConflict, err.Error())
				default:
					writeError(w, http.StatusBadRequest, err.Error())
				}
				return
			}
			a.store.Audit(AuditEntry{
				ActorID: admin.ID, ActorEmail: admin.Email, Action: "admin.user_updated",
				TargetID: user.ID, TargetEmail: user.Email,
				Detail: auditDetail(patch), IP: a.clientIP(r),
			})
			writeJSON(w, http.StatusOK, map[string]any{"user": user})
		case http.MethodDelete:
			if err := a.store.DeleteUser(admin, userID); err != nil {
				switch {
				case errors.Is(err, ErrNotFound):
					writeError(w, http.StatusNotFound, "not found")
				case errors.Is(err, ErrCannotModifySelf), errors.Is(err, ErrLastAdmin):
					writeError(w, http.StatusConflict, err.Error())
				default:
					log.Printf("admin delete user: %v", err)
					writeError(w, http.StatusInternalServerError, "internal error")
				}
				return
			}
			a.store.Audit(AuditEntry{
				ActorID: admin.ID, ActorEmail: admin.Email, Action: "admin.user_deleted",
				TargetID: userID, IP: a.clientIP(r),
			})
			w.WriteHeader(http.StatusNoContent)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func auditDetail(patch userPatch) string {
	parts := []string{}
	if patch.Disabled != nil {
		parts = append(parts, "disabled="+boolString(*patch.Disabled))
	}
	if patch.Role != nil {
		parts = append(parts, "role="+*patch.Role)
	}
	if patch.DisplayName != nil {
		parts = append(parts, "displayName="+truncate(*patch.DisplayName, 60))
	}
	return strings.Join(parts, ", ")
}

func (a *apiServer) handleAdminSettings(w http.ResponseWriter, r *http.Request) {
	admin, _, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := a.store.Settings()
		if err != nil {
			log.Printf("get settings: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings})
	case http.MethodPut:
		var next Settings
		if !decodeJSON(w, r, &next) {
			return
		}
		settings, err := a.store.UpdateSettings(next)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		a.store.Audit(AuditEntry{
			ActorID: admin.ID, ActorEmail: admin.Email, Action: "admin.settings_updated",
			Detail: "siteName=" + settings.SiteName +
				", allowRegistration=" + boolString(settings.AllowRegistration) +
				", sessionDays=" + strconv.Itoa(settings.SessionDays),
			IP: a.clientIP(r),
		})
		writeJSON(w, http.StatusOK, map[string]any{"settings": settings})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (a *apiServer) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit, offset, ok := pageParams(w, r)
	if !ok {
		return
	}
	entries, total, err := a.store.ListAudit(limit, offset, strings.TrimSpace(r.URL.Query().Get("action")))
	if err != nil {
		log.Printf("admin audit: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": entries, "total": total, "limit": limit, "offset": offset,
	})
}

func (a *apiServer) handleAdminResetRequests(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	limit, offset, ok := pageParams(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	requests, total, err := a.store.ListResetRequests(status, limit, offset)
	if err != nil {
		log.Printf("admin reset requests: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"requests": requests, "total": total, "limit": limit, "offset": offset,
	})
}

func (a *apiServer) handleAdminResetRequestByID(w http.ResponseWriter, r *http.Request) {
	admin, _, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/admin/reset-requests/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "resolve" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	user, err := a.store.ResolveResetRequest(parts[0], body.Password, admin.ID)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			writeError(w, http.StatusNotFound, "not found")
		case errors.Is(err, ErrWeakPassword):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusConflict, err.Error())
		}
		return
	}
	a.store.Audit(AuditEntry{
		ActorID: admin.ID, ActorEmail: admin.Email, Action: "admin.reset_resolved",
		TargetID: user.ID, TargetEmail: user.Email, IP: a.clientIP(r),
	})
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (a *apiServer) handleAdminStats(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	stats, err := a.store.Stats()
	if err != nil {
		log.Printf("admin stats: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stats": stats})
}

// ---- 同步 ----

func (a *apiServer) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	user, _, ok := a.requireVerified(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	var req SyncRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Cursor < 0 {
		writeError(w, http.StatusBadRequest, "invalid cursor")
		return
	}
	req.BatchID = strings.TrimSpace(req.BatchID)
	if req.BatchID == "" || len(req.BatchID) > maxBatchIDLen {
		writeError(w, http.StatusBadRequest, "invalid batchId")
		return
	}

	resp, err := a.store.Sync(user.ID, &req)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if errors.Is(err, ErrSyncResponseTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, ErrSyncResponseTooLarge.Error())
			return
		}
		if errors.Is(err, ErrFieldTooLong) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		log.Printf("sync: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *apiServer) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

// staticHandler serves the built frontend, falling back to index.html so that
// client side routes work on a hard refresh. When the binary is built with
// `-tags embedweb`, the assets are served from the embedded filesystem.
func staticHandler(webDir string) http.Handler {
	if embeddedDist != nil {
		return embeddedStaticHandler(embeddedDist)
	}
	fileServer := http.FileServer(http.Dir(webDir))
	root, err := filepath.Abs(webDir)
	if err != nil {
		root = webDir
	}
	indexFile := filepath.Join(root, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		// Clean the URL path first so ".." segments cannot escape webDir.
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel != "" {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if isInside(root, full) {
				if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
					setStaticHeaders(w, rel)
					fileServer.ServeHTTP(w, r)
					return
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexFile)
	})
}

func embeddedStaticHandler(dist fs.FS) http.Handler {
	fileServer := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel != "" {
			if info, err := fs.Stat(dist, rel); err == nil && !info.IsDir() {
				setStaticHeaders(w, rel)
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		data, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "index.html missing from embedded assets")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	})
}

func isInside(root, target string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(os.PathSeparator))
}

func setStaticHeaders(w http.ResponseWriter, rel string) {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json")
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	}
	// Vite 产物带内容哈希，可以长期强缓存；其余资源保持不变，避免升级后读到旧文件。
	if strings.HasPrefix(filepath.ToSlash(rel), "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if filepath.Base(rel) == "sw.js" {
		w.Header().Set("Cache-Control", "no-cache")
	}
}

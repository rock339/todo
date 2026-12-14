package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

// Sentinel errors translated into HTTP responses by the API layer.
var (
	ErrInvalidEmail       = errors.New("invalid email")
	ErrWeakPassword       = errors.New("password must be at least 8 characters")
	ErrEmailTaken         = errors.New("email already registered")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrAccountDisabled    = errors.New("account disabled")
	ErrRegistrationClosed = errors.New("registration is closed")
	ErrSetupRequired      = errors.New("setup required")
	ErrAlreadyInitialized = errors.New("already initialized")
	ErrNotFound           = errors.New("not found")
	ErrLastAdmin          = errors.New("cannot remove the last admin")
	ErrCannotModifySelf   = errors.New("cannot modify your own account here")
	ErrInvalidPassword    = errors.New("current password is incorrect")
	ErrEmailNotVerified   = errors.New("邮箱尚未验证")
	ErrAlreadyVerified    = errors.New("邮箱已验证")
)

const (
	sessionTTL = 30 * 24 * time.Hour
	// maxBatchIDLen bounds the idempotency key accepted by /api/sync.
	maxBatchIDLen = 128
)

// RoleAdmin can access /api/admin/*.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// User is the account shape returned by the API (never includes password hashes).
type User struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	DisplayName   string `json:"displayName"`
	Disabled      bool   `json:"disabled"`
	EmailVerified bool   `json:"emailVerified"`
	CreatedAt     int64  `json:"createdAt"`
}

func (u *User) IsAdmin() bool { return u != nil && u.Role == RoleAdmin }

// AccountLockedError carries how long the login lock lasts.
type AccountLockedError struct {
	RetryAfter time.Duration
}

func (e *AccountLockedError) Error() string {
	return "账号已锁定，请稍后重试"
}

// SessionInfo describes one login session; ID is the SHA-256 of the token.
type SessionInfo struct {
	ID         string `json:"id"`
	CreatedAt  int64  `json:"createdAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	ExpiresAt  int64  `json:"expiresAt"`
	UserAgent  string `json:"userAgent"`
	IP         string `json:"ip"`
	Current    bool   `json:"current"`
}

// Settings are the runtime options editable from the admin console.
type Settings struct {
	SiteName                 string `json:"siteName"`
	AllowRegistration        bool   `json:"allowRegistration"`
	SessionDays              int    `json:"sessionDays"`
	RequireEmailVerification bool   `json:"requireEmailVerification"`
	MaxLoginAttempts         int    `json:"maxLoginAttempts"`
	LockoutMinutes           int    `json:"lockoutMinutes"`
}

// ResetRequest is a "forgot password" ticket handled by an administrator.
type ResetRequest struct {
	ID         string `json:"id"`
	UserID     string `json:"userId"`
	Email      string `json:"email"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"createdAt"`
	ResolvedAt int64  `json:"resolvedAt"`
}

// AuditEntry is one security-relevant action.
type AuditEntry struct {
	ID          int64  `json:"id"`
	ActorID     string `json:"actorId"`
	ActorEmail  string `json:"actorEmail"`
	Action      string `json:"action"`
	TargetID    string `json:"targetId"`
	TargetEmail string `json:"targetEmail"`
	Detail      string `json:"detail"`
	IP          string `json:"ip"`
	CreatedAt   int64  `json:"createdAt"`
}

var emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// List mirrors the frontend TodoList shape.
type List struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// Task mirrors the frontend TodoTask shape.
type Task struct {
	ID          string          `json:"id"`
	ListID      string          `json:"listId"`
	Title       string          `json:"title"`
	Completed   bool            `json:"completed"`
	CreatedAt   int64           `json:"createdAt"`
	UpdatedAt   int64           `json:"updatedAt"`
	CompletedAt *int64          `json:"completedAt"`
	Important   bool            `json:"important"`
	DueDate     *string         `json:"dueDate"`
	MyDayDate   *string         `json:"myDayDate"`
	ReminderAt  *int64          `json:"reminderAt"`
	Recurrence  json.RawMessage `json:"recurrence"`
}

// Tombstone records a deleted entity so other devices can drop it too.
type Tombstone struct {
	Entity    string `json:"entity"`
	ID        string `json:"id"`
	DeletedAt int64  `json:"deletedAt"`
}

// SyncChanges is the mutation payload of a sync request.
type SyncChanges struct {
	Lists      []List      `json:"lists"`
	Tasks      []Task      `json:"tasks"`
	Tombstones []Tombstone `json:"tombstones"`
}

// SyncRequest is the body of POST /api/sync.
type SyncRequest struct {
	Cursor  int64       `json:"cursor"`
	BatchID string      `json:"batchId"`
	Changes SyncChanges `json:"changes"`
}

// SyncResponse carries the delta since the request cursor.
type SyncResponse struct {
	Cursor     int64       `json:"cursor"`
	Lists      []List      `json:"lists"`
	Tasks      []Task      `json:"tasks"`
	Tombstones []Tombstone `json:"tombstones"`
}

// Store owns the SQLite connection and all persistence logic.
type Store struct {
	db *sql.DB
}

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		email TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		disabled INTEGER NOT NULL DEFAULT 0,
		display_name TEXT NOT NULL DEFAULT '',
		email_verified INTEGER NOT NULL DEFAULT 0,
		failed_attempts INTEGER NOT NULL DEFAULT 0,
		locked_until INTEGER NOT NULL DEFAULT 0,
		seq INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS sessions (
		token_hash TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		created_at INTEGER NOT NULL DEFAULT 0,
		last_seen_at INTEGER NOT NULL DEFAULT 0,
		expires_at INTEGER NOT NULL,
		user_agent TEXT NOT NULL DEFAULT '',
		ip TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id)`,
	`CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor_id TEXT NOT NULL DEFAULT '',
		actor_email TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL,
		target_id TEXT NOT NULL DEFAULT '',
		target_email TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		ip TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at)`,
	`CREATE TABLE IF NOT EXISTS password_resets (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		email TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		created_at INTEGER NOT NULL,
		resolved_at INTEGER NOT NULL DEFAULT 0,
		resolved_by TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS idx_password_resets_status ON password_resets(status, created_at)`,
	`CREATE TABLE IF NOT EXISTS email_verifications (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		email TEXT NOT NULL,
		token_hash TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		used_at INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS idx_email_verifications_token ON email_verifications(token_hash)`,
	`CREATE TABLE IF NOT EXISTS lists (
		user_id TEXT NOT NULL,
		id TEXT NOT NULL,
		name TEXT NOT NULL,
		color TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		seq INTEGER NOT NULL,
		PRIMARY KEY (user_id, id)
	)`,
	`CREATE TABLE IF NOT EXISTS tasks (
		user_id TEXT NOT NULL,
		id TEXT NOT NULL,
		list_id TEXT NOT NULL,
		title TEXT NOT NULL,
		completed INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		completed_at INTEGER,
		important INTEGER NOT NULL DEFAULT 0,
		due_date TEXT,
		my_day_date TEXT,
		reminder_at INTEGER,
		recurrence TEXT,
		seq INTEGER NOT NULL,
		PRIMARY KEY (user_id, id)
	)`,
	`CREATE TABLE IF NOT EXISTS tombstones (
		user_id TEXT NOT NULL,
		entity TEXT NOT NULL,
		entity_id TEXT NOT NULL,
		deleted_at INTEGER NOT NULL,
		seq INTEGER NOT NULL,
		PRIMARY KEY (user_id, entity, entity_id)
	)`,
	`CREATE TABLE IF NOT EXISTS sync_batches (
		user_id TEXT NOT NULL,
		batch_id TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		PRIMARY KEY (user_id, batch_id)
	)`,
	`CREATE INDEX IF NOT EXISTS idx_lists_seq ON lists(user_id, seq)`,
	`CREATE INDEX IF NOT EXISTS idx_tasks_seq ON tasks(user_id, seq)`,
	`CREATE INDEX IF NOT EXISTS idx_tombstones_seq ON tombstones(user_id, seq)`,
}

// Open creates (or opens) the SQLite file and prepares the schema.
func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A single connection keeps write transactions from fighting over the
	// SQLite write lock; throughput is more than enough for this workload.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	for _, stmt := range schemaStatements {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	// 兼容 0.1.x 的旧库：补列与默认设置，失败则拒绝启动而不是带着半套 schema 运行。
	if err := migrateColumns(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate columns: %w", err)
	}
	if err := seedSettings(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("seed settings: %w", err)
	}
	return &Store{db: db}, nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateEmail(email string) error {
	if len(email) > 254 || !emailPattern.MatchString(email) {
		return ErrInvalidEmail
	}
	return nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Register creates a user and returns a fresh session token.
// The first account created through setup becomes an admin; registration always creates users.
func (s *Store) Register(email, password string) (*User, string, error) {
	settings, err := s.Settings()
	if err != nil {
		return nil, "", err
	}
	if !settings.AllowRegistration {
		return nil, "", ErrRegistrationClosed
	}
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return nil, "", err
	}
	if utf8.RuneCountInString(password) < 8 {
		return nil, "", ErrWeakPassword
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, "", err
	}
	id, err := randomHex(16)
	if err != nil {
		return nil, "", err
	}
	createdAt := nowMillis()

	// 初始化之前禁止注册，避免出现“有用户但没有管理员”的实例。
	tx, err := s.db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()
	var existing int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&existing); err != nil {
		return nil, "", err
	}
	if existing == 0 {
		return nil, "", ErrSetupRequired
	}
	if _, err := tx.Exec(
		`INSERT INTO users (id, email, password_hash, role, disabled, display_name, email_verified, seq, created_at)
		 VALUES (?, ?, ?, ?, 0, '', 0, 0, ?)`,
		id, email, string(passwordHash), RoleUser, createdAt,
	); err != nil {
		if isUniqueViolation(err) {
			return nil, "", ErrEmailTaken
		}
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	token, err := s.createSession(id, "", "")
	if err != nil {
		return nil, "", err
	}
	return &User{ID: id, Email: email, Role: RoleUser, CreatedAt: createdAt}, token, nil
}

// Login verifies credentials and returns a fresh session token.
// Consecutive failures lock the account for a configurable window.
func (s *Store) Login(email, password, userAgent, ip string) (*User, string, error) {
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return nil, "", ErrInvalidCredentials
	}
	var (
		id            string
		passwordHash  string
		role          string
		displayName   string
		disabled      int
		emailVerified int
		failed        int
		lockedUntil   int64
		createdAt     int64
	)
	err := s.db.QueryRow(
		`SELECT id, password_hash, role, display_name, disabled, email_verified,
		        failed_attempts, locked_until, created_at
		 FROM users WHERE email = ?`,
		email,
	).Scan(&id, &passwordHash, &role, &displayName, &disabled, &emailVerified, &failed, &lockedUntil, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrInvalidCredentials
	}
	if err != nil {
		return nil, "", err
	}
	if disabled != 0 {
		return nil, "", ErrAccountDisabled
	}

	now := nowMillis()
	if lockedUntil > now {
		return nil, "", &AccountLockedError{RetryAfter: time.Duration(lockedUntil-now) * time.Millisecond}
	}

	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)) != nil {
		settings, settingsErr := s.Settings()
		if settingsErr != nil {
			return nil, "", settingsErr
		}
		attempts := failed + 1
		if attempts >= settings.MaxLoginAttempts {
			lockMillis := int64(settings.LockoutMinutes) * 60 * 1000
			until := now + lockMillis
			if _, updateErr := s.db.Exec(
				`UPDATE users SET failed_attempts = 0, locked_until = ? WHERE id = ?`, until, id,
			); updateErr != nil {
				return nil, "", updateErr
			}
			return nil, "", &AccountLockedError{RetryAfter: time.Duration(lockMillis) * time.Millisecond}
		}
		if _, updateErr := s.db.Exec(
			`UPDATE users SET failed_attempts = ? WHERE id = ?`, attempts, id,
		); updateErr != nil {
			return nil, "", updateErr
		}
		return nil, "", ErrInvalidCredentials
	}

	// 登录成功：清空失败计数与锁定时间。
	if _, err := s.db.Exec(
		`UPDATE users SET failed_attempts = 0, locked_until = 0 WHERE id = ?`, id,
	); err != nil {
		return nil, "", err
	}

	token, err := s.createSession(id, userAgent, ip)
	if err != nil {
		return nil, "", err
	}
	return &User{
		ID: id, Email: email, Role: role, DisplayName: displayName,
		Disabled: false, EmailVerified: emailVerified != 0, CreatedAt: createdAt,
	}, token, nil
}

func (s *Store) createSession(userID, userAgent, ip string) (string, error) {
	token, err := randomHex(32)
	if err != nil {
		return "", err
	}
	settings, err := s.Settings()
	if err != nil {
		return "", err
	}
	days := settings.SessionDays
	if days < 1 || days > 365 {
		days = 30
	}
	now := nowMillis()
	expiresAt := now + int64(days)*24*60*60*1000
	if _, err := s.db.Exec(
		`INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at, user_agent, ip)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		hashToken(token), userID, now, now, expiresAt, truncate(userAgent, 256), truncate(ip, 64),
	); err != nil {
		return "", err
	}
	return token, nil
}

// Authenticate resolves a bearer token to an active user.
func (s *Store) Authenticate(token string) (*User, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	var (
		user          User
		expiresAt     int64
		disabled      int
		emailVerified int
		tokenHash     = hashToken(token)
	)
	err := s.db.QueryRow(
		`SELECT u.id, u.email, u.role, u.display_name, u.disabled, u.email_verified, u.created_at, s.expires_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`, tokenHash,
	).Scan(&user.ID, &user.Email, &user.Role, &user.DisplayName, &disabled, &emailVerified, &user.CreatedAt, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	if expiresAt <= nowMillis() {
		if _, delErr := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash); delErr != nil {
			return nil, delErr
		}
		return nil, ErrUnauthorized
	}
	if disabled != 0 {
		return nil, ErrAccountDisabled
	}
	user.Disabled = disabled != 0
	user.EmailVerified = emailVerified != 0
	// 顺手刷新 last_seen_at，便于会话列表展示；失败不影响鉴权结果。
	_, _ = s.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, nowMillis(), tokenHash)
	return &user, nil
}

// Sync applies the client changes and returns the delta since req.Cursor.
//
// Everything runs inside one transaction: either the batch is fully applied
// and recorded, or nothing changes. Replaying a known batchId skips the
// mutation phase entirely while still returning fresh delta data.
func (s *Store) Sync(userID string, req *SyncRequest) (*SyncResponse, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var seq int64
	if err := tx.QueryRow(`SELECT seq FROM users WHERE id = ?`, userID).Scan(&seq); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}

	var marker int
	err = tx.QueryRow(`SELECT 1 FROM sync_batches WHERE user_id = ? AND batch_id = ?`, userID, req.BatchID).Scan(&marker)
	alreadyApplied := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	if !alreadyApplied {
		if _, err := tx.Exec(
			`INSERT INTO sync_batches (user_id, batch_id, created_at) VALUES (?, ?, ?)`,
			userID, req.BatchID, nowMillis(),
		); err != nil {
			return nil, err
		}
		// Lists first so that tasks in the same batch can reference them.
		for _, list := range req.Changes.Lists {
			if err := applyList(tx, userID, list, &seq); err != nil {
				return nil, err
			}
		}
		for _, task := range req.Changes.Tasks {
			if err := applyTask(tx, userID, task, &seq); err != nil {
				return nil, err
			}
		}
		for _, tomb := range req.Changes.Tombstones {
			if err := applyTombstone(tx, userID, tomb, &seq); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`UPDATE users SET seq = ? WHERE id = ?`, seq, userID); err != nil {
			return nil, err
		}
	}

	resp := &SyncResponse{Cursor: seq, Lists: []List{}, Tasks: []Task{}, Tombstones: []Tombstone{}}
	if err := loadLists(tx, userID, req.Cursor, &resp.Lists); err != nil {
		return nil, err
	}
	if err := loadTasks(tx, userID, req.Cursor, &resp.Tasks); err != nil {
		return nil, err
	}
	if err := loadTombstones(tx, userID, req.Cursor, &resp.Tombstones); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return resp, nil
}

// applyList upserts one list under last-write-wins rules.
func applyList(tx *sql.Tx, userID string, list List, seq *int64) error {
	if strings.TrimSpace(list.ID) == "" {
		return nil
	}
	rowUpdatedAt, rowExists, err := lookupUpdatedAt(tx, "lists", userID, list.ID)
	if err != nil {
		return err
	}
	tombDeletedAt, tombExists, err := lookupTombstone(tx, userID, "list", list.ID)
	if err != nil {
		return err
	}
	// A tombstone that is at least as new as the record wins.
	if tombExists && tombDeletedAt >= list.UpdatedAt {
		return nil
	}
	if rowExists && rowUpdatedAt >= list.UpdatedAt {
		return nil
	}
	*seq++
	if _, err := tx.Exec(
		`INSERT INTO lists (user_id, id, name, color, created_at, updated_at, seq)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, id) DO UPDATE SET
			name = excluded.name,
			color = excluded.color,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at,
			seq = excluded.seq`,
		userID, list.ID, list.Name, list.Color, list.CreatedAt, list.UpdatedAt, *seq,
	); err != nil {
		return err
	}
	if tombExists {
		if _, err := tx.Exec(
			`DELETE FROM tombstones WHERE user_id = ? AND entity = 'list' AND entity_id = ?`,
			userID, list.ID,
		); err != nil {
			return err
		}
	}
	return nil
}

// applyTask upserts one task, skipping tasks whose parent list is unknown.
func applyTask(tx *sql.Tx, userID string, task Task, seq *int64) error {
	if strings.TrimSpace(task.ID) == "" {
		return nil
	}
	if strings.TrimSpace(task.ListID) == "" {
		return nil
	}
	var exists int
	err := tx.QueryRow(`SELECT 1 FROM lists WHERE user_id = ? AND id = ?`, userID, task.ListID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // orphan guard: never store a task without its list
	}
	if err != nil {
		return err
	}

	rowUpdatedAt, rowExists, err := lookupUpdatedAt(tx, "tasks", userID, task.ID)
	if err != nil {
		return err
	}
	tombDeletedAt, tombExists, err := lookupTombstone(tx, userID, "task", task.ID)
	if err != nil {
		return err
	}
	if tombExists && tombDeletedAt >= task.UpdatedAt {
		return nil
	}
	if rowExists && rowUpdatedAt >= task.UpdatedAt {
		return nil
	}
	*seq++
	if _, err := tx.Exec(
		`INSERT INTO tasks (user_id, id, list_id, title, completed, created_at, updated_at,
			completed_at, important, due_date, my_day_date, reminder_at, recurrence, seq)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, id) DO UPDATE SET
			list_id = excluded.list_id,
			title = excluded.title,
			completed = excluded.completed,
			created_at = excluded.created_at,
			updated_at = excluded.updated_at,
			completed_at = excluded.completed_at,
			important = excluded.important,
			due_date = excluded.due_date,
			my_day_date = excluded.my_day_date,
			reminder_at = excluded.reminder_at,
			recurrence = excluded.recurrence,
			seq = excluded.seq`,
		userID, task.ID, task.ListID, task.Title, boolToInt(task.Completed), task.CreatedAt, task.UpdatedAt,
		nullInt64(task.CompletedAt), boolToInt(task.Important), nullString(task.DueDate),
		nullString(task.MyDayDate), nullInt64(task.ReminderAt), normalizeRecurrence(task.Recurrence), *seq,
	); err != nil {
		return err
	}
	if tombExists {
		if _, err := tx.Exec(
			`DELETE FROM tombstones WHERE user_id = ? AND entity = 'task' AND entity_id = ?`,
			userID, task.ID,
		); err != nil {
			return err
		}
	}
	return nil
}

// applyTombstone deletes the entity row and records the tombstone.
func applyTombstone(tx *sql.Tx, userID string, tomb Tombstone, seq *int64) error {
	if strings.TrimSpace(tomb.ID) == "" {
		return nil
	}
	table := ""
	switch tomb.Entity {
	case "list":
		table = "lists"
	case "task":
		table = "tasks"
	default:
		return nil
	}
	tombDeletedAt, tombExists, err := lookupTombstone(tx, userID, tomb.Entity, tomb.ID)
	if err != nil {
		return err
	}
	if tombExists && tombDeletedAt >= tomb.DeletedAt {
		return nil
	}
	rowUpdatedAt, rowExists, err := lookupUpdatedAt(tx, table, userID, tomb.ID)
	if err != nil {
		return err
	}
	// A strictly newer record beats the deletion and stays alive.
	if rowExists && rowUpdatedAt >= tomb.DeletedAt {
		return nil
	}
	*seq++
	if rowExists {
		if _, err := tx.Exec(
			fmt.Sprintf(`DELETE FROM %s WHERE user_id = ? AND id = ?`, table), userID, tomb.ID,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO tombstones (user_id, entity, entity_id, deleted_at, seq)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, entity, entity_id) DO UPDATE SET
			deleted_at = excluded.deleted_at,
			seq = excluded.seq`,
		userID, tomb.Entity, tomb.ID, tomb.DeletedAt, *seq,
	); err != nil {
		return err
	}
	return nil
}

func lookupUpdatedAt(tx *sql.Tx, table, userID, id string) (int64, bool, error) {
	var updatedAt int64
	err := tx.QueryRow(
		fmt.Sprintf(`SELECT updated_at FROM %s WHERE user_id = ? AND id = ?`, table), userID, id,
	).Scan(&updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return updatedAt, true, nil
}

func lookupTombstone(tx *sql.Tx, userID, entity, id string) (int64, bool, error) {
	var deletedAt int64
	err := tx.QueryRow(
		`SELECT deleted_at FROM tombstones WHERE user_id = ? AND entity = ? AND entity_id = ?`,
		userID, entity, id,
	).Scan(&deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return deletedAt, true, nil
}

func loadLists(tx *sql.Tx, userID string, cursor int64, out *[]List) error {
	rows, err := tx.Query(
		`SELECT id, name, color, created_at, updated_at FROM lists
		 WHERE user_id = ? AND seq > ? ORDER BY seq`, userID, cursor,
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var list List
		if err := rows.Scan(&list.ID, &list.Name, &list.Color, &list.CreatedAt, &list.UpdatedAt); err != nil {
			return err
		}
		*out = append(*out, list)
	}
	return rows.Err()
}

func loadTasks(tx *sql.Tx, userID string, cursor int64, out *[]Task) error {
	rows, err := tx.Query(
		`SELECT id, list_id, title, completed, created_at, updated_at, completed_at, important,
			due_date, my_day_date, reminder_at, recurrence
		 FROM tasks WHERE user_id = ? AND seq > ? ORDER BY seq`, userID, cursor,
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			task        Task
			completed   int
			important   int
			completedAt sql.NullInt64
			reminderAt  sql.NullInt64
			dueDate     sql.NullString
			myDayDate   sql.NullString
			recurrence  sql.NullString
		)
		if err := rows.Scan(
			&task.ID, &task.ListID, &task.Title, &completed, &task.CreatedAt, &task.UpdatedAt,
			&completedAt, &important, &dueDate, &myDayDate, &reminderAt, &recurrence,
		); err != nil {
			return err
		}
		task.Completed = completed != 0
		task.Important = important != 0
		if completedAt.Valid {
			v := completedAt.Int64
			task.CompletedAt = &v
		}
		if reminderAt.Valid {
			v := reminderAt.Int64
			task.ReminderAt = &v
		}
		if dueDate.Valid {
			v := dueDate.String
			task.DueDate = &v
		}
		if myDayDate.Valid {
			v := myDayDate.String
			task.MyDayDate = &v
		}
		if recurrence.Valid && json.Valid([]byte(recurrence.String)) {
			task.Recurrence = json.RawMessage(recurrence.String)
		}
		*out = append(*out, task)
	}
	return rows.Err()
}

func loadTombstones(tx *sql.Tx, userID string, cursor int64, out *[]Tombstone) error {
	rows, err := tx.Query(
		`SELECT entity, entity_id, deleted_at FROM tombstones
		 WHERE user_id = ? AND seq > ? ORDER BY seq`, userID, cursor,
	)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tomb Tombstone
		if err := rows.Scan(&tomb.Entity, &tomb.ID, &tomb.DeletedAt); err != nil {
			return err
		}
		*out = append(*out, tomb)
	}
	return rows.Err()
}

// normalizeRecurrence keeps only valid JSON objects, everything else becomes NULL.
func normalizeRecurrence(raw json.RawMessage) *string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if !json.Valid([]byte(trimmed)) {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return nil
	}
	if _, ok := value.(map[string]any); !ok {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(trimmed)); err != nil {
		return nil
	}
	out := buf.String()
	return &out
}

func nullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func nullString(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

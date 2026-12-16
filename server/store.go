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
	"log"
	"regexp"
	"sort"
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
	ErrPasswordTooLong    = errors.New("密码不能超过 72 字节（bcrypt 上限，中文约 24 个字符）")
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
	// ErrSyncResponseTooLarge 表示单次增量超出响应预算，需要客户端减小数据或管理员介入。
	ErrSyncResponseTooLarge = errors.New("同步增量超出单次响应上限，请清理超长任务或联系管理员")
	// ErrFieldTooLong 表示同步载荷里有超长字段，属于客户端可修正的输入错误。
	ErrFieldTooLong = errors.New("字段超出长度上限")
)

const (
	// maxBatchIDLen bounds the idempotency key accepted by /api/sync.
	maxBatchIDLen = 128
	// maxSyncDeltaRows 是单个同步响应最多返回的实体条数；超出时通过 hasMore 分页，
	// 避免把整个账号一次性塞进一个响应（旧实现没有上限）。
	maxSyncDeltaRows = 500
	// maxSyncResponseBytes 是单响应的大致字节上限（保守估算，不需要真实序列化）。
	// 单条超大记录（例如超长标题）会命中它并返回 SYNC_RESPONSE_TOO_LARGE。
	maxSyncResponseBytes = 4 << 20
	// 单字段上限：在写入时挡住超大记录，避免它们把增量撑爆。
	maxTaskTitleRunes = 2000
	maxListNameRunes  = 200
	maxColorRunes     = 32
	maxRecurrenceLen  = 4096
	maxEntityIDLen    = 128
	// syncBatchRetention 是幂等批次键的保留时长。
	syncBatchRetention = 30 * 24 * time.Hour
	// maxInParams 限制单条 IN 查询的占位符数量，兼容较低变量上限的 SQLite 构建。
	maxInParams = 400
	// lastSeenRefreshInterval 是会话 last_seen_at 的最小回写间隔。
	lastSeenRefreshInterval = time.Minute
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
// HasMore 为 true 时表示还有增量没返回，客户端应用完本页后应立即用返回的 cursor 再同步一次。
type SyncResponse struct {
	Cursor     int64       `json:"cursor"`
	HasMore    bool        `json:"hasMore,omitempty"`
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
	`CREATE INDEX IF NOT EXISTS idx_sync_batches_created ON sync_batches(user_id, created_at)`,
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
	//
	// 实测对照（WAL + busy_timeout 5s，16 并发、每批 5 个任务）：
	//   MaxOpenConns=1  1023 req/s，p50 13.5ms，p95 32ms，0 错误
	//   MaxOpenConns=4   509/800 请求失败（deferred 事务升级写锁触发 SQLITE_BUSY_SNAPSHOT）
	//   MaxOpenConns=4 + _txlock=immediate  1084 req/s，p50 8.8ms，但尾部出现 2s 尖刺
	// 结论：SQLite 本身单写者，多连接只多出锁等待与尾延迟风险，收益 ~6%，因此保持 1 连接。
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
	if err := repairOrphanTasks(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("repair orphan tasks: %w", err)
	}
	return &Store{db: db}, nil
}

// repairOrphanTasks 清掉早期版本遗留的孤儿任务（所属清单已不存在）。
// 这些行既不会被任何客户端展示，也会一直出现在同步增量里。
func repairOrphanTasks(db *sql.DB) error {
	result, err := db.Exec(`DELETE FROM tasks WHERE NOT EXISTS (
		SELECT 1 FROM lists WHERE lists.user_id = tasks.user_id AND lists.id = tasks.list_id)`)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err == nil && affected > 0 {
		log.Printf("已清理 %d 条孤儿任务（所属清单已删除）", affected)
	}
	return nil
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
// last_seen_at 只在超过 lastSeenRefreshInterval 时才回写：鉴权属于读路径，
// 每个请求都写库会让读请求排在写事务后面（实测多花 27% 时间）。
func (s *Store) Authenticate(token string) (*User, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	var (
		user          User
		expiresAt     int64
		lastSeenAt    int64
		disabled      int
		emailVerified int
		tokenHash     = hashToken(token)
	)
	err := s.db.QueryRow(
		`SELECT u.id, u.email, u.role, u.display_name, u.disabled, u.email_verified, u.created_at,
		        s.expires_at, s.last_seen_at
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`, tokenHash,
	).Scan(&user.ID, &user.Email, &user.Role, &user.DisplayName, &disabled, &emailVerified,
		&user.CreatedAt, &expiresAt, &lastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	now := nowMillis()
	if expiresAt <= now {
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
	// 节流回写，失败不影响鉴权结果。
	if now-lastSeenAt >= int64(lastSeenRefreshInterval/time.Millisecond) {
		_, _ = s.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, tokenHash)
	}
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
		// 保留策略：只保留最近 syncBatchRetention 内的幂等键，避免表无限增长。
		if _, err := tx.Exec(
			`DELETE FROM sync_batches WHERE user_id = ? AND created_at < ?`,
			userID, nowMillis()-int64(syncBatchRetention/time.Millisecond),
		); err != nil {
			return nil, err
		}
		ctx, err := loadApplyContext(tx, userID, req)
		if err != nil {
			return nil, err
		}
		// Lists first so that tasks in the same batch can reference them.
		for _, list := range req.Changes.Lists {
			if err := applyList(tx, userID, list, ctx, &seq); err != nil {
				return nil, err
			}
		}
		for _, task := range req.Changes.Tasks {
			if err := applyTask(tx, userID, task, ctx, &seq); err != nil {
				return nil, err
			}
		}
		for _, tomb := range req.Changes.Tombstones {
			if err := applyTombstone(tx, userID, tomb, ctx, &seq); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`UPDATE users SET seq = ? WHERE id = ?`, seq, userID); err != nil {
			return nil, err
		}
	}

	resp, err := loadDelta(tx, userID, req.Cursor, seq)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return resp, nil
}

// applyContext 预加载一批变更涉及的现有行状态与墓碑，
// 把「每条记录 4 条 SELECT」压成「每批 4 条 IN 查询」。
type applyContext struct {
	listUpdated map[string]int64
	taskUpdated map[string]int64
	listTomb    map[string]int64
	taskTomb    map[string]int64
	knownLists  map[string]struct{}
}

func loadApplyContext(tx *sql.Tx, userID string, req *SyncRequest) (*applyContext, error) {
	ctx := &applyContext{
		listUpdated: map[string]int64{},
		taskUpdated: map[string]int64{},
		listTomb:    map[string]int64{},
		taskTomb:    map[string]int64{},
		knownLists:  map[string]struct{}{},
	}
	listIDs := make([]string, 0, len(req.Changes.Lists)+len(req.Changes.Tasks))
	taskIDs := make([]string, 0, len(req.Changes.Tasks)+len(req.Changes.Tombstones))
	seenList := map[string]struct{}{}
	addList := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seenList[id]; ok {
			return
		}
		seenList[id] = struct{}{}
		listIDs = append(listIDs, id)
	}
	seenTask := map[string]struct{}{}
	addTask := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seenTask[id]; ok {
			return
		}
		seenTask[id] = struct{}{}
		taskIDs = append(taskIDs, id)
	}
	for _, list := range req.Changes.Lists {
		addList(list.ID)
	}
	for _, task := range req.Changes.Tasks {
		addTask(task.ID)
		addList(task.ListID)
	}
	for _, tomb := range req.Changes.Tombstones {
		switch tomb.Entity {
		case "list":
			addList(tomb.ID)
		case "task":
			addTask(tomb.ID)
		}
	}

	for _, chunk := range chunkIDs(listIDs) {
		rows, err := tx.Query(
			`SELECT id, updated_at FROM lists WHERE user_id = ? AND id IN (`+placeholders(len(chunk))+`)`,
			prependArg(userID, chunk)...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var updatedAt int64
			if err := rows.Scan(&id, &updatedAt); err != nil {
				rows.Close()
				return nil, err
			}
			ctx.listUpdated[id] = updatedAt
			ctx.knownLists[id] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	for _, chunk := range chunkIDs(taskIDs) {
		rows, err := tx.Query(
			`SELECT id, updated_at FROM tasks WHERE user_id = ? AND id IN (`+placeholders(len(chunk))+`)`,
			prependArg(userID, chunk)...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var updatedAt int64
			if err := rows.Scan(&id, &updatedAt); err != nil {
				rows.Close()
				return nil, err
			}
			ctx.taskUpdated[id] = updatedAt
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	if err := loadTombstonesInto(tx, userID, "list", listIDs, ctx.listTomb); err != nil {
		return nil, err
	}
	if err := loadTombstonesInto(tx, userID, "task", taskIDs, ctx.taskTomb); err != nil {
		return nil, err
	}
	return ctx, nil
}

func loadTombstonesInto(tx *sql.Tx, userID, entity string, ids []string, out map[string]int64) error {
	for _, chunk := range chunkIDs(ids) {
		rows, err := tx.Query(
			`SELECT entity_id, deleted_at FROM tombstones
			 WHERE user_id = ? AND entity = ? AND entity_id IN (`+placeholders(len(chunk))+`)`,
			prependArg(userID, append([]string{entity}, chunk...))...,
		)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var deletedAt int64
			if err := rows.Scan(&id, &deletedAt); err != nil {
				rows.Close()
				return err
			}
			out[id] = deletedAt
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	return nil
}

// applyList upserts one list under last-write-wins rules.
func applyList(tx *sql.Tx, userID string, list List, ctx *applyContext, seq *int64) error {
	if strings.TrimSpace(list.ID) == "" {
		return nil
	}
	if err := validateList(list); err != nil {
		return err
	}
	rowUpdatedAt, rowExists := ctx.listUpdated[list.ID]
	tombDeletedAt, tombExists := ctx.listTomb[list.ID]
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
	ctx.listUpdated[list.ID] = list.UpdatedAt
	ctx.knownLists[list.ID] = struct{}{}
	if tombExists {
		if _, err := tx.Exec(
			`DELETE FROM tombstones WHERE user_id = ? AND entity = 'list' AND entity_id = ?`,
			userID, list.ID,
		); err != nil {
			return err
		}
		delete(ctx.listTomb, list.ID)
	}
	return nil
}

// applyTask upserts one task, skipping tasks whose parent list is unknown.
func applyTask(tx *sql.Tx, userID string, task Task, ctx *applyContext, seq *int64) error {
	if strings.TrimSpace(task.ID) == "" {
		return nil
	}
	if strings.TrimSpace(task.ListID) == "" {
		return nil
	}
	if err := validateTask(task); err != nil {
		return err
	}
	if _, ok := ctx.knownLists[task.ListID]; !ok {
		return nil // orphan guard: never store a task without its list
	}

	rowUpdatedAt, rowExists := ctx.taskUpdated[task.ID]
	tombDeletedAt, tombExists := ctx.taskTomb[task.ID]
	if tombExists && tombDeletedAt >= task.UpdatedAt {
		return nil
	}
	if rowExists && rowUpdatedAt >= task.UpdatedAt {
		return nil
	}
	*seq++
	// 用 INSERT OR REPLACE 而不是 ON CONFLICT DO UPDATE：modernc 驱动每次执行都会重新解析
	// SQL（见 stmt.exec → prepareV2），语句越短解析越省；这里 14 列全部由客户端提供，
	// 表上没有触发器与外键，REPLACE 的「删+插」与整行 UPDATE 结果一致。
	if _, err := tx.Exec(
		`INSERT OR REPLACE INTO tasks (user_id, id, list_id, title, completed, created_at, updated_at,
			completed_at, important, due_date, my_day_date, reminder_at, recurrence, seq)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, task.ID, task.ListID, task.Title, boolToInt(task.Completed), task.CreatedAt, task.UpdatedAt,
		nullInt64(task.CompletedAt), boolToInt(task.Important), nullString(task.DueDate),
		nullString(task.MyDayDate), nullInt64(task.ReminderAt), normalizeRecurrence(task.Recurrence), *seq,
	); err != nil {
		return err
	}
	ctx.taskUpdated[task.ID] = task.UpdatedAt
	if tombExists {
		if _, err := tx.Exec(
			`DELETE FROM tombstones WHERE user_id = ? AND entity = 'task' AND entity_id = ?`,
			userID, task.ID,
		); err != nil {
			return err
		}
		delete(ctx.taskTomb, task.ID)
	}
	return nil
}

// validateList 挡住会把同步增量撑爆的超长字段。
func validateList(list List) error {
	if len(list.ID) > maxEntityIDLen {
		return fmt.Errorf("%w：清单 id 最多 %d 字节", ErrFieldTooLong, maxEntityIDLen)
	}
	if utf8.RuneCountInString(list.Name) > maxListNameRunes {
		return fmt.Errorf("%w：清单名称最多 %d 个字符", ErrFieldTooLong, maxListNameRunes)
	}
	if utf8.RuneCountInString(list.Color) > maxColorRunes {
		return fmt.Errorf("%w：清单颜色最多 %d 个字符", ErrFieldTooLong, maxColorRunes)
	}
	return nil
}

// validateTask 同上，覆盖标题、id 与重复规则 JSON。
func validateTask(task Task) error {
	if len(task.ID) > maxEntityIDLen || len(task.ListID) > maxEntityIDLen {
		return fmt.Errorf("%w：任务 id 最多 %d 字节", ErrFieldTooLong, maxEntityIDLen)
	}
	if utf8.RuneCountInString(task.Title) > maxTaskTitleRunes {
		return fmt.Errorf("%w：任务标题最多 %d 个字符", ErrFieldTooLong, maxTaskTitleRunes)
	}
	if len(task.Recurrence) > maxRecurrenceLen {
		return fmt.Errorf("%w：重复规则最多 %d 字节", ErrFieldTooLong, maxRecurrenceLen)
	}
	return nil
}

// applyTombstone deletes the entity row and records the tombstone.
// 删除清单时会级联删除其下任务，并为每个任务补一条任务墓碑：
// 数据模型里没有软删列，墓碑就是既有的删除机制；提前写墓碑可以让其它端
// 一轮收敛，而不是等下轮把孤儿任务回传成墓碑。
func applyTombstone(tx *sql.Tx, userID string, tomb Tombstone, ctx *applyContext, seq *int64) error {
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
	tombDeletedAt, tombExists := ctx.listTomb[tomb.ID]
	if tomb.Entity == "task" {
		tombDeletedAt, tombExists = ctx.taskTomb[tomb.ID]
	}
	if tombExists && tombDeletedAt >= tomb.DeletedAt {
		return nil
	}
	rowUpdatedAt, rowExists := ctx.listUpdated[tomb.ID]
	if tomb.Entity == "task" {
		rowUpdatedAt, rowExists = ctx.taskUpdated[tomb.ID]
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
		if tomb.Entity == "list" {
			delete(ctx.listUpdated, tomb.ID)
			delete(ctx.knownLists, tomb.ID)
		} else {
			delete(ctx.taskUpdated, tomb.ID)
		}
	}
	if tomb.Entity == "list" {
		if err := cascadeListTasks(tx, userID, tomb.ID, tomb.DeletedAt, ctx, seq); err != nil {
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
	if tomb.Entity == "list" {
		ctx.listTomb[tomb.ID] = tomb.DeletedAt
	} else {
		ctx.taskTomb[tomb.ID] = tomb.DeletedAt
	}
	return nil
}

// cascadeListTasks 在同一个事务内清掉清单下的任务，并写入任务墓碑。
func cascadeListTasks(tx *sql.Tx, userID, listID string, deletedAt int64, ctx *applyContext, seq *int64) error {
	rows, err := tx.Query(
		`SELECT id, updated_at FROM tasks WHERE user_id = ? AND list_id = ?`, userID, listID,
	)
	if err != nil {
		return err
	}
	type taskRef struct {
		id        string
		updatedAt int64
	}
	var tasks []taskRef
	for rows.Next() {
		var ref taskRef
		if err := rows.Scan(&ref.id, &ref.updatedAt); err != nil {
			rows.Close()
			return err
		}
		tasks = append(tasks, ref)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(tasks) == 0 {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM tasks WHERE user_id = ? AND list_id = ?`, userID, listID); err != nil {
		return err
	}
	for _, task := range tasks {
		// 墓碑必须不早于任务自身的 updated_at，否则其它端会把它当"并发编辑"保留下来。
		deleted := deletedAt
		if task.updatedAt >= deleted {
			deleted = task.updatedAt + 1
		}
		*seq++
		if _, err := tx.Exec(
			`INSERT INTO tombstones (user_id, entity, entity_id, deleted_at, seq)
			 VALUES (?, 'task', ?, ?, ?)
			 ON CONFLICT(user_id, entity, entity_id) DO UPDATE SET
				deleted_at = excluded.deleted_at,
				seq = excluded.seq`,
			userID, task.id, deleted, *seq,
		); err != nil {
			return err
		}
		delete(ctx.taskUpdated, task.id)
		ctx.taskTomb[task.id] = deleted
	}
	return nil
}

// deltaRow 是增量游标上的一行；seq 在用户维度严格递增，用于合并三张表后分页。
type deltaRow struct {
	seq  int64
	kind string
	list List
	task Task
	tomb Tombstone
}

// loadDelta 返回 seq > cursor 的增量，最多 maxSyncDeltaRows 行。
// 三张表各取 limit+1 行后按 seq 合并，保证返回的 cursor 永远只推进到"已完整交付"的位置。
func loadDelta(tx *sql.Tx, userID string, cursor, currentSeq int64) (*SyncResponse, error) {
	limit := maxSyncDeltaRows
	rows, err := loadDeltaRows(tx, userID, cursor, limit+1)
	if err != nil {
		return nil, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}

	resp := &SyncResponse{
		Cursor: currentSeq, HasMore: hasMore,
		Lists: []List{}, Tasks: []Task{}, Tombstones: []Tombstone{},
	}
	budget := 0
	for _, row := range rows {
		switch row.kind {
		case "list":
			resp.Lists = append(resp.Lists, row.list)
			budget += 96 + len(row.list.ID) + len(row.list.Name) + len(row.list.Color)
		case "task":
			resp.Tasks = append(resp.Tasks, row.task)
			budget += 160 + len(row.task.ID) + len(row.task.ListID) + len(row.task.Title) +
				len(row.task.Recurrence)
		default:
			resp.Tombstones = append(resp.Tombstones, row.tomb)
			budget += 96 + len(row.tomb.ID)
		}
	}
	if budget > maxSyncResponseBytes {
		return nil, ErrSyncResponseTooLarge
	}
	if hasMore && len(rows) > 0 {
		// 只把 cursor 推进到本页最后一行，剩余增量在下一页继续。
		resp.Cursor = rows[len(rows)-1].seq
	}
	return resp, nil
}

func loadDeltaRows(tx *sql.Tx, userID string, cursor int64, limit int) ([]deltaRow, error) {
	var rows []deltaRow

	listRows, err := tx.Query(
		`SELECT seq, id, name, color, created_at, updated_at FROM lists
		 WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`, userID, cursor, limit,
	)
	if err != nil {
		return nil, err
	}
	for listRows.Next() {
		var row deltaRow
		if err := listRows.Scan(&row.seq, &row.list.ID, &row.list.Name, &row.list.Color,
			&row.list.CreatedAt, &row.list.UpdatedAt); err != nil {
			listRows.Close()
			return nil, err
		}
		row.kind = "list"
		rows = append(rows, row)
	}
	if err := listRows.Err(); err != nil {
		listRows.Close()
		return nil, err
	}
	listRows.Close()

	taskRows, err := tx.Query(
		`SELECT seq, id, list_id, title, completed, created_at, updated_at, completed_at, important,
			due_date, my_day_date, reminder_at, recurrence
		 FROM tasks WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`, userID, cursor, limit,
	)
	if err != nil {
		return nil, err
	}
	for taskRows.Next() {
		var (
			row         deltaRow
			completed   int
			important   int
			completedAt sql.NullInt64
			reminderAt  sql.NullInt64
			dueDate     sql.NullString
			myDayDate   sql.NullString
			recurrence  sql.NullString
		)
		if err := taskRows.Scan(
			&row.seq, &row.task.ID, &row.task.ListID, &row.task.Title, &completed,
			&row.task.CreatedAt, &row.task.UpdatedAt, &completedAt, &important,
			&dueDate, &myDayDate, &reminderAt, &recurrence,
		); err != nil {
			taskRows.Close()
			return nil, err
		}
		row.kind = "task"
		row.task.Completed = completed != 0
		row.task.Important = important != 0
		if completedAt.Valid {
			v := completedAt.Int64
			row.task.CompletedAt = &v
		}
		if reminderAt.Valid {
			v := reminderAt.Int64
			row.task.ReminderAt = &v
		}
		if dueDate.Valid {
			v := dueDate.String
			row.task.DueDate = &v
		}
		if myDayDate.Valid {
			v := myDayDate.String
			row.task.MyDayDate = &v
		}
		if recurrence.Valid && json.Valid([]byte(recurrence.String)) {
			row.task.Recurrence = json.RawMessage(recurrence.String)
		}
		rows = append(rows, row)
	}
	if err := taskRows.Err(); err != nil {
		taskRows.Close()
		return nil, err
	}
	taskRows.Close()

	tombRows, err := tx.Query(
		`SELECT seq, entity, entity_id, deleted_at FROM tombstones
		 WHERE user_id = ? AND seq > ? ORDER BY seq LIMIT ?`, userID, cursor, limit,
	)
	if err != nil {
		return nil, err
	}
	for tombRows.Next() {
		var row deltaRow
		if err := tombRows.Scan(&row.seq, &row.tomb.Entity, &row.tomb.ID, &row.tomb.DeletedAt); err != nil {
			tombRows.Close()
			return nil, err
		}
		row.kind = "tombstone"
		rows = append(rows, row)
	}
	if err := tombRows.Err(); err != nil {
		tombRows.Close()
		return nil, err
	}
	tombRows.Close()

	sort.Slice(rows, func(i, j int) bool { return rows[i].seq < rows[j].seq })
	return rows, nil
}

// placeholders 生成 "?,?,?" 形式的占位符。
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat("?,", n-1) + "?"
}

// chunkIDs 把 id 列表切成不超过 maxInParams 的块。
func chunkIDs(ids []string) [][]string {
	if len(ids) == 0 {
		return nil
	}
	chunks := make([][]string, 0, (len(ids)+maxInParams-1)/maxInParams)
	for start := 0; start < len(ids); start += maxInParams {
		end := start + maxInParams
		if end > len(ids) {
			end = len(ids)
		}
		chunks = append(chunks, ids[start:end])
	}
	return chunks
}

// prependArg 把 userID 放到参数列表最前面。
func prependArg(userID string, ids []string) []any {
	args := make([]any, 0, len(ids)+1)
	args = append(args, userID)
	for _, id := range ids {
		args = append(args, id)
	}
	return args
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

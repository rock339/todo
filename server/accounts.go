package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// 本文件承载 0.2.0 新增的账户生命周期、会话、系统设置与审计存储逻辑。
// store.go 只保留同步主链路，便于对照 0.1.x 行为。

const (
	settingSiteName          = "siteName"
	settingAllowRegistration = "allowRegistration"
	settingSessionDays       = "sessionDays"
	settingRequireEmail      = "requireEmailVerification"
	settingMaxLoginAttempts  = "maxLoginAttempts"
	settingLockoutMinutes    = "lockoutMinutes"

	defaultSiteName         = "To Do"
	defaultSessionDays      = 30
	defaultMaxLoginAttempts = 5
	defaultLockoutMinutes   = 15
)

// migrateColumns 给 0.1.x 的旧库补列；SQLite 不支持 ADD COLUMN IF NOT EXISTS。
func migrateColumns(db *sql.DB) error {
	columns := []struct {
		table  string
		column string
		ddl    string
	}{
		{"users", "role", "ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'user'"},
		{"users", "disabled", "ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0"},
		{"users", "display_name", "ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT ''"},
		{"users", "email_verified", "ALTER TABLE users ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 0"},
		{"users", "failed_attempts", "ALTER TABLE users ADD COLUMN failed_attempts INTEGER NOT NULL DEFAULT 0"},
		{"users", "locked_until", "ALTER TABLE users ADD COLUMN locked_until INTEGER NOT NULL DEFAULT 0"},
		{"sessions", "created_at", "ALTER TABLE sessions ADD COLUMN created_at INTEGER NOT NULL DEFAULT 0"},
		{"sessions", "last_seen_at", "ALTER TABLE sessions ADD COLUMN last_seen_at INTEGER NOT NULL DEFAULT 0"},
		{"sessions", "user_agent", "ALTER TABLE sessions ADD COLUMN user_agent TEXT NOT NULL DEFAULT ''"},
		{"sessions", "ip", "ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT ''"},
	}
	for _, item := range columns {
		exists, err := hasColumn(db, item.table, item.column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := db.Exec(item.ddl); err != nil {
			return fmt.Errorf("add %s.%s: %w", item.table, item.column, err)
		}
	}
	return nil
}

func hasColumn(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid      int
			name     string
			dataType string
			notNull  int
			defaultV sql.NullString
			pk       int
		)
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultV, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func seedSettings(db *sql.DB) error {
	defaults := map[string]string{
		settingSiteName:          defaultSiteName,
		settingAllowRegistration: "true",
		settingSessionDays:       strconv.Itoa(defaultSessionDays),
		settingRequireEmail:      "false",
		settingMaxLoginAttempts:  strconv.Itoa(defaultMaxLoginAttempts),
		settingLockoutMinutes:    strconv.Itoa(defaultLockoutMinutes),
	}
	for key, value := range defaults {
		if _, err := db.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, key, value); err != nil {
			return err
		}
	}
	return nil
}

func truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func hashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < 8 {
		return "", ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// Settings returns the current runtime options.
func (s *Store) Settings() (Settings, error) {
	out := Settings{
		SiteName:          defaultSiteName,
		AllowRegistration: true,
		SessionDays:       defaultSessionDays,
		MaxLoginAttempts:  defaultMaxLoginAttempts,
		LockoutMinutes:    defaultLockoutMinutes,
	}
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return out, err
		}
		switch key {
		case settingSiteName:
			if strings.TrimSpace(value) != "" {
				out.SiteName = value
			}
		case settingAllowRegistration:
			out.AllowRegistration = value == "true" || value == "1"
		case settingSessionDays:
			if days, err := strconv.Atoi(value); err == nil && days >= 1 && days <= 365 {
				out.SessionDays = days
			}
		case settingRequireEmail:
			out.RequireEmailVerification = value == "true" || value == "1"
		case settingMaxLoginAttempts:
			if attempts, err := strconv.Atoi(value); err == nil && attempts >= 1 && attempts <= 20 {
				out.MaxLoginAttempts = attempts
			}
		case settingLockoutMinutes:
			if minutes, err := strconv.Atoi(value); err == nil && minutes >= 1 && minutes <= 1440 {
				out.LockoutMinutes = minutes
			}
		}
	}
	return out, rows.Err()
}

// UpdateSettings validates and persists all options.
func (s *Store) UpdateSettings(next Settings) (Settings, error) {
	next.SiteName = strings.TrimSpace(next.SiteName)
	if next.SiteName == "" || utf8.RuneCountInString(next.SiteName) > 80 {
		return Settings{}, fmt.Errorf("站点名称需为 1-80 个字符")
	}
	if next.SessionDays < 1 || next.SessionDays > 365 {
		return Settings{}, fmt.Errorf("会话有效期需在 1-365 天之间")
	}
	if next.MaxLoginAttempts < 1 || next.MaxLoginAttempts > 20 {
		return Settings{}, fmt.Errorf("登录失败次数需在 1-20 之间")
	}
	if next.LockoutMinutes < 1 || next.LockoutMinutes > 1440 {
		return Settings{}, fmt.Errorf("锁定时长需在 1-1440 分钟之间")
	}
	values := map[string]string{
		settingSiteName:          next.SiteName,
		settingAllowRegistration: boolString(next.AllowRegistration),
		settingSessionDays:       strconv.Itoa(next.SessionDays),
		settingRequireEmail:      boolString(next.RequireEmailVerification),
		settingMaxLoginAttempts:  strconv.Itoa(next.MaxLoginAttempts),
		settingLockoutMinutes:    strconv.Itoa(next.LockoutMinutes),
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Settings{}, err
	}
	defer func() { _ = tx.Rollback() }()
	for key, value := range values {
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value,
		); err != nil {
			return Settings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Settings{}, err
	}
	return next, nil
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

// SetupNeeded reports whether the instance has no accounts yet.
func (s *Store) SetupNeeded() (bool, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	return count == 0, nil
}

func (s *Store) CountUsers() (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count)
	return count, err
}

// SetupAdmin creates the first account as admin. It refuses to run once any user exists.
func (s *Store) SetupAdmin(email, password, siteName, userAgent, ip string) (*User, string, error) {
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return nil, "", err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return nil, "", err
	}
	id, err := randomHex(16)
	if err != nil {
		return nil, "", err
	}
	createdAt := nowMillis()

	tx, err := s.db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return nil, "", err
	}
	if count > 0 {
		return nil, "", ErrAlreadyInitialized
	}
	if _, err := tx.Exec(
		`INSERT INTO users (id, email, password_hash, role, disabled, display_name, email_verified, seq, created_at)
		 VALUES (?, ?, ?, ?, 0, ?, 1, 0, ?)`,
		id, email, passwordHash, RoleAdmin, "管理员", createdAt,
	); err != nil {
		return nil, "", err
	}
	if name := strings.TrimSpace(siteName); name != "" {
		if utf8.RuneCountInString(name) > 80 {
			return nil, "", fmt.Errorf("站点名称需为 1-80 个字符")
		}
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			settingSiteName, name,
		); err != nil {
			return nil, "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}

	token, err := s.createSession(id, userAgent, ip)
	if err != nil {
		return nil, "", err
	}
	return &User{
		ID: id, Email: email, Role: RoleAdmin, DisplayName: "管理员",
		EmailVerified: true, CreatedAt: createdAt,
	}, token, nil
}

func (s *Store) UserByID(id string) (*User, error) {
	var (
		user          User
		disabled      int
		emailVerified int
	)
	err := s.db.QueryRow(
		`SELECT id, email, role, display_name, disabled, email_verified, created_at
		 FROM users WHERE id = ?`, id,
	).Scan(&user.ID, &user.Email, &user.Role, &user.DisplayName, &disabled, &emailVerified, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	user.Disabled = disabled != 0
	user.EmailVerified = emailVerified != 0
	return &user, nil
}

// ChangePassword verifies the current password, stores the new one and revokes other sessions.
func (s *Store) ChangePassword(userID, currentPassword, newPassword string) error {
	var hash string
	err := s.db.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(currentPassword)) != nil {
		return ErrInvalidPassword
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(
		`UPDATE users SET password_hash = ?, failed_attempts = 0, locked_until = 0 WHERE id = ?`,
		newHash, userID,
	); err != nil {
		return err
	}
	return nil
}

func (s *Store) sessionsFor(userID string) ([]SessionInfo, error) {
	rows, err := s.db.Query(
		`SELECT token_hash, created_at, last_seen_at, expires_at, user_agent, ip
		 FROM sessions WHERE user_id = ? AND expires_at > ? ORDER BY created_at DESC, token_hash`,
		userID, nowMillis(),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sessions := []SessionInfo{}
	for rows.Next() {
		var session SessionInfo
		if err := rows.Scan(
			&session.ID, &session.CreatedAt, &session.LastSeenAt, &session.ExpiresAt,
			&session.UserAgent, &session.IP,
		); err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}
	return sessions, rows.Err()
}

// ListSessions returns active sessions and marks the caller's own session.
func (s *Store) ListSessions(userID, currentToken string) ([]SessionInfo, error) {
	sessions, err := s.sessionsFor(userID)
	if err != nil {
		return nil, err
	}
	currentHash := hashToken(currentToken)
	for i := range sessions {
		sessions[i].Current = sessions[i].ID == currentHash
	}
	return sessions, nil
}

// RevokeSession removes one session owned by the user.
func (s *Store) RevokeSession(userID, sessionID string) error {
	result, err := s.db.Exec(
		`DELETE FROM sessions WHERE user_id = ? AND token_hash = ?`, userID, sessionID,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeOtherSessions keeps the current session and deletes the rest.
func (s *Store) RevokeOtherSessions(userID, currentToken string) (int64, error) {
	result, err := s.db.Exec(
		`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`,
		userID, hashToken(currentToken),
	)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// CreateResetRequest files a ticket for an administrator. Unknown emails are ignored
// so the endpoint cannot be used to enumerate accounts. A pending ticket is reused
// instead of piling up duplicates for the same account.
func (s *Store) CreateResetRequest(email string) (bool, error) {
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return false, nil
	}
	var userID string
	err := s.db.QueryRow(
		`SELECT id FROM users WHERE email = ? AND disabled = 0`, email,
	).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var pending int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM password_resets WHERE user_id = ? AND status = 'pending'`, userID,
	).Scan(&pending); err != nil {
		return false, err
	}
	if pending > 0 {
		return false, nil
	}
	id, err := randomHex(12)
	if err != nil {
		return false, err
	}
	if _, err := s.db.Exec(
		`INSERT INTO password_resets (id, user_id, email, status, created_at)
		 VALUES (?, ?, ?, 'pending', ?)`,
		id, userID, email, nowMillis(),
	); err != nil {
		return false, err
	}
	return true, nil
}

// ListResetRequests returns reset tickets, newest first.
func (s *Store) ListResetRequests(status string, limit, offset int) ([]ResetRequest, int, error) {
	where := ""
	args := []any{}
	if status != "" && status != "all" {
		where = " WHERE status = ?"
		args = append(args, status)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM password_resets`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := `SELECT id, user_id, email, status, created_at, resolved_at FROM password_resets` +
		where + ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ResetRequest{}
	for rows.Next() {
		var item ResetRequest
		if err := rows.Scan(&item.ID, &item.UserID, &item.Email, &item.Status, &item.CreatedAt, &item.ResolvedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

// ResolveResetRequest sets a temporary password, revokes sessions and closes the ticket.
func (s *Store) ResolveResetRequest(requestID, newPassword, adminID string) (*User, error) {
	var userID, status string
	err := s.db.QueryRow(
		`SELECT user_id, status FROM password_resets WHERE id = ?`, requestID,
	).Scan(&userID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if status != "pending" {
		return nil, fmt.Errorf("该重置申请已处理")
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, newHash, userID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(
		`UPDATE password_resets SET status = 'resolved', resolved_at = ?, resolved_by = ? WHERE id = ?`,
		nowMillis(), adminID, requestID,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.UserByID(userID)
}

// ListUsers returns a page of accounts, optionally filtered by email/display name.
func (s *Store) ListUsers(query string, limit, offset int) ([]User, int, error) {
	query = strings.TrimSpace(query)
	where := ""
	args := []any{}
	if query != "" {
		where = ` WHERE email LIKE ? OR display_name LIKE ?`
		like := "%" + query + "%"
		args = append(args, like, like)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(
		`SELECT id, email, role, display_name, disabled, email_verified, created_at FROM users`+where+
			` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var (
			user          User
			disabled      int
			emailVerified int
		)
		if err := rows.Scan(&user.ID, &user.Email, &user.Role, &user.DisplayName, &disabled, &emailVerified, &user.CreatedAt); err != nil {
			return nil, 0, err
		}
		user.Disabled = disabled != 0
		user.EmailVerified = emailVerified != 0
		out = append(out, user)
	}
	return out, total, rows.Err()
}

// isLastActiveAdminTx reports whether targetID is currently the only enabled admin.
// ErrNotFound means the target row disappeared before the write transaction ran.
func isLastActiveAdminTx(tx *sql.Tx, targetID string) (bool, error) {
	var value int
	err := tx.QueryRow(
		`SELECT CASE WHEN role = 'admin' AND disabled = 0 AND NOT EXISTS (
			SELECT 1 FROM users AS other
			WHERE other.role = 'admin' AND other.disabled = 0 AND other.id <> users.id
		) THEN 1 ELSE 0 END
		FROM users WHERE id = ?`, targetID,
	).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return value == 1, nil
}

// UpdateUser applies admin edits to one account.
//
// 最后管理员保护不使用“先 COUNT、再 UPDATE”：两个管理员并发操作时，都可能在
// COUNT 阶段看到 2，然后先后降级/删除，最终没有启用管理员。这里把“仍有其他
// 启用管理员”作为目标行 UPDATE 的条件，由 SQLite 的写事务串行化并判定影响行数。
func (s *Store) UpdateUser(actor *User, targetID string, disabled *bool, role, displayName *string) (*User, error) {
	target, err := s.UserByID(targetID)
	if err != nil {
		return nil, err
	}
	if actor != nil && target.ID == actor.ID {
		if disabled != nil && *disabled {
			return nil, ErrCannotModifySelf
		}
		if role != nil && *role != RoleAdmin {
			return nil, ErrCannotModifySelf
		}
	}
	if role != nil && *role != RoleAdmin && *role != RoleUser {
		return nil, fmt.Errorf("角色只能是 admin 或 user")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if disabled != nil {
		if *disabled {
			// 只有“当前是启用管理员且准备停用”才需要最后管理员保护。
			// EXISTS 在同一写事务内求值；若另一个事务已降级/停用其他管理员，
			// 本次 UPDATE 影响 0 行，整个事务回滚。
			result, err := tx.Exec(
				`UPDATE users SET disabled = 1
				 WHERE id = ?
				   AND NOT (
				     role = 'admin' AND disabled = 0
				     AND NOT EXISTS (
				       SELECT 1 FROM users AS other
				       WHERE other.role = 'admin' AND other.disabled = 0 AND other.id <> users.id
				     )
				   )`,
				targetID,
			)
			if err != nil {
				return nil, err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return nil, err
			}
			if affected == 0 {
				// 目标本来就不是启用管理员时，重复停用应保持幂等；
				// 只有“它仍是最后一个启用管理员”才是保护冲突。
				last, err := isLastActiveAdminTx(tx, targetID)
				if err != nil {
					return nil, err
				}
				if last {
					return nil, ErrLastAdmin
				}
			}
			if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, targetID); err != nil {
				return nil, err
			}
		} else {
			if _, err := tx.Exec(`UPDATE users SET disabled = 0 WHERE id = ?`, targetID); err != nil {
				return nil, err
			}
		}
	}
	if role != nil {
		if *role == RoleUser {
			result, err := tx.Exec(
				`UPDATE users SET role = 'user'
				 WHERE id = ?
				   AND NOT (
				     role = 'admin' AND disabled = 0
				     AND NOT EXISTS (
				       SELECT 1 FROM users AS other
				       WHERE other.role = 'admin' AND other.disabled = 0 AND other.id <> users.id
				     )
				   )`,
				targetID,
			)
			if err != nil {
				return nil, err
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return nil, err
			}
			if affected == 0 {
				last, err := isLastActiveAdminTx(tx, targetID)
				if err != nil {
					return nil, err
				}
				if last {
					return nil, ErrLastAdmin
				}
			}
		} else if _, err := tx.Exec(`UPDATE users SET role = 'admin' WHERE id = ?`, targetID); err != nil {
			return nil, err
		}
	}
	if displayName != nil {
		name := truncate(*displayName, 60)
		if _, err := tx.Exec(`UPDATE users SET display_name = ? WHERE id = ?`, name, targetID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.UserByID(targetID)
}

// DeleteUser removes an account and every row that belongs to it.
func (s *Store) DeleteUser(actor *User, targetID string) error {
	target, err := s.UserByID(targetID)
	if err != nil {
		return err
	}
	if actor != nil && target.ID == actor.ID {
		return ErrCannotModifySelf
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// 先在同一写事务里删除目标行；若它是最后一个启用管理员，条件不匹配，
	// 整个删除（包括关联数据）随事务回滚。
	result, err := tx.Exec(
		`DELETE FROM users
		 WHERE id = ?
		   AND NOT (
		     role = 'admin' AND disabled = 0
		     AND NOT EXISTS (
		       SELECT 1 FROM users AS other
		       WHERE other.role = 'admin' AND other.disabled = 0 AND other.id <> users.id
		     )
		   )`,
		targetID,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		last, err := isLastActiveAdminTx(tx, targetID)
		if err != nil {
			return err
		}
		if !last {
			return ErrNotFound
		}
		return ErrLastAdmin
	}
	for _, table := range []string{"lists", "tasks", "tombstones", "sync_batches", "sessions", "password_resets", "email_verifications"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE user_id = ?`, targetID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// AdminSetPassword replaces a password and revokes all target sessions.
func (s *Store) AdminSetPassword(targetID, newPassword string) error {
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec(
		`UPDATE users SET password_hash = ?, failed_attempts = 0, locked_until = 0 WHERE id = ?`,
		newHash, targetID,
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, targetID); err != nil {
		return err
	}
	return tx.Commit()
}

// Stats returns counters for the admin dashboard.
func (s *Store) Stats() (map[string]int64, error) {
	out := map[string]int64{}
	queries := map[string]string{
		"users":          `SELECT COUNT(*) FROM users`,
		"disabledUsers":  `SELECT COUNT(*) FROM users WHERE disabled = 1`,
		"admins":         `SELECT COUNT(*) FROM users WHERE role = 'admin'`,
		"activeSessions": `SELECT COUNT(*) FROM sessions WHERE expires_at > ?`,
		"lists":          `SELECT COUNT(*) FROM lists`,
		"tasks":          `SELECT COUNT(*) FROM tasks`,
		"pendingResets":  `SELECT COUNT(*) FROM password_resets WHERE status = 'pending'`,
	}
	for key, query := range queries {
		var value int64
		var err error
		if strings.Contains(query, "?") {
			err = s.db.QueryRow(query, nowMillis()).Scan(&value)
		} else {
			err = s.db.QueryRow(query).Scan(&value)
		}
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

// Audit appends one security event. Failures must not break the main request flow.
func (s *Store) Audit(entry AuditEntry) {
	if entry.CreatedAt == 0 {
		entry.CreatedAt = nowMillis()
	}
	_, _ = s.db.Exec(
		`INSERT INTO audit_logs (actor_id, actor_email, action, target_id, target_email, detail, ip, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ActorID, entry.ActorEmail, entry.Action, entry.TargetID, entry.TargetEmail,
		entry.Detail, entry.IP, entry.CreatedAt,
	)
}

func (s *Store) ListAudit(limit, offset int, action string) ([]AuditEntry, int, error) {
	where := ""
	args := []any{}
	if action != "" {
		where = " WHERE action = ?"
		args = append(args, action)
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM audit_logs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(
		`SELECT id, actor_id, actor_email, action, target_id, target_email, detail, ip, created_at
		 FROM audit_logs`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var entry AuditEntry
		if err := rows.Scan(
			&entry.ID, &entry.ActorID, &entry.ActorEmail, &entry.Action, &entry.TargetID,
			&entry.TargetEmail, &entry.Detail, &entry.IP, &entry.CreatedAt,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, entry)
	}
	return out, total, rows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// CreateEmailVerification issues a single-use token (SHA-256 stored) valid for 24h.
func (s *Store) CreateEmailVerification(userID, email string) (string, error) {
	token, err := randomHex(32)
	if err != nil {
		return "", err
	}
	id, err := randomHex(12)
	if err != nil {
		return "", err
	}
	now := nowMillis()
	// 同一账号只保留最新一条未使用令牌。
	if _, err := s.db.Exec(
		`DELETE FROM email_verifications WHERE user_id = ? AND used_at = 0`, userID,
	); err != nil {
		return "", err
	}
	if _, err := s.db.Exec(
		`INSERT INTO email_verifications (id, user_id, email, token_hash, created_at, expires_at, used_at)
		 VALUES (?, ?, ?, ?, ?, ?, 0)`,
		id, userID, email, hashToken(token), now, now+24*60*60*1000,
	); err != nil {
		return "", err
	}
	return token, nil
}

// VerifyEmail consumes a verification token and marks the account as verified.
func (s *Store) VerifyEmail(token string) (*User, error) {
	if token == "" {
		return nil, ErrNotFound
	}
	var (
		id        string
		userID    string
		expiresAt int64
		usedAt    int64
	)
	err := s.db.QueryRow(
		`SELECT id, user_id, expires_at, used_at FROM email_verifications WHERE token_hash = ?`,
		hashToken(token),
	).Scan(&id, &userID, &expiresAt, &usedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	now := nowMillis()
	if usedAt != 0 || expiresAt <= now {
		return nil, ErrNotFound
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE users SET email_verified = 1 WHERE id = ?`, userID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE email_verifications SET used_at = ? WHERE id = ?`, now, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.UserByID(userID)
}

// EmailVerified reports whether the given account has completed verification.
func (s *Store) EmailVerified(userID string) (bool, error) {
	var verified int
	err := s.db.QueryRow(`SELECT email_verified FROM users WHERE id = ?`, userID).Scan(&verified)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return verified != 0, nil
}

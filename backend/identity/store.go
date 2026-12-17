package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"opsseek/backend/authorization"
)

const bootstrapAdvisoryLockID int64 = 0x4f50534b42535452

type store struct {
	pool *pgxpool.Pool
}

var _ Store = (*store)(nil)
var _ PreferencesStore = (*store)(nil)

func NewStore(pool *pgxpool.Pool) Store {
	return &store{pool: pool}
}

const bootstrapRequiredSQL = `SELECT NOT EXISTS (
	SELECT 1 FROM users u WHERE u.deleted_at IS NULL AND (
		 u.id = 'admin' OR EXISTS (
			SELECT 1 FROM role_bindings b JOIN roles r ON r.id = b.role_id
			WHERE b.subject_type = 'user' AND b.subject_id = u.id
			AND r.name = 'PlatformAdmin' AND r.builtin
		)
	)
)`

func (s *store) BootstrapRequired(ctx context.Context) (bool, error) {
	var required bool
	err := s.pool.QueryRow(ctx, bootstrapRequiredSQL).Scan(&required)
	return required, err
}

func (s *store) BootstrapAdmin(ctx context.Context, id, email, phone, name, passwordHash string) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin bootstrap administrator: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", bootstrapAdvisoryLockID); err != nil {
		return User{}, fmt.Errorf("lock bootstrap administrator: %w", err)
	}
	var required bool
	if err := tx.QueryRow(ctx, bootstrapRequiredSQL).Scan(&required); err != nil {
		return User{}, fmt.Errorf("check bootstrap administrator: %w", err)
	}
	if !required {
		return User{}, ErrBootstrapComplete
	}

	user, err := insertUser(ctx, tx, id, email, phone, name, passwordHash, false)
	if err != nil {
		return User{}, mapBootstrapStoreError(err)
	}
	// Commit the account and its authority together so a failed setup can be retried.
	result, err := tx.Exec(ctx, `
		INSERT INTO role_bindings (subject_type, subject_id, role_id, scope_id)
		SELECT 'user', $1::text, r.id, p.scope_id
		FROM roles r CROSS JOIN platforms p
		WHERE r.name = 'PlatformAdmin' AND r.builtin
		AND p.id = 'default' AND p.deleted_at IS NULL`, user.ID)
	if err != nil {
		return User{}, fmt.Errorf("bind bootstrap administrator: %w", err)
	}
	if result.RowsAffected() != 1 {
		return User{}, errors.New("bootstrap administrator role or platform is missing")
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit bootstrap administrator: %w", err)
	}
	return user, nil
}

func (s *store) FindByIdentifier(ctx context.Context, identifier, phone string) (User, string, error) {
	var user User
	var passwordHash string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, COALESCE(u.email, ''), COALESCE(u.phone, ''), u.name, u.status, u.must_change_password, u.created_at, u.updated_at, u.password_hash
		  FROM users u
		 WHERE u.deleted_at IS NULL AND (lower(u.id) = lower($1) OR lower(u.email) = lower($1) OR ($2 <> '' AND u.phone = $2))
		 ORDER BY CASE WHEN lower(u.id) = lower($1) THEN 0 WHEN lower(u.email) = lower($1) THEN 1 ELSE 2 END
		 LIMIT 1`, identifier, phone).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.MustChangePassword, &user.CreatedAt, &user.UpdatedAt, &passwordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, "", ErrInvalidCredentials
		}
		return User{}, "", fmt.Errorf("find user by identifier: %w", err)
	}
	return user, passwordHash, nil
}

func (s *store) UpdatePasswordHash(ctx context.Context, userID, previousHash, newHash string) error {
	command, err := s.pool.Exec(ctx, `
		UPDATE users
		   SET password_hash = $3, password_changed_at = now(), updated_at = now()
		 WHERE id = $1::text AND password_hash = $2`, userID, previousHash, newHash)
	if err != nil {
		return fmt.Errorf("upgrade password hash: %w", err)
	}
	if command.RowsAffected() != 1 {
		return errors.New("upgrade password hash: credential changed concurrently")
	}
	return nil
}

func (s *store) ChangePassword(ctx context.Context, userID, currentPassword, newHash string) error {
	var currentHash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id = $1::text AND deleted_at IS NULL`, userID).Scan(&currentHash); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCredentials
		}
		return fmt.Errorf("read password hash: %w", err)
	}
	if !verifyPassword(currentHash, currentPassword) {
		return ErrInvalidCredentials
	}
	command, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, password_changed_at = now(), must_change_password = false, updated_at = now() WHERE id = $1::text AND deleted_at IS NULL`, userID, newHash)
	if err != nil {
		return fmt.Errorf("change password: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *store) ChangeOneTimePassword(ctx context.Context, userID, newHash string) error {
	command, err := s.pool.Exec(ctx, `
		UPDATE users
		   SET password_hash = $2, password_changed_at = now(), must_change_password = false, updated_at = now()
		 WHERE id = $1::text AND deleted_at IS NULL AND must_change_password = true`, userID, newHash)
	if err != nil {
		return fmt.Errorf("change one-time password: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrInvalidCredentials
	}
	return nil
}

func (s *store) ResetPassword(ctx context.Context, userID, newHash string) error {
	command, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $2, password_changed_at = now(), must_change_password = true, updated_at = now() WHERE id = $1::text AND deleted_at IS NULL`, userID, newHash)
	if err != nil {
		return fmt.Errorf("reset password: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *store) CreateSession(ctx context.Context, userID string, accessHash, refreshHash []byte, accessExpiresAt, refreshExpiresAt time.Time, metadata SessionMetadata) error {
	command, err := s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at, user_agent, client_ip)
		SELECT $1::text, $2, $3, $4, $5, $6, $7
		 WHERE EXISTS (SELECT 1 FROM users WHERE id = $1::text AND status = 'active' AND deleted_at IS NULL)`,
		userID, accessHash, refreshHash, accessExpiresAt, refreshExpiresAt, metadata.UserAgent, metadata.ClientIP)
	if err != nil {
		return mapStoreError(err)
	}
	if command.RowsAffected() != 1 {
		return ErrUserInactive
	}
	return nil
}

func (s *store) RotateSession(ctx context.Context, oldRefreshHash, accessHash, refreshHash []byte, now, accessExpiresAt, refreshExpiresAt, lastSeenAt time.Time, metadata SessionMetadata) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions AS session
		   SET access_token_hash = $2,
		       refresh_token_hash = $3,
		       access_expires_at = $5,
		       refresh_expires_at = $6,
		       last_seen_at = $7,
		       user_agent = $8,
		       client_ip = $9
		  FROM users AS usr
		 WHERE session.user_id = usr.id
		   AND session.refresh_token_hash = $1
		   AND session.revoked_at IS NULL
		   AND session.refresh_expires_at > $4
		   AND usr.status = 'active'
		   AND usr.deleted_at IS NULL
		RETURNING usr.id::text, COALESCE(usr.email, ''), COALESCE(usr.phone, ''), usr.name, usr.status, usr.must_change_password, usr.created_at, usr.updated_at,COALESCE(usr.created_by,''),COALESCE(usr.updated_by,'')`,
		oldRefreshHash, accessHash, refreshHash, now, accessExpiresAt, refreshExpiresAt, lastSeenAt, metadata.UserAgent, metadata.ClientIP).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.MustChangePassword, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrInvalidSession
		}
		return User{}, fmt.Errorf("rotate session: %w", err)
	}
	return user, nil
}

func (s *store) Authenticate(ctx context.Context, accessHash []byte, now time.Time) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		UPDATE sessions AS session
		   SET last_seen_at = $2
		  FROM users AS usr
		 WHERE session.user_id = usr.id
		   AND session.access_token_hash = $1
		   AND session.revoked_at IS NULL
		   AND session.access_expires_at > $2
		   AND usr.status = 'active'
		   AND usr.deleted_at IS NULL
		RETURNING usr.id::text, COALESCE(usr.email, ''), COALESCE(usr.phone, ''), usr.name, usr.status, usr.must_change_password, usr.created_at, usr.updated_at,COALESCE(usr.created_by,''),COALESCE(usr.updated_by,'')`,
		accessHash, now).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.MustChangePassword, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrInvalidSession
		}
		return User{}, fmt.Errorf("authenticate session: %w", err)
	}
	return user, nil
}

func (s *store) RevokeSession(ctx context.Context, accessHash, refreshHash []byte, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		   SET revoked_at = COALESCE(revoked_at, $3), last_seen_at = $3
		 WHERE revoked_at IS NULL AND (access_token_hash = $1 OR refresh_token_hash = $2)`, accessHash, refreshHash, now)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (s *store) RevokeAllSessions(ctx context.Context, userID string, now time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE sessions
		   SET revoked_at = COALESCE(revoked_at, $2), last_seen_at = $2
		 WHERE user_id = $1::text AND revoked_at IS NULL`, userID, now)
	if err != nil {
		return fmt.Errorf("revoke all sessions: %w", err)
	}
	return nil
}

func (s *store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(email, ''), COALESCE(phone, ''), name, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')
		  FROM users WHERE deleted_at IS NULL ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()
	users := make([]User, 0)
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *store) CreateUser(ctx context.Context, id, email, phone, name, passwordHash string) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin create user: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	user, err := insertUser(ctx, tx, id, email, phone, name, passwordHash, true)
	if err != nil {
		return User{}, mapStoreError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit create user: %w", err)
	}
	return user, nil
}

func (s *store) GetUser(ctx context.Context, userID string) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, COALESCE(email, ''), COALESCE(phone, ''), name, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')
		  FROM users WHERE id = $1::text AND deleted_at IS NULL`, userID).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}

func (s *store) UpdateUser(ctx context.Context, userID string, input UpdateUserInput) (User, error) {
	current, err := s.GetUser(ctx, userID)
	if err != nil {
		return User{}, err
	}
	if input.Name != nil {
		current.Name = *input.Name
	}
	if input.Email != nil {
		current.Email = *input.Email
	}
	if input.Phone != nil {
		current.Phone = *input.Phone
	}
	if input.Status != nil {
		current.Status = *input.Status
	}
	var user User
	err = s.pool.QueryRow(ctx, `
		UPDATE users SET name = $2, email = NULLIF($3, ''), phone = NULLIF($4, ''), status = $5,updated_by=NULLIF($6,'')::text, updated_at = now()
		 WHERE id = $1::text AND deleted_at IS NULL
		RETURNING id::text, COALESCE(email, ''), COALESCE(phone, ''), name, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')`,
		userID, current.Name, current.Email, current.Phone, current.Status, authorization.ActorID(ctx)).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy)
	if err != nil {
		return User{}, mapStoreError(err)
	}
	return user, nil
}

func (s *store) GetPreferences(ctx context.Context, userID string) (Preferences, error) {
	preferences := Preferences{Theme: "auto", SidebarMode: "fixed", PageSize: 20}
	err := s.pool.QueryRow(ctx, `
		SELECT theme, sidebar_mode, sidebar_collapsed, page_size, auto_load_more, avatar_updated_at
		  FROM users
		 WHERE id = $1::text AND deleted_at IS NULL`, userID).
		Scan(&preferences.Theme, &preferences.SidebarMode, &preferences.SidebarCollapsed, &preferences.PageSize, &preferences.AutoLoadMore, &preferences.AvatarUpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preferences{}, ErrNotFound
	}
	if err != nil {
		return Preferences{}, fmt.Errorf("get user preferences: %w", err)
	}
	return preferences, nil
}

func (s *store) UpdatePreferences(ctx context.Context, userID string, input UpdatePreferencesInput) (Preferences, error) {
	preferences := Preferences{}
	err := s.pool.QueryRow(ctx, `
		UPDATE users
		   SET theme = $2,
		       sidebar_mode = $3,
		       sidebar_collapsed = $4,
		       page_size = $5,
		       auto_load_more = $6,
		       updated_at = now()
		 WHERE id = $1::text AND deleted_at IS NULL
		RETURNING theme, sidebar_mode, sidebar_collapsed, page_size, auto_load_more, avatar_updated_at`,
		userID, input.Theme, input.SidebarMode, input.SidebarCollapsed, input.PageSize, input.AutoLoadMore).
		Scan(&preferences.Theme, &preferences.SidebarMode, &preferences.SidebarCollapsed, &preferences.PageSize, &preferences.AutoLoadMore, &preferences.AvatarUpdatedAt)
	if err != nil {
		return Preferences{}, fmt.Errorf("update user preferences: %w", err)
	}
	return preferences, nil
}

func (s *store) UpdateAvatar(ctx context.Context, userID, contentType string, content []byte) (Preferences, error) {
	preferences := Preferences{}
	err := s.pool.QueryRow(ctx, `
		UPDATE users
		   SET avatar_content_type = $2,
		       avatar_data = $3,
		       avatar_updated_at = now(),
		       updated_at = now()
		 WHERE id = $1::text AND deleted_at IS NULL
		RETURNING theme, sidebar_mode, sidebar_collapsed, page_size, auto_load_more, avatar_updated_at`,
		userID, contentType, content).
		Scan(&preferences.Theme, &preferences.SidebarMode, &preferences.SidebarCollapsed, &preferences.PageSize, &preferences.AutoLoadMore, &preferences.AvatarUpdatedAt)
	if err != nil {
		return Preferences{}, fmt.Errorf("update user avatar: %w", err)
	}
	return preferences, nil
}

func (s *store) GetAvatar(ctx context.Context, userID string) ([]byte, string, time.Time, error) {
	var content []byte
	var contentType string
	var updatedAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT avatar_data, avatar_content_type, avatar_updated_at
		  FROM users
		 WHERE id = $1::text AND deleted_at IS NULL AND avatar_data IS NOT NULL`, userID).
		Scan(&content, &contentType, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", time.Time{}, ErrNotFound
	}
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("get user avatar: %w", err)
	}
	return content, contentType, updatedAt, nil
}

type queryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func insertUser(ctx context.Context, query queryer, id, email, phone, name, passwordHash string, mustChangePassword bool) (User, error) {
	var user User
	err := query.QueryRow(ctx, `
		INSERT INTO users (id, email, phone, name, password_hash, must_change_password,created_by,updated_by)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6,NULLIF($7,'')::text,NULLIF($7,'')::text)
		RETURNING id::text, COALESCE(email, ''), COALESCE(phone, ''), name, status, created_at, updated_at,COALESCE(created_by,''),COALESCE(updated_by,'')`, id, email, phone, name, passwordHash, mustChangePassword, authorization.ActorID(ctx)).
		Scan(&user.ID, &user.Email, &user.Phone, &user.Name, &user.Status, &user.CreatedAt, &user.UpdatedAt, &user.CreatedBy, &user.UpdatedBy)
	return user, err
}

func mapStoreError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

func mapBootstrapStoreError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrBootstrapComplete
	}
	return err
}

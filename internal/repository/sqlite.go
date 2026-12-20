package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
	"github.com/OleksiiShtohrin/test-project-tracker/migrations"
)

// Compile-time check: ensures SQLiteUserRepository implements domain.UserRepository.
var _ domain.UserRepository = (*SQLiteUserRepository)(nil)

type SQLiteUserRepository struct {
	db *sql.DB
}

// NewSQLiteUserRepository opens the SQLite database, configures WAL mode, and runs migrations.
func NewSQLiteUserRepository(ctx context.Context, dbURL string) (*SQLiteUserRepository, error) {
	if dbURL != ":memory:" && !strings.HasPrefix(dbURL, "file:") {
		dir := filepath.Dir(dbURL)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbURL)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite allows a single writer at a time; keeping 1 open connection ensures
	// per-connection PRAGMAs apply consistently and avoids SQLITE_BUSY errors.
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable WAL mode: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}

	if _, err := db.ExecContext(ctx, migrations.InitialSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return &SQLiteUserRepository{db: db}, nil
}

// Close closes the underlying database connection pool.
func (r *SQLiteUserRepository) Close() error {
	return r.db.Close()
}

// Ping verifies that the database connection is alive and able to execute queries.
func (r *SQLiteUserRepository) Ping(ctx context.Context) error {
	var one int
	if err := r.db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return translateError(err)
	}
	return nil
}

// Create inserts a new user atomically inside a transaction.
func (r *SQLiteUserRepository) Create(ctx context.Context, user domain.User) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return translateError(err)
	}
	defer tx.Rollback()

	const query = `
		INSERT INTO users (id, username, email, display_name, registered_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`
	_, err = tx.ExecContext(
		ctx,
		query,
		user.ID,
		user.Username,
		user.Email,
		user.DisplayName,
		user.RegisteredAt.UTC(),
		user.UpdatedAt.UTC(),
	)
	if err != nil {
		return translateError(err)
	}

	if err := tx.Commit(); err != nil {
		return translateError(err)
	}
	return nil
}

// FindByID fetches a single user by primary key.
func (r *SQLiteUserRepository) FindByID(ctx context.Context, id string) (domain.User, error) {
	const query = `
		SELECT id, username, email, display_name, registered_at, updated_at
		FROM users
		WHERE id = ?
	`
	var u domain.User
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&u.ID,
		&u.Username,
		&u.Email,
		&u.DisplayName,
		&u.RegisteredAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, translateError(err)
	}
	u.RegisteredAt = u.RegisteredAt.UTC()
	u.UpdatedAt = u.UpdatedAt.UTC()
	return u, nil
}

// Count returns the total number of registered users (used by HEAD /users).
func (r *SQLiteUserRepository) Count(ctx context.Context) (int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&total); err != nil {
		return 0, translateError(err)
	}
	return total, nil
}

// List returns a paginated slice of users and the total count atomically.
func (r *SQLiteUserRepository) List(ctx context.Context, filter domain.UserFilter) ([]domain.User, int, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, translateError(err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&total); err != nil {
		return nil, 0, translateError(err)
	}

	const query = `
		SELECT id, username, email, display_name, registered_at, updated_at
		FROM users
		ORDER BY registered_at ASC, id ASC
		LIMIT ? OFFSET ?
	`
	rows, err := tx.QueryContext(ctx, query, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, translateError(err)
	}
	defer rows.Close()

	// Always initialize non-nil slice so JSON encodes empty list as [] instead of null.
	users := make([]domain.User, 0)
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(
			&u.ID,
			&u.Username,
			&u.Email,
			&u.DisplayName,
			&u.RegisteredAt,
			&u.UpdatedAt,
		); err != nil {
			return nil, 0, translateError(err)
		}
		u.RegisteredAt = u.RegisteredAt.UTC()
		u.UpdatedAt = u.UpdatedAt.UTC()
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, translateError(err)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, translateError(err)
	}
	return users, total, nil
}

// Replace overwrites all mutable fields of an existing user atomically.
func (r *SQLiteUserRepository) Replace(ctx context.Context, user domain.User) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return translateError(err)
	}
	defer tx.Rollback()

	const query = `
		UPDATE users
		SET username = ?, email = ?, display_name = ?, updated_at = ?
		WHERE id = ?
	`
	res, err := tx.ExecContext(
		ctx,
		query,
		user.Username,
		user.Email,
		user.DisplayName,
		user.UpdatedAt.UTC(),
		user.ID,
	)
	if err != nil {
		return translateError(err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return translateError(err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return translateError(err)
	}
	return nil
}

// Patch reads, applies partial updates, and saves the user inside a single atomic transaction.
func (r *SQLiteUserRepository) Patch(ctx context.Context, id string, patch domain.UserPatch) (domain.User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, translateError(err)
	}
	defer tx.Rollback()

	const selectQuery = `
		SELECT id, username, email, display_name, registered_at, updated_at
		FROM users
		WHERE id = ?
	`
	var u domain.User
	err = tx.QueryRowContext(ctx, selectQuery, id).Scan(
		&u.ID,
		&u.Username,
		&u.Email,
		&u.DisplayName,
		&u.RegisteredAt,
		&u.UpdatedAt,
	)
	if err != nil {
		return domain.User{}, translateError(err)
	}

	if patch.Username != nil {
		u.Username = *patch.Username
	}
	if patch.Email != nil {
		u.Email = *patch.Email
	}
	if patch.DisplayName != nil {
		u.DisplayName = *patch.DisplayName
	}
	if patch.UpdatedAt.IsZero() {
		u.UpdatedAt = time.Now().UTC()
	} else {
		u.UpdatedAt = patch.UpdatedAt.UTC()
	}

	const updateQuery = `
		UPDATE users
		SET username = ?, email = ?, display_name = ?, updated_at = ?
		WHERE id = ?
	`
	if _, err := tx.ExecContext(
		ctx,
		updateQuery,
		u.Username,
		u.Email,
		u.DisplayName,
		u.UpdatedAt,
		u.ID,
	); err != nil {
		return domain.User{}, translateError(err)
	}

	if err := tx.Commit(); err != nil {
		return domain.User{}, translateError(err)
	}

	u.RegisteredAt = u.RegisteredAt.UTC()
	return u, nil
}

// Delete removes a user atomically by ID.
func (r *SQLiteUserRepository) Delete(ctx context.Context, id string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return translateError(err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = ?", id)
	if err != nil {
		return translateError(err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return translateError(err)
	}
	if affected == 0 {
		return domain.ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return translateError(err)
	}
	return nil
}

const (
	sqliteConstraintPrimaryKey = 1555
	sqliteConstraintUnique     = 2067
)

func translateError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return err
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		if sqliteErr.Code() == sqliteConstraintUnique || sqliteErr.Code() == sqliteConstraintPrimaryKey {
			return fmt.Errorf("%w", domain.ErrConflict)
		}
	}
	return fmt.Errorf("%w: %v", domain.ErrUnavailable, err)
}

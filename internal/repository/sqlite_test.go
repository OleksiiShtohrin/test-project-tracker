package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
)

func newTestRepo(t *testing.T) *SQLiteUserRepository {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	repo, err := NewSQLiteUserRepository(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteUserRepository() error: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	return repo
}

func TestCreateFindAndUniqueness(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	user := domain.User{
		ID:           "11111111-1111-1111-1111-111111111111",
		Username:     "ana.garcia",
		Email:        "ana@example.com",
		DisplayName:  "Ana García",
		RegisteredAt: now,
		UpdatedAt:    now,
	}

	if err := repo.Create(ctx, user); err != nil {
		t.Fatalf("Create() unexpected error: %v", err)
	}

	got, err := repo.FindByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("FindByID() unexpected error: %v", err)
	}
	if got.Username != user.Username || got.Email != user.Email || got.DisplayName != user.DisplayName {
		t.Errorf("FindByID() = %+v, want %+v", got, user)
	}

	// Duplicate username must fail with domain.ErrConflict.
	dupUsername := user
	dupUsername.ID = "22222222-2222-2222-2222-222222222222"
	dupUsername.Email = "other@example.com"
	if err := repo.Create(ctx, dupUsername); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate username error = %v, want ErrConflict", err)
	}

	// Duplicate email must fail with domain.ErrConflict.
	dupEmail := user
	dupEmail.ID = "33333333-3333-3333-3333-333333333333"
	dupEmail.Username = "other.user"
	if err := repo.Create(ctx, dupEmail); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("duplicate email error = %v, want ErrConflict", err)
	}
}

func TestListPaginationAndCount(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)

	for i, name := range []string{"u1", "u2", "u3"} {
		err := repo.Create(ctx, domain.User{
			ID:           "00000000-0000-0000-0000-00000000000" + string(rune('1'+i)),
			Username:     name,
			Email:        name + "@example.com",
			DisplayName:  name,
			RegisteredAt: base.Add(time.Duration(i) * time.Second),
			UpdatedAt:    base.Add(time.Duration(i) * time.Second),
		})
		if err != nil {
			t.Fatalf("Create(%s) error: %v", name, err)
		}
	}

	count, err := repo.Count(ctx)
	if err != nil || count != 3 {
		t.Fatalf("Count() = (%d, %v), want (3, nil)", count, err)
	}

	items, total, err := repo.List(ctx, domain.UserFilter{Limit: 2, Offset: 1})
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if total != 3 || len(items) != 2 || items[0].Username != "u2" || items[1].Username != "u3" {
		t.Errorf("List() = (len=%d, total=%d, items=%+v), want u2 & u3 with total 3", len(items), total, items)
	}
}

func TestReplacePatchDeleteAndUnavailable(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	user := domain.User{
		ID:           "44444444-4444-4444-4444-444444444444",
		Username:     "alex",
		Email:        "alex@example.com",
		DisplayName:  "Alex",
		RegisteredAt: now,
		UpdatedAt:    now,
	}
	other := domain.User{
		ID:           "66666666-6666-6666-6666-666666666666",
		Username:     "maria",
		Email:        "maria@example.com",
		DisplayName:  "Maria",
		RegisteredAt: now,
		UpdatedAt:    now,
	}
	if err := repo.Create(ctx, user); err != nil {
		t.Fatalf("Create(user) error: %v", err)
	}
	if err := repo.Create(ctx, other); err != nil {
		t.Fatalf("Create(other) error: %v", err)
	}

	// Replace updates all mutable fields and preserves RegisteredAt.
	replaced := user
	replaced.Username = "alex.replaced"
	replaced.Email = "alex.replaced@example.com"
	replaced.DisplayName = "Alex Replaced"
	replaced.UpdatedAt = now.Add(30 * time.Second)
	if err := repo.Replace(ctx, replaced); err != nil {
		t.Fatalf("Replace() error: %v", err)
	}
	gotReplaced, err := repo.FindByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("FindByID() after Replace error: %v", err)
	}
	if gotReplaced.Username != "alex.replaced" || gotReplaced.Email != "alex.replaced@example.com" || gotReplaced.DisplayName != "Alex Replaced" {
		t.Errorf("Replace() stored %+v", gotReplaced)
	}

	// Replace conflict on another user's email must return ErrConflict.
	conflictReplace := replaced
	conflictReplace.Email = other.Email
	if err := repo.Replace(ctx, conflictReplace); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Replace() conflict error = %v, want ErrConflict", err)
	}

	// Patch conflict on another user's username must return ErrConflict.
	dupName := other.Username
	if _, err := repo.Patch(ctx, user.ID, domain.UserPatch{Username: &dupName, UpdatedAt: now.Add(time.Minute)}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("Patch() conflict error = %v, want ErrConflict", err)
	}

	// Patch only DisplayName; Username and Email must remain untouched.
	newDisplay := "Oleksii"
	patched, err := repo.Patch(ctx, user.ID, domain.UserPatch{
		DisplayName: &newDisplay,
		UpdatedAt:   now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("Patch() error: %v", err)
	}
	if patched.DisplayName != "Oleksii" || patched.Username != "alex.replaced" || patched.Email != "alex.replaced@example.com" {
		t.Errorf("Patch() got %+v", patched)
	}

	// Delete user, then deleting again must return ErrNotFound.
	if err := repo.Delete(ctx, user.ID); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if err := repo.Delete(ctx, user.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete() error = %v, want ErrNotFound", err)
	}

	// Simulate DB failure -> ErrUnavailable (maps to HTTP 503).
	if err := repo.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
	if err := repo.Ping(ctx); !errors.Is(err, domain.ErrUnavailable) {
		t.Errorf("Ping() after Close = %v, want ErrUnavailable", err)
	}
}

func TestPersistenceAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	now := time.Now().UTC().Truncate(time.Second)

	repo, err := NewSQLiteUserRepository(ctx, dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteUserRepository() error: %v", err)
	}
	defer func() { _ = repo.Close() }()

	user := domain.User{
		ID:           "55555555-5555-5555-5555-555555555555",
		Username:     "persistent",
		Email:        "persistent@example.com",
		DisplayName:  "Persistent User",
		RegisteredAt: now,
		UpdatedAt:    now,
	}
	if err := repo.Create(ctx, user); err != nil {
		t.Fatalf("Create() error: %v", err)
	}

	if err := repo.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}

	repo2, err := NewSQLiteUserRepository(ctx, dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteUserRepository() after restart error: %v", err)
	}
	defer func() { _ = repo2.Close() }()

	got, err := repo2.FindByID(ctx, user.ID)
	if err != nil {
		t.Fatalf("FindByID() after restart error: %v", err)
	}
	if got.Username != user.Username || got.Email != user.Email || got.DisplayName != user.DisplayName {
		t.Errorf("FindByID() after restart = %+v, want %+v", got, user)
	}
}

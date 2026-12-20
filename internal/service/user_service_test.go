package service

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
)

type mockRepo struct {
	users map[string]domain.User
	err   error
}

func newMockRepo() *mockRepo {
	return &mockRepo{users: make(map[string]domain.User)}
}

func (m *mockRepo) Create(_ context.Context, user domain.User) error {
	if m.err != nil {
		return m.err
	}
	for _, existing := range m.users {
		if existing.Username == user.Username || existing.Email == user.Email {
			return domain.ErrConflict
		}
	}
	m.users[user.ID] = user
	return nil
}

func (m *mockRepo) FindByID(_ context.Context, id string) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	u, ok := m.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *mockRepo) List(_ context.Context, _ domain.UserFilter) ([]domain.User, int, error) {
	if m.err != nil {
		return nil, 0, m.err
	}
	res := make([]domain.User, 0, len(m.users))
	for _, u := range m.users {
		res = append(res, u)
	}
	return res, len(res), nil
}

func (m *mockRepo) Count(_ context.Context) (int, error) {
	if m.err != nil {
		return 0, m.err
	}
	return len(m.users), nil
}

func (m *mockRepo) Replace(_ context.Context, user domain.User) error {
	if m.err != nil {
		return m.err
	}
	if _, ok := m.users[user.ID]; !ok {
		return domain.ErrNotFound
	}
	m.users[user.ID] = user
	return nil
}

func (m *mockRepo) Patch(_ context.Context, id string, patch domain.UserPatch) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	u, ok := m.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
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
	u.UpdatedAt = patch.UpdatedAt
	m.users[id] = u
	return u, nil
}

func (m *mockRepo) Delete(_ context.Context, id string) error {
	if m.err != nil {
		return m.err
	}
	if _, ok := m.users[id]; !ok {
		return domain.ErrNotFound
	}
	delete(m.users, id)
	return nil
}

func (m *mockRepo) Ping(_ context.Context) error {
	return m.err
}

func TestRegisterValidAndValidationErrors(t *testing.T) {
	svc := NewUserService(newMockRepo())
	ctx := context.Background()

	user, err := svc.Register(ctx, RegisterInput{
		Username:    "ana.garcia",
		Email:       "ana.garcia@example.com",
		DisplayName: "Ana García",
	})
	if err != nil {
		t.Fatalf("Register() unexpected error: %v", err)
	}
	if _, err := uuid.Parse(user.ID); err != nil {
		t.Errorf("generated ID %q is not a valid UUID: %v", user.ID, err)
	}

	// Invalid username & email must return domain.ErrValidation.
	_, err = svc.Register(ctx, RegisterInput{
		Username:    "ab",
		Email:       "not-an-email",
		DisplayName: "",
	})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid Register() error = %v, want ErrValidation", err)
	}
	var valErr *domain.ValidationError
	if !errors.As(err, &valErr) || len(valErr.Fields) != 3 {
		t.Errorf("expected 3 field errors, got %+v", valErr)
	}
}

func TestPatchRejectsEmptyAndValidatesOnlyProvidedFields(t *testing.T) {
	svc := NewUserService(newMockRepo())
	ctx := context.Background()

	created, err := svc.Register(ctx, RegisterInput{
		Username:    "oleksii",
		Email:       "oleksii@example.com",
		DisplayName: "Oleksii",
	})
	if err != nil {
		t.Fatalf("Register() error: %v", err)
	}

	// Empty patch must fail (minProperties: 1).
	if _, err := svc.Patch(ctx, created.ID, domain.UserPatch{}); !errors.Is(err, domain.ErrValidation) {
		t.Errorf("empty Patch() error = %v, want ErrValidation", err)
	}

	// Valid partial patch updates only DisplayName.
	newName := "Oleksii S."
	updated, err := svc.Patch(ctx, created.ID, domain.UserPatch{DisplayName: &newName})
	if err != nil {
		t.Fatalf("Patch() unexpected error: %v", err)
	}
	if updated.DisplayName != "Oleksii S." || updated.Username != "oleksii" {
		t.Errorf("Patch() = %+v, want DisplayName updated and Username intact", updated)
	}
}

func TestRegisterValidationTable(t *testing.T) {
	tests := []struct {
		name    string
		input   RegisterInput
		wantErr bool
	}{
		{name: "valid user", input: RegisterInput{"ana.garcia_1-2", "ana@example.com", "Ana García"}, wantErr: false},
		{name: "username too short", input: RegisterInput{"ab", "ana@example.com", "Ana"}, wantErr: true},
		{name: "username invalid chars", input: RegisterInput{"ana garcia!", "ana@example.com", "Ana"}, wantErr: true},
		{name: "email missing tld", input: RegisterInput{"ana.garcia", "ana@localhost", "Ana"}, wantErr: true},
		{name: "email with display name wrapper", input: RegisterInput{"ana.garcia", "Ana <ana@example.com>", "Ana"}, wantErr: true},
		{name: "displayName only spaces", input: RegisterInput{"ana.garcia", "ana@example.com", "   "}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewUserService(newMockRepo())
			_, err := svc.Register(context.Background(), tc.input)
			if tc.wantErr && !errors.Is(err, domain.ErrValidation) {
				t.Errorf("Register() err = %v, want ErrValidation", err)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("Register() unexpected err = %v", err)
			}
		})
	}
}

func TestServiceReplaceDeleteListCountHealth(t *testing.T) {
	repo := newMockRepo()
	svc := NewUserService(repo)
	ctx := context.Background()

	u, err := svc.Register(ctx, RegisterInput{"user1", "u1@example.com", "User One"})
	if err != nil {
		t.Fatalf("Register() error: %v", err)
	}

	replaced, err := svc.Replace(ctx, u.ID, RegisterInput{"user1.new", "u1.new@example.com", "User One New"})
	if err != nil {
		t.Fatalf("Replace() error: %v", err)
	}
	if !replaced.RegisteredAt.Equal(u.RegisteredAt) || replaced.Username != "user1.new" {
		t.Errorf("Replace() did not preserve RegisteredAt or update Username: %+v", replaced)
	}

	items, total, err := svc.List(ctx, domain.UserFilter{Limit: 0, Offset: -1})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("List() = (%d, %d, %v), want (1, 1, nil)", len(items), total, err)
	}

	count, err := svc.Count(ctx)
	if err != nil || count != 1 {
		t.Fatalf("Count() = (%d, %v), want (1, nil)", count, err)
	}

	if err := svc.Health(ctx); err != nil {
		t.Fatalf("Health() unexpected error: %v", err)
	}

	if err := svc.Delete(ctx, u.ID); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if err := svc.Delete(ctx, u.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("second Delete() error = %v, want ErrNotFound", err)
	}
}

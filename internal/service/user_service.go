package service

import (
	"context"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/OleksiiShtohrin/test-project-tracker/internal/domain"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// RegisterInput represents fields required to register or replace a user.
type RegisterInput struct {
	Username    string
	Email       string
	DisplayName string
}

// UserService implements the core business rules for user presence management.
type UserService struct {
	repo domain.UserRepository
}

// NewUserService constructs a UserService backed by the given UserRepository.
func NewUserService(repo domain.UserRepository) *UserService {
	return &UserService{repo: repo}
}

// Register validates input, generates a UUID, and persists a new user.
func (s *UserService) Register(ctx context.Context, input RegisterInput) (domain.User, error) {
	if err := validateFullUser(input); err != nil {
		return domain.User{}, err
	}

	now := time.Now().UTC()
	user := domain.User{
		ID:           uuid.NewString(),
		Username:     input.Username,
		Email:        input.Email,
		DisplayName:  input.DisplayName,
		RegisteredAt: now,
		UpdatedAt:    now,
	}

	if err := s.repo.Create(ctx, user); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

// GetByID retrieves a registered user by ID.
func (s *UserService) GetByID(ctx context.Context, id string) (domain.User, error) {
	return s.repo.FindByID(ctx, id)
}

// List returns paginated registered users and the total count.
func (s *UserService) List(ctx context.Context, filter domain.UserFilter) ([]domain.User, int, error) {
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	if filter.Limit > 100 {
		filter.Limit = 100
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	return s.repo.List(ctx, filter)
}

// Count returns the total number of registered users.
func (s *UserService) Count(ctx context.Context) (int, error) {
	return s.repo.Count(ctx)
}

// Replace validates all fields and overwrites an existing user while preserving registeredAt.
func (s *UserService) Replace(ctx context.Context, id string, input RegisterInput) (domain.User, error) {
	if err := validateFullUser(input); err != nil {
		return domain.User{}, err
	}

	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return domain.User{}, err
	}

	updated := domain.User{
		ID:           existing.ID,
		Username:     input.Username,
		Email:        input.Email,
		DisplayName:  input.DisplayName,
		RegisteredAt: existing.RegisteredAt,
		UpdatedAt:    time.Now().UTC(),
	}

	if err := s.repo.Replace(ctx, updated); err != nil {
		return domain.User{}, err
	}
	return updated, nil
}

// Patch validates only the provided fields and partially updates an existing user.
func (s *UserService) Patch(ctx context.Context, id string, patch domain.UserPatch) (domain.User, error) {
	if patch.Username == nil && patch.Email == nil && patch.DisplayName == nil {
		return domain.User{}, &domain.ValidationError{
			Fields: []domain.FieldError{
				{Field: "body", Message: "at least one field must be provided"},
			},
		}
	}

	var fieldErrs []domain.FieldError
	if patch.Username != nil {
		if msg := checkUsername(*patch.Username); msg != "" {
			fieldErrs = append(fieldErrs, domain.FieldError{Field: "username", Message: msg})
		}
	}
	if patch.Email != nil {
		if msg := checkEmail(*patch.Email); msg != "" {
			fieldErrs = append(fieldErrs, domain.FieldError{Field: "email", Message: msg})
		}
	}
	if patch.DisplayName != nil {
		if msg := checkDisplayName(*patch.DisplayName); msg != "" {
			fieldErrs = append(fieldErrs, domain.FieldError{Field: "displayName", Message: msg})
		}
	}
	if len(fieldErrs) > 0 {
		return domain.User{}, &domain.ValidationError{Fields: fieldErrs}
	}

	patch.UpdatedAt = time.Now().UTC()
	return s.repo.Patch(ctx, id, patch)
}

// Delete unregisters a user persistently.
func (s *UserService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// Health verifies persistence connectivity.
func (s *UserService) Health(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func validateFullUser(input RegisterInput) error {
	var fieldErrs []domain.FieldError
	if msg := checkUsername(input.Username); msg != "" {
		fieldErrs = append(fieldErrs, domain.FieldError{Field: "username", Message: msg})
	}
	if msg := checkEmail(input.Email); msg != "" {
		fieldErrs = append(fieldErrs, domain.FieldError{Field: "email", Message: msg})
	}
	if msg := checkDisplayName(input.DisplayName); msg != "" {
		fieldErrs = append(fieldErrs, domain.FieldError{Field: "displayName", Message: msg})
	}
	if len(fieldErrs) > 0 {
		return &domain.ValidationError{Fields: fieldErrs}
	}
	return nil
}

func checkUsername(v string) string {
	n := utf8.RuneCountInString(v)
	if n < 3 || n > 50 {
		return "must be between 3 and 50 characters"
	}
	if !usernamePattern.MatchString(v) {
		return "must match ^[a-zA-Z0-9._-]+$"
	}
	return ""
}

func checkEmail(v string) string {
	if v == "" || len(v) > 254 {
		return "must be a valid email up to 254 characters"
	}
	addr, err := mail.ParseAddress(v)
	if err != nil || addr.Address != v {
		return "must be a valid email address"
	}
	_, domainPart, ok := strings.Cut(v, "@")
	if !ok || !strings.Contains(domainPart, ".") || strings.HasPrefix(domainPart, ".") || strings.HasSuffix(domainPart, ".") {
		return "must be a valid email address"
	}
	return ""
}

func checkDisplayName(v string) string {
	if strings.TrimSpace(v) == "" {
		return "must not be empty"
	}
	if utf8.RuneCountInString(v) > 100 {
		return "must be at most 100 characters"
	}
	return ""
}

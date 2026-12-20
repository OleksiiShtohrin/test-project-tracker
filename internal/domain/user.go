package domain

import (
	"context"
	"time"
)

// User represents a registered worker currently present in the office.
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"displayName"`
	RegisteredAt time.Time `json:"registeredAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// UserFilter defines pagination parameters for listing users.
type UserFilter struct {
	Limit  int
	Offset int
}

// UserPatch holds optional fields for a partial user update (PATCH).
// A nil pointer means the field was not provided and must remain unchanged.
type UserPatch struct {
	Username    *string
	Email       *string
	DisplayName *string
	UpdatedAt   time.Time
}

// UserRepository defines persistence operations required by the user service.
type UserRepository interface {
	Create(ctx context.Context, user User) error
	FindByID(ctx context.Context, id string) (User, error)
	List(ctx context.Context, filter UserFilter) ([]User, int, error)
	Count(ctx context.Context) (int, error)
	Replace(ctx context.Context, user User) error
	Patch(ctx context.Context, id string, patch UserPatch) (User, error)
	Delete(ctx context.Context, id string) error
	Ping(ctx context.Context) error
}

package domain

import "errors"

var (
	ErrNotFound     = errors.New("user not found")
	ErrConflict     = errors.New("username or email already exists")
	ErrForbidden    = errors.New("forbidden")
	ErrUnauthorized = errors.New("unauthorized")
	ErrUnavailable  = errors.New("persistence unavailable")
	ErrValidation   = errors.New("validation failed")
)

// FieldError describes a single invalid field for the OpenAPI Error.details array.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError carries field-level validation failures while matching ErrValidation via errors.Is.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return ErrValidation.Error()
}

// Unwrap allows errors.Is(err, domain.ErrValidation) to return true.
func (e *ValidationError) Unwrap() error {
	return ErrValidation
}
package domain

import "errors"

var (
	ErrNotFound              = errors.New("not found")
	ErrEmailTaken            = errors.New("email already registered")
	ErrInvalidCredentials    = errors.New("invalid credentials")
	ErrInvalidAmount         = errors.New("amount must be positive")
	ErrSameAccount           = errors.New("cannot transfer to the same account")
	ErrInsufficientBalance   = errors.New("insufficient balance")
	ErrIdempotencyConflict   = errors.New("idempotency key reused with different parameters")
	ErrInvalidCursor         = errors.New("invalid pagination cursor")
	ErrMissingIdempotencyKey = errors.New("idempotency key is required")
	ErrInvalidEmail          = errors.New("invalid email address")
	ErrWeakPassword          = errors.New("password must be at least 8 characters")
)

package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

//go:generate go run github.com/matryer/moq@v0.5.3 -out ../service/mocks_test.go -pkg service . UserRepo AccountRepo LedgerRepo

type UserRepo interface {
	// CreateUserWithAccount atomically creates the user and their wallet.
	// Duplicate email returns ErrEmailTaken.
	CreateUserWithAccount(ctx context.Context, email, passwordHash string) (User, Account, error)
	// GetUserByEmail returns ErrNotFound on miss.
	GetUserByEmail(ctx context.Context, email string) (User, error)
}

type AccountRepo interface {
	// Both return ErrNotFound on miss.
	GetByUserID(ctx context.Context, userID uuid.UUID) (Account, error)
	GetByID(ctx context.Context, id uuid.UUID) (Account, error)
}

type LedgerRepo interface {
	// Execute runs one atomic double-entry movement. Idempotent: replay
	// with identical params returns the original Transaction; same key
	// with different params returns ErrIdempotencyConflict. Insufficient
	// funds (non-system From) returns ErrInsufficientBalance. Either
	// account not existing returns ErrNotFound (wrapped).
	Execute(ctx context.Context, p TransferParams) (Transaction, error)
	// GetByIdempotencyKey returns ErrNotFound on miss.
	GetByIdempotencyKey(ctx context.Context, key string) (Transaction, error)
	// ListByAccount pages transactions touching accountID, newest first.
	// Zero `before` means first page. Cursor = (before, beforeID) of the
	// last item already seen.
	ListByAccount(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]Transaction, error)
}

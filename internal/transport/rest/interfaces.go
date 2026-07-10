// Package rest is the HTTP edge: routing, middleware, JSON codecs, and
// RFC 7807 error mapping. It depends on service behavior through its own
// interfaces (consumer-defined), never on concrete service types.
package rest

import (
	"context"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

//go:generate go run github.com/matryer/moq@v0.5.3 -out mocks_test.go -pkg rest . AuthService WalletService

type AuthService interface {
	Register(ctx context.Context, email, password string) (domain.User, error)
	Login(ctx context.Context, email, password string) (string, error)
	VerifyToken(token string) (uuid.UUID, error)
}

type WalletService interface {
	GetAccount(ctx context.Context, userID uuid.UUID) (domain.Account, error)
	Deposit(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	Withdraw(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	Transfer(ctx context.Context, userID, toAccountID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	ListTransactions(ctx context.Context, userID uuid.UUID, cursor string, limit int) ([]domain.Transaction, string, error)
}

// Limiter gates requests per key (user ID or client IP).
type Limiter interface {
	Allow(ctx context.Context, key string) (bool, error)
}

type CachedResponse struct {
	Status int
	Body   []byte
}

// ResponseCache stores successful money-op responses per idempotency key
// for fast replay. The DB unique constraint is the durable safety net.
type ResponseCache interface {
	Get(ctx context.Context, key string) (CachedResponse, bool, error)
	Set(ctx context.Context, key string, res CachedResponse) error
}

package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

type AccountRepo struct {
	q *sqlcgen.Queries
}

var _ domain.AccountRepo = (*AccountRepo)(nil)

func NewAccountRepo(pool *pgxpool.Pool) *AccountRepo {
	return &AccountRepo{q: sqlcgen.New(pool)}
}

func (r *AccountRepo) GetByUserID(ctx context.Context, userID uuid.UUID) (domain.Account, error) {
	a, err := r.q.GetAccountByUserID(ctx, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("get account by user: %w", err)
	}
	return toDomainAccount(a), nil
}

func (r *AccountRepo) GetByID(ctx context.Context, id uuid.UUID) (domain.Account, error) {
	a, err := r.q.GetAccountByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("get account by id: %w", err)
	}
	return toDomainAccount(a), nil
}

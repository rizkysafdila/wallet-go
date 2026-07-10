package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

const pgUniqueViolation = "23505"

type UserRepo struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

var _ domain.UserRepo = (*UserRepo)(nil)

func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool, q: sqlcgen.New(pool)}
}

func (r *UserRepo) CreateUserWithAccount(ctx context.Context, email, passwordHash string) (domain.User, domain.Account, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	q := r.q.WithTx(tx)
	u, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{Email: email, PasswordHash: passwordHash})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return domain.User{}, domain.Account{}, domain.ErrEmailTaken
		}
		return domain.User{}, domain.Account{}, fmt.Errorf("create user: %w", err)
	}
	a, err := q.CreateAccount(ctx, &u.ID)
	if err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("create account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("commit: %w", err)
	}
	return toDomainUser(u), toDomainAccount(a), nil
}

func (r *UserRepo) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	u, err := r.q.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("get user by email: %w", err)
	}
	return toDomainUser(u), nil
}

func toDomainUser(u sqlcgen.User) domain.User {
	return domain.User{ID: u.ID, Email: u.Email, PasswordHash: u.PasswordHash, CreatedAt: u.CreatedAt}
}

func toDomainAccount(a sqlcgen.Account) domain.Account {
	return domain.Account{ID: a.ID, UserID: a.UserID, Currency: a.Currency, Balance: a.Balance, CreatedAt: a.CreatedAt}
}

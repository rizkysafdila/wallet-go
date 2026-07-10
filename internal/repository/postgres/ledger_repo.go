package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

type LedgerRepo struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

var _ domain.LedgerRepo = (*LedgerRepo)(nil)

func NewLedgerRepo(pool *pgxpool.Pool) *LedgerRepo {
	return &LedgerRepo{pool: pool, q: sqlcgen.New(pool)}
}

// Execute performs one atomic double-entry movement:
//  1. lock both accounts FOR UPDATE in deterministic ID order (prevents
//     deadlock when two transfers cross),
//  2. check balance inside the lock (system account may go negative),
//  3. insert transaction + two ledger entries, update cached balances.
//
// The unique index on idempotency_key makes retries safe: a duplicate key
// aborts the insert and we return the original transaction instead.
func (r *LedgerRepo) Execute(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
	if p.Amount <= 0 {
		return domain.Transaction{}, domain.ErrInvalidAmount
	}
	if p.FromAccountID == p.ToAccountID {
		return domain.Transaction{}, domain.ErrSameAccount
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	q := r.q.WithTx(tx)

	first, second := p.FromAccountID, p.ToAccountID
	if bytes.Compare(second[:], first[:]) < 0 {
		first, second = second, first
	}
	firstAcct, err := lockAccount(ctx, q, first)
	if err != nil {
		return domain.Transaction{}, err
	}
	secondAcct, err := lockAccount(ctx, q, second)
	if err != nil {
		return domain.Transaction{}, err
	}

	fromBalance := firstAcct.Balance
	if secondAcct.ID == p.FromAccountID {
		fromBalance = secondAcct.Balance
	}
	if p.FromAccountID != domain.SystemAccountID && fromBalance < p.Amount {
		return domain.Transaction{}, domain.ErrInsufficientBalance
	}

	txn, err := q.CreateTransaction(ctx, sqlcgen.CreateTransactionParams{
		Type:           string(p.Type),
		IdempotencyKey: p.IdempotencyKey,
		FromAccountID:  p.FromAccountID,
		ToAccountID:    p.ToAccountID,
		Amount:         p.Amount,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			// Aborted tx is useless now; replay reads via the pool.
			_ = tx.Rollback(ctx)
			return r.replay(ctx, p)
		}
		return domain.Transaction{}, fmt.Errorf("create transaction: %w", err)
	}

	entries := []sqlcgen.CreateLedgerEntryParams{
		{TransactionID: txn.ID, AccountID: p.FromAccountID, Amount: -p.Amount},
		{TransactionID: txn.ID, AccountID: p.ToAccountID, Amount: p.Amount},
	}
	for _, e := range entries {
		if err := q.CreateLedgerEntry(ctx, e); err != nil {
			return domain.Transaction{}, fmt.Errorf("create ledger entry: %w", err)
		}
	}
	if err := q.UpdateAccountBalance(ctx, sqlcgen.UpdateAccountBalanceParams{ID: p.FromAccountID, Balance: -p.Amount}); err != nil {
		return domain.Transaction{}, fmt.Errorf("debit balance: %w", err)
	}
	if err := q.UpdateAccountBalance(ctx, sqlcgen.UpdateAccountBalanceParams{ID: p.ToAccountID, Balance: p.Amount}); err != nil {
		return domain.Transaction{}, fmt.Errorf("credit balance: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Transaction{}, fmt.Errorf("commit: %w", err)
	}
	return toDomainTransaction(txn), nil
}

// replay resolves an idempotency-key collision: identical params return the
// original transaction, differing params are a client bug -> conflict.
func (r *LedgerRepo) replay(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
	existing, err := r.GetByIdempotencyKey(ctx, p.IdempotencyKey)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("load existing transaction: %w", err)
	}
	if existing.Type != p.Type || existing.FromAccountID != p.FromAccountID ||
		existing.ToAccountID != p.ToAccountID || existing.Amount != p.Amount {
		return domain.Transaction{}, domain.ErrIdempotencyConflict
	}
	return existing, nil
}

func (r *LedgerRepo) GetByIdempotencyKey(ctx context.Context, key string) (domain.Transaction, error) {
	txn, err := r.q.GetTransactionByIdempotencyKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Transaction{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get by idempotency key: %w", err)
	}
	return toDomainTransaction(txn), nil
}

func (r *LedgerRepo) ListByAccount(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
	var (
		rows []sqlcgen.Transaction
		err  error
	)
	if before.IsZero() {
		rows, err = r.q.ListTransactionsFirstPage(ctx, sqlcgen.ListTransactionsFirstPageParams{
			FromAccountID: accountID, Limit: limit,
		})
	} else {
		rows, err = r.q.ListTransactionsAfterCursor(ctx, sqlcgen.ListTransactionsAfterCursorParams{
			FromAccountID: accountID, CreatedAt: before, ID: beforeID, Limit: limit,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	out := make([]domain.Transaction, len(rows))
	for i, row := range rows {
		out[i] = toDomainTransaction(row)
	}
	return out, nil
}

func lockAccount(ctx context.Context, q *sqlcgen.Queries, id uuid.UUID) (sqlcgen.Account, error) {
	a, err := q.GetAccountForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.Account{}, fmt.Errorf("account %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return sqlcgen.Account{}, fmt.Errorf("lock account: %w", err)
	}
	return a, nil
}

func toDomainTransaction(t sqlcgen.Transaction) domain.Transaction {
	return domain.Transaction{
		ID: t.ID, Type: domain.TxType(t.Type), Status: t.Status,
		IdempotencyKey: t.IdempotencyKey, FromAccountID: t.FromAccountID,
		ToAccountID: t.ToAccountID, Amount: t.Amount, CreatedAt: t.CreatedAt,
	}
}

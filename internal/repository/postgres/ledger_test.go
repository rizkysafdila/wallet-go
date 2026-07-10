//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

func seedUserAccount(t *testing.T, email string) domain.Account {
	t.Helper()
	_, a, err := postgres.NewUserRepo(testPool).CreateUserWithAccount(context.Background(), email, "h")
	require.NoError(t, err)
	return a
}

func deposit(t *testing.T, ledger *postgres.LedgerRepo, to uuid.UUID, amount int64, key string) domain.Transaction {
	t.Helper()
	txn, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: key, Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: to, Amount: amount,
	})
	require.NoError(t, err)
	return txn
}

func TestIntegration_DepositCreatesBalancedEntries(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "d@x.co")

	txn := deposit(t, ledger, a.ID, 5000, "dep-1")
	assert.Equal(t, domain.TxDeposit, txn.Type)
	assert.EqualValues(t, 5000, txn.Amount)

	got, err := postgres.NewAccountRepo(testPool).GetByID(ctx, a.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 5000, got.Balance)

	var count int
	err = testPool.QueryRow(ctx,
		`SELECT COUNT(*) FROM ledger_entries WHERE transaction_id = $1`, txn.ID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}

func TestIntegration_TransferMovesMoney(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "t1@x.co")
	b := seedUserAccount(t, "t2@x.co")
	deposit(t, ledger, a.ID, 10000, "dep-a")

	_, err := ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: "tr-1", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: b.ID, Amount: 4000,
	})
	require.NoError(t, err)

	accounts := postgres.NewAccountRepo(testPool)
	ga, _ := accounts.GetByID(ctx, a.ID)
	gb, _ := accounts.GetByID(ctx, b.ID)
	assert.EqualValues(t, 6000, ga.Balance)
	assert.EqualValues(t, 4000, gb.Balance)
}

func TestIntegration_InsufficientBalance(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "p1@x.co")
	b := seedUserAccount(t, "p2@x.co")
	deposit(t, ledger, a.ID, 100, "dep-p")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "tr-poor", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: b.ID, Amount: 101,
	})
	assert.ErrorIs(t, err, domain.ErrInsufficientBalance)
}

func TestIntegration_IdempotentReplay(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "i@x.co")

	p := domain.TransferParams{
		IdempotencyKey: "dep-same", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 700,
	}
	first, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	second, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)

	got, _ := postgres.NewAccountRepo(testPool).GetByID(ctx, a.ID)
	assert.EqualValues(t, 700, got.Balance, "replay must not double-credit")
}

func TestIntegration_IdempotencyConflict(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "c@x.co")

	p := domain.TransferParams{
		IdempotencyKey: "dep-c", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 100,
	}
	_, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	p.Amount = 200 // same key, different params
	_, err = ledger.Execute(ctx, p)
	assert.ErrorIs(t, err, domain.ErrIdempotencyConflict)
}

func TestIntegration_ExecuteValidation(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "v@x.co")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "v1", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 0,
	})
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)

	_, err = ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "v2", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: a.ID, Amount: 10,
	})
	assert.ErrorIs(t, err, domain.ErrSameAccount)
}

func TestIntegration_TransferToMissingAccount(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "m@x.co")
	deposit(t, ledger, a.ID, 100, "dep-m")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "tr-m", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: uuid.New(), Amount: 50,
	})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestIntegration_ListByAccountPagination(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "l@x.co")
	for i := 0; i < 5; i++ {
		deposit(t, ledger, a.ID, 100, "dep-l-"+string(rune('a'+i)))
	}

	page1, err := ledger.ListByAccount(ctx, a.ID, time.Time{}, uuid.Nil, 3)
	require.NoError(t, err)
	require.Len(t, page1, 3)

	last := page1[2]
	page2, err := ledger.ListByAccount(ctx, a.ID, last.CreatedAt, last.ID, 3)
	require.NoError(t, err)
	require.Len(t, page2, 2)

	seen := map[uuid.UUID]bool{}
	for _, tx := range append(page1, page2...) {
		assert.False(t, seen[tx.ID], "no duplicates across pages")
		seen[tx.ID] = true
	}
}

//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

// TestIntegration_ConcurrentTransfers hammers two accounts with opposing
// transfers from 50 goroutines. Invariants that must survive:
//  1. total money is conserved,
//  2. no user balance goes negative,
//  3. the cached balance column equals SUM(ledger_entries) per account.
func TestIntegration_ConcurrentTransfers(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)

	a := seedUserAccount(t, "conc-a@x.co")
	b := seedUserAccount(t, "conc-b@x.co")
	const seed = int64(1_000_000)
	deposit(t, ledger, a.ID, seed, "seed-a")
	deposit(t, ledger, b.ID, seed, "seed-b")

	const workers = 50
	const amount = int64(1000)
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			from, to := a.ID, b.ID
			if i%2 == 0 {
				from, to = b.ID, a.ID
			}
			_, err := ledger.Execute(ctx, domain.TransferParams{
				IdempotencyKey: fmt.Sprintf("conc-%d", i),
				Type:           domain.TxTransfer,
				FromAccountID:  from, ToAccountID: to, Amount: amount,
			})
			// ErrInsufficientBalance is a legal outcome under contention;
			// anything else is a bug.
			if err != nil && !errors.Is(err, domain.ErrInsufficientBalance) {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("unexpected transfer error: %v", err)
	}

	accounts := postgres.NewAccountRepo(testPool)
	ga, err := accounts.GetByID(ctx, a.ID)
	require.NoError(t, err)
	gb, err := accounts.GetByID(ctx, b.ID)
	require.NoError(t, err)

	// 1. Conservation: user money total unchanged.
	assert.Equal(t, 2*seed, ga.Balance+gb.Balance, "money must be conserved")

	// 2. No negative user balances.
	assert.GreaterOrEqual(t, ga.Balance, int64(0))
	assert.GreaterOrEqual(t, gb.Balance, int64(0))

	// 3. Cached balance == ledger truth, for every account incl. system.
	for _, id := range []uuid.UUID{a.ID, b.ID, domain.SystemAccountID} {
		var cached, ledgerSum int64
		err := testPool.QueryRow(ctx,
			`SELECT balance, (SELECT COALESCE(SUM(amount),0) FROM ledger_entries WHERE account_id = $1)
			 FROM accounts WHERE id = $1`, id).Scan(&cached, &ledgerSum)
		require.NoError(t, err)
		assert.Equal(t, ledgerSum, cached, "account %s: cache drifted from ledger", id)
	}

	// 4. Ledger globally balanced: all entries sum to zero.
	var total int64
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount),0) FROM ledger_entries`).Scan(&total))
	assert.EqualValues(t, 0, total)
}

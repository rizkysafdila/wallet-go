package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func fixedAccount(userID uuid.UUID) domain.Account {
	return domain.Account{ID: uuid.New(), UserID: &userID, Currency: "IDR", Balance: 1000}
}

func accountsMockFor(a domain.Account) *AccountRepoMock {
	return &AccountRepoMock{
		GetByUserIDFunc: func(ctx context.Context, userID uuid.UUID) (domain.Account, error) {
			return a, nil
		},
	}
}

func echoLedger() *LedgerRepoMock {
	return &LedgerRepoMock{
		ExecuteFunc: func(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
			return domain.Transaction{
				ID: uuid.New(), Type: p.Type, Status: "completed",
				IdempotencyKey: p.IdempotencyKey,
				FromAccountID:  p.FromAccountID, ToAccountID: p.ToAccountID,
				Amount: p.Amount, CreatedAt: time.Now(),
			}, nil
		},
	}
}

func TestDeposit_RoutesFromSystemAccount(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(acct), ledger)

	txn, err := svc.Deposit(context.Background(), userID, 500, "k1")
	require.NoError(t, err)
	assert.Equal(t, domain.TxDeposit, txn.Type)

	call := ledger.ExecuteCalls()[0].P
	assert.Equal(t, domain.SystemAccountID, call.FromAccountID)
	assert.Equal(t, acct.ID, call.ToAccountID)
	assert.EqualValues(t, 500, call.Amount)
}

func TestWithdraw_RoutesToSystemAccount(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(acct), ledger)

	_, err := svc.Withdraw(context.Background(), userID, 300, "k2")
	require.NoError(t, err)

	call := ledger.ExecuteCalls()[0].P
	assert.Equal(t, acct.ID, call.FromAccountID)
	assert.Equal(t, domain.SystemAccountID, call.ToAccountID)
	assert.Equal(t, domain.TxWithdraw, call.Type)
}

func TestMoneyOps_RejectBadInputBeforeRepo(t *testing.T) {
	userID := uuid.New()
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(fixedAccount(userID)), ledger)
	ctx := context.Background()

	_, err := svc.Deposit(ctx, userID, 0, "k")
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)
	_, err = svc.Deposit(ctx, userID, -5, "k")
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)
	_, err = svc.Deposit(ctx, userID, 5, "")
	assert.Error(t, err, "empty idempotency key must be rejected")

	assert.Empty(t, ledger.ExecuteCalls())
}

func TestTransfer_ToOwnAccountRejected(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	svc := NewWalletService(accountsMockFor(acct), echoLedger())

	_, err := svc.Transfer(context.Background(), userID, acct.ID, 100, "k3")
	assert.ErrorIs(t, err, domain.ErrSameAccount)
}

func TestListTransactions_CursorRoundTrip(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	now := time.Now().UTC().Truncate(time.Microsecond)

	txns := make([]domain.Transaction, 3)
	for i := range txns {
		txns[i] = domain.Transaction{ID: uuid.New(), CreatedAt: now.Add(-time.Duration(i) * time.Minute)}
	}
	ledger := &LedgerRepoMock{
		ListByAccountFunc: func(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
			if before.IsZero() {
				return txns, nil
			}
			assert.True(t, before.Equal(txns[2].CreatedAt))
			assert.Equal(t, txns[2].ID, beforeID)
			return nil, nil
		},
	}
	svc := NewWalletService(accountsMockFor(acct), ledger)

	items, next, err := svc.ListTransactions(context.Background(), userID, "", 3)
	require.NoError(t, err)
	assert.Len(t, items, 3)
	require.NotEmpty(t, next, "full page -> next cursor")

	items, next2, err := svc.ListTransactions(context.Background(), userID, next, 3)
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Empty(t, next2, "short page -> no cursor")
}

func TestListTransactions_BadCursor(t *testing.T) {
	userID := uuid.New()
	svc := NewWalletService(accountsMockFor(fixedAccount(userID)), echoLedger())
	_, _, err := svc.ListTransactions(context.Background(), userID, "!!garbage!!", 10)
	assert.ErrorIs(t, err, domain.ErrInvalidCursor)
}

func TestListTransactions_LimitClamped(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	var gotLimit int32
	ledger := &LedgerRepoMock{
		ListByAccountFunc: func(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
			gotLimit = limit
			return nil, nil
		},
	}
	svc := NewWalletService(accountsMockFor(acct), ledger)

	_, _, err := svc.ListTransactions(context.Background(), userID, "", 0)
	require.NoError(t, err)
	assert.EqualValues(t, 20, gotLimit, "default limit")

	_, _, err = svc.ListTransactions(context.Background(), userID, "", 9999)
	require.NoError(t, err)
	assert.EqualValues(t, 100, gotLimit, "max limit")
}

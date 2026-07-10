package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func reqWithUser(method, path, body string, userID uuid.UUID) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	r.Header.Set("Idempotency-Key", "test-key")
	return r.WithContext(withUserID(r.Context(), userID))
}

func sampleTxn(txType domain.TxType) domain.Transaction {
	return domain.Transaction{
		ID: uuid.New(), Type: txType, Status: "completed",
		FromAccountID: uuid.New(), ToAccountID: uuid.New(),
		Amount: 500, CreatedAt: time.Now(),
	}
}

func TestMe_ReturnsAccount(t *testing.T) {
	userID := uuid.New()
	wallet := &WalletServiceMock{
		GetAccountFunc: func(ctx context.Context, id uuid.UUID) (domain.Account, error) {
			assert.Equal(t, userID, id)
			return domain.Account{ID: uuid.New(), UserID: &userID, Currency: "IDR", Balance: 7500}, nil
		},
	}
	h := NewWalletHandler(wallet)
	w := httptest.NewRecorder()
	h.Me(w, reqWithUser("GET", "/api/v1/accounts/me", "", userID))

	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"balance":7500`)
	assert.Contains(t, w.Body.String(), `"currency":"IDR"`)
}

func TestDeposit_Created(t *testing.T) {
	userID := uuid.New()
	wallet := &WalletServiceMock{
		DepositFunc: func(ctx context.Context, id uuid.UUID, amount int64, key string) (domain.Transaction, error) {
			assert.EqualValues(t, 500, amount)
			assert.Equal(t, "test-key", key)
			return sampleTxn(domain.TxDeposit), nil
		},
	}
	h := NewWalletHandler(wallet)
	w := httptest.NewRecorder()
	h.Deposit(w, reqWithUser("POST", "/api/v1/deposits", `{"amount":500}`, userID))

	require.Equal(t, 201, w.Code)
	assert.Contains(t, w.Body.String(), `"type":"deposit"`)
}

func TestWithdraw_InsufficientBalance(t *testing.T) {
	wallet := &WalletServiceMock{
		WithdrawFunc: func(ctx context.Context, id uuid.UUID, amount int64, key string) (domain.Transaction, error) {
			return domain.Transaction{}, domain.ErrInsufficientBalance
		},
	}
	h := NewWalletHandler(wallet)
	w := httptest.NewRecorder()
	h.Withdraw(w, reqWithUser("POST", "/api/v1/withdrawals", `{"amount":99999}`, uuid.New()))
	assert.Equal(t, 422, w.Code)
}

func TestTransfer_Created(t *testing.T) {
	to := uuid.New()
	wallet := &WalletServiceMock{
		TransferFunc: func(ctx context.Context, userID, toAccountID uuid.UUID, amount int64, key string) (domain.Transaction, error) {
			assert.Equal(t, to, toAccountID)
			return sampleTxn(domain.TxTransfer), nil
		},
	}
	h := NewWalletHandler(wallet)
	w := httptest.NewRecorder()
	h.Transfer(w, reqWithUser("POST", "/api/v1/transfers",
		`{"to_account_id":"`+to.String()+`","amount":500}`, uuid.New()))
	require.Equal(t, 201, w.Code)
}

func TestTransfer_BadAccountID(t *testing.T) {
	h := NewWalletHandler(&WalletServiceMock{})
	w := httptest.NewRecorder()
	h.Transfer(w, reqWithUser("POST", "/api/v1/transfers",
		`{"to_account_id":"not-a-uuid","amount":500}`, uuid.New()))
	assert.Equal(t, 400, w.Code)
}

func TestListTransactions_PassesCursorAndLimit(t *testing.T) {
	wallet := &WalletServiceMock{
		ListTransactionsFunc: func(ctx context.Context, userID uuid.UUID, cursor string, limit int) ([]domain.Transaction, string, error) {
			assert.Equal(t, "abc", cursor)
			assert.Equal(t, 5, limit)
			return []domain.Transaction{sampleTxn(domain.TxDeposit)}, "next-cur", nil
		},
	}
	h := NewWalletHandler(wallet)
	w := httptest.NewRecorder()
	h.ListTransactions(w, reqWithUser("GET", "/api/v1/transactions?cursor=abc&limit=5", "", uuid.New()))

	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"next_cursor":"next-cur"`)
	assert.Contains(t, w.Body.String(), `"items"`)
}

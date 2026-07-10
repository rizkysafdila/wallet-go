package rest

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

type allowAll struct{}

func (allowAll) Allow(ctx context.Context, key string) (bool, error) { return true, nil }

type noopCache struct{}

func (noopCache) Get(ctx context.Context, key string) (CachedResponse, bool, error) {
	return CachedResponse{}, false, nil
}
func (noopCache) Set(ctx context.Context, key string, res CachedResponse) error { return nil }

func testRouter(auth AuthService, wallet WalletService) http.Handler {
	return NewRouter(Deps{
		Auth: auth, Wallet: wallet,
		Limiter: allowAll{}, IdemCache: noopCache{},
		Logger: slog.Default(),
		Ready:  func(ctx context.Context) error { return nil },
	})
}

func TestRouter_ProtectedRoutesRequireAuth(t *testing.T) {
	h := testRouter(&AuthServiceMock{}, &WalletServiceMock{})
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/accounts/me"},
		{"POST", "/api/v1/deposits"},
		{"POST", "/api/v1/withdrawals"},
		{"POST", "/api/v1/transfers"},
		{"GET", "/api/v1/transactions"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		assert.Equal(t, 401, w.Code, "%s %s", tc.method, tc.path)
	}
}

func TestRouter_MoneyRoutesRequireIdempotencyKey(t *testing.T) {
	userID := uuid.New()
	auth := &AuthServiceMock{
		VerifyTokenFunc: func(token string) (uuid.UUID, error) { return userID, nil },
	}
	h := testRouter(auth, &WalletServiceMock{})

	r := httptest.NewRequest("POST", "/api/v1/deposits", strings.NewReader(`{"amount":1}`))
	r.Header.Set("Authorization", "Bearer tok")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, 400, w.Code)
	assert.Contains(t, w.Body.String(), "Idempotency-Key")
}

func TestRouter_FullDepositFlow(t *testing.T) {
	userID := uuid.New()
	auth := &AuthServiceMock{
		VerifyTokenFunc: func(token string) (uuid.UUID, error) { return userID, nil },
	}
	wallet := &WalletServiceMock{
		DepositFunc: func(ctx context.Context, id uuid.UUID, amount int64, key string) (domain.Transaction, error) {
			assert.Equal(t, userID, id)
			return sampleTxn(domain.TxDeposit), nil
		},
	}
	h := testRouter(auth, wallet)

	r := httptest.NewRequest("POST", "/api/v1/deposits", strings.NewReader(`{"amount":500}`))
	r.Header.Set("Authorization", "Bearer tok")
	r.Header.Set("Idempotency-Key", "k1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, 201, w.Code)
}

func TestRouter_Healthz(t *testing.T) {
	h := testRouter(&AuthServiceMock{}, &WalletServiceMock{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	assert.Equal(t, 200, w.Code)
}

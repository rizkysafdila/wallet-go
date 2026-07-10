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

// capturingLimiter records the key it was called with while always allowing
// the request, so tests can assert which bucket a route lands in.
type capturingLimiter struct {
	allow   bool
	calls   int
	lastKey string
}

func (c *capturingLimiter) Allow(ctx context.Context, key string) (bool, error) {
	c.calls++
	c.lastKey = key
	return c.allow, nil
}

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

func TestRouter_PublicAuthRoutesAreIPRateLimited(t *testing.T) {
	limiter := &capturingLimiter{allow: true}
	h := NewRouter(Deps{
		Auth: &AuthServiceMock{
			LoginFunc: func(ctx context.Context, email, password string) (string, error) {
				return "", domain.ErrInvalidCredentials
			},
		},
		Wallet:    &WalletServiceMock{},
		Limiter:   limiter,
		IdemCache: noopCache{},
		Logger:    slog.Default(),
		Ready:     func(ctx context.Context) error { return nil },
	})

	r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"a@b.co","password":"x"}`))
	r.RemoteAddr = "1.2.3.4:5678"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, 1, limiter.calls, "RateLimit must run on the public auth route")
	assert.Equal(t, "ip:1.2.3.4", limiter.lastKey)
}

func TestRouter_PublicAuthRoutesRejectedWhenRateLimited(t *testing.T) {
	limiter := &capturingLimiter{allow: false}
	h := NewRouter(Deps{
		Auth:      &AuthServiceMock{},
		Wallet:    &WalletServiceMock{},
		Limiter:   limiter,
		IdemCache: noopCache{},
		Logger:    slog.Default(),
		Ready:     func(ctx context.Context) error { return nil },
	})

	r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"a@b.co","password":"x"}`))
	r.RemoteAddr = "1.2.3.4:5678"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, 429, w.Code)
}

func TestRouter_Healthz(t *testing.T) {
	h := testRouter(&AuthServiceMock{}, &WalletServiceMock{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	assert.Equal(t, 200, w.Code)
}

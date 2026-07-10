package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func okHandler(t *testing.T, check func(r *http.Request)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if check != nil {
			check(r)
		}
		w.WriteHeader(http.StatusOK)
	})
}

func TestRequestID_GeneratedAndPropagated(t *testing.T) {
	var got string
	h := RequestID(okHandler(t, func(r *http.Request) {
		got = RequestIDFromContext(r.Context())
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	require.NotEmpty(t, got)
	assert.Equal(t, got, w.Header().Get("X-Request-ID"))
}

func TestRecover_TurnsPanicInto500(t *testing.T) {
	h := Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("kaboom")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 500, w.Code)
	assert.NotContains(t, w.Body.String(), "kaboom")
}

func TestAuth_ValidToken(t *testing.T) {
	want := uuid.New()
	verify := func(token string) (uuid.UUID, error) {
		assert.Equal(t, "tok123", token)
		return want, nil
	}
	var got uuid.UUID
	h := Auth(verify)(okHandler(t, func(r *http.Request) {
		id, ok := UserIDFromContext(r.Context())
		require.True(t, ok)
		got = id
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer tok123")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, 200, w.Code)
	assert.Equal(t, want, got)
}

func TestAuth_MissingOrBadToken(t *testing.T) {
	verify := func(token string) (uuid.UUID, error) { return uuid.Nil, domain.ErrInvalidCredentials }
	h := Auth(verify)(okHandler(t, nil))

	for _, header := range []string{"", "Basic abc", "Bearer bad"} {
		r := httptest.NewRequest("GET", "/", nil)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assert.Equal(t, 401, w.Code, "header=%q", header)
	}
}

func TestRequireIdempotencyKey(t *testing.T) {
	h := RequireIdempotencyKey(okHandler(t, nil))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	assert.Equal(t, 400, w.Code)

	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Idempotency-Key", "k1")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, 200, w.Code)
}

type fakeLimiter struct {
	allow       bool
	capturedKey string
}

func (f *fakeLimiter) Allow(ctx context.Context, key string) (bool, error) {
	f.capturedKey = key
	return f.allow, nil
}

func TestRateLimit(t *testing.T) {
	h := RateLimit(&fakeLimiter{allow: false})(okHandler(t, nil))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 429, w.Code)

	h = RateLimit(&fakeLimiter{allow: true})(okHandler(t, nil))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 200, w.Code)
}

func TestRateLimit_AnonymousKeyUsesHostOnly(t *testing.T) {
	limiter := &fakeLimiter{allow: true}
	h := RateLimit(limiter)(okHandler(t, nil))

	r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
	r.RemoteAddr = "1.2.3.4:5678"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, 200, w.Code)
	assert.Equal(t, "ip:1.2.3.4", limiter.capturedKey)
}

func TestRateLimit_AnonymousKeyFallsBackToRawRemoteAddrWithoutPort(t *testing.T) {
	limiter := &fakeLimiter{allow: true}
	h := RateLimit(limiter)(okHandler(t, nil))

	r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
	r.RemoteAddr = "not-a-host-port"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, 200, w.Code)
	assert.Equal(t, "ip:not-a-host-port", limiter.capturedKey)
}

func TestRateLimit_UserKeyDoesNotCollideWithIPKey(t *testing.T) {
	limiter := &fakeLimiter{allow: true}
	h := RateLimit(limiter)(okHandler(t, nil))

	userID := uuid.New()
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "1.2.3.4:5678"
	r = r.WithContext(withUserID(r.Context(), userID))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	assert.Equal(t, userID.String(), limiter.capturedKey)
	assert.NotEqual(t, "ip:1.2.3.4", limiter.capturedKey)
}

type memCache struct{ m map[string]CachedResponse }

func (c *memCache) Get(ctx context.Context, key string) (CachedResponse, bool, error) {
	r, ok := c.m[key]
	return r, ok, nil
}
func (c *memCache) Set(ctx context.Context, key string, res CachedResponse) error {
	c.m[key] = res
	return nil
}

func TestIdempotencyReplay_CachesAndReplays(t *testing.T) {
	cache := &memCache{m: map[string]CachedResponse{}}
	calls := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"t1"}`))
	})
	h := IdempotencyReplay(cache)(inner)

	userID := uuid.New()
	mkReq := func() *http.Request {
		r := httptest.NewRequest("POST", "/deposits", nil)
		r.Header.Set("Idempotency-Key", "k9")
		return r.WithContext(withUserID(r.Context(), userID))
	}

	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, mkReq())
	assert.Equal(t, 201, w1.Code)

	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, mkReq())
	assert.Equal(t, 201, w2.Code)
	assert.Equal(t, w1.Body.String(), w2.Body.String())
	assert.Equal(t, "true", w2.Header().Get("X-Idempotent-Replay"))
	assert.Equal(t, 1, calls, "handler must run once")
}

func TestIdempotencyReplay_ScopedByRoute(t *testing.T) {
	cache := &memCache{m: map[string]CachedResponse{}}
	calls := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"t1"}`))
	})
	h := IdempotencyReplay(cache)(inner)

	userID := uuid.New()
	mkReq := func(path string) *http.Request {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Idempotency-Key", "same-key")
		return r.WithContext(withUserID(r.Context(), userID))
	}

	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, mkReq("/deposits"))
	assert.Equal(t, 201, w1.Code)

	// Same user, same Idempotency-Key, different path: must NOT replay.
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, mkReq("/transfers"))
	assert.Equal(t, 201, w2.Code)
	assert.Empty(t, w2.Header().Get("X-Idempotent-Replay"))
	assert.Equal(t, 2, calls, "handler must run for each distinct route")

	// Verify the cache actually holds two distinct keys.
	assert.Len(t, cache.m, 2)
	_, hasDeposit := cache.m[userID.String()+":POST:/deposits:same-key"]
	_, hasTransfer := cache.m[userID.String()+":POST:/transfers:same-key"]
	assert.True(t, hasDeposit)
	assert.True(t, hasTransfer)
}

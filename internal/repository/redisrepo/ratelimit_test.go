package redisrepo

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testClient(t *testing.T) (*redis.Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	return redis.NewClient(&redis.Options{Addr: mr.Addr()}), mr
}

func TestRateLimiter_AllowsWithinBurst(t *testing.T) {
	client, _ := testClient(t)
	l := NewRateLimiter(client, 1, 3) // 1 rps, burst 3
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		ok, err := l.Allow(ctx, "u1")
		require.NoError(t, err)
		assert.True(t, ok, "request %d within burst", i+1)
	}
	ok, err := l.Allow(ctx, "u1")
	require.NoError(t, err)
	assert.False(t, ok, "burst exhausted")
}

func TestRateLimiter_RefillsOverTime(t *testing.T) {
	client, mr := testClient(t)
	l := NewRateLimiter(client, 1, 1)
	ctx := context.Background()

	ok, _ := l.Allow(ctx, "u2")
	require.True(t, ok)
	ok, _ = l.Allow(ctx, "u2")
	require.False(t, ok)

	// Advance the limiter's clock instead of sleeping.
	l.now = func() time.Time { return time.Now().Add(1500 * time.Millisecond) }
	mr.FastForward(2 * time.Second) // keep TTLs coherent
	ok, err := l.Allow(ctx, "u2")
	require.NoError(t, err)
	assert.True(t, ok, "token refilled after ~1.5s at 1 rps")
}

func TestRateLimiter_KeysAreIndependent(t *testing.T) {
	client, _ := testClient(t)
	l := NewRateLimiter(client, 1, 1)
	ctx := context.Background()

	ok, _ := l.Allow(ctx, "a")
	require.True(t, ok)
	ok, _ = l.Allow(ctx, "b")
	assert.True(t, ok, "different key has its own bucket")
}

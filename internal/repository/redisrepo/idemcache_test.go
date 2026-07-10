package redisrepo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/transport/rest"
)

func TestIdemCache_RoundTrip(t *testing.T) {
	client, _ := testClient(t)
	c := NewIdemCache(client, time.Minute)
	ctx := context.Background()

	_, hit, err := c.Get(ctx, "missing")
	require.NoError(t, err)
	assert.False(t, hit)

	want := rest.CachedResponse{Status: 201, Body: []byte(`{"id":"x"}`)}
	require.NoError(t, c.Set(ctx, "k1", want))

	got, hit, err := c.Get(ctx, "k1")
	require.NoError(t, err)
	require.True(t, hit)
	assert.Equal(t, want, got)
}

func TestIdemCache_ImplementsRestContracts(t *testing.T) {
	client, _ := testClient(t)
	var _ rest.ResponseCache = NewIdemCache(client, time.Minute)
	var _ rest.Limiter = NewRateLimiter(client, 1, 1)
}

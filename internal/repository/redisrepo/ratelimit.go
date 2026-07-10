// Package redisrepo holds the Redis-backed adapters: token-bucket rate
// limiting and idempotency response caching.
package redisrepo

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// tokenBucketScript implements a classic token bucket atomically in Redis.
// State per key: tokens (float) + ts (last refill, microseconds). Refill is
// computed lazily from elapsed time; one token is consumed when available.
var tokenBucketScript = redis.NewScript(`
local key = KEYS[1]
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local now = tonumber(ARGV[3])

local state = redis.call('HMGET', key, 'tokens', 'ts')
local tokens = tonumber(state[1])
local ts = tonumber(state[2])
if tokens == nil then
  tokens = burst
  ts = now
end

local elapsed = math.max(0, now - ts) / 1000000
tokens = math.min(burst, tokens + elapsed * rate)

local allowed = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
end

redis.call('HSET', key, 'tokens', tokens, 'ts', now)
-- TTL must outlive a full refill cycle, or an idle bucket expires early and
-- the next request resets tokens to burst before the window has elapsed.
local ttl = 60000
if rate > 0 then
  ttl = math.max(ttl, math.ceil(burst / rate * 2000))
end
redis.call('PEXPIRE', key, ttl)
return allowed
`)

type RateLimiter struct {
	client *redis.Client
	rps    float64
	burst  int
	now    func() time.Time // injectable for tests
}

func NewRateLimiter(client *redis.Client, rps float64, burst int) *RateLimiter {
	return &RateLimiter{client: client, rps: rps, burst: burst, now: time.Now}
}

func (l *RateLimiter) Allow(ctx context.Context, key string) (bool, error) {
	res, err := tokenBucketScript.Run(ctx, l.client,
		[]string{"ratelimit:" + key},
		l.rps, l.burst, l.now().UnixMicro(),
	).Int()
	if err != nil {
		return false, fmt.Errorf("rate limit script: %w", err)
	}
	return res == 1, nil
}

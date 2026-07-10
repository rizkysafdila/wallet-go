package redisrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/rizkysafdila/wallet-go/internal/transport/rest"
)

type IdemCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewIdemCache(client *redis.Client, ttl time.Duration) *IdemCache {
	return &IdemCache{client: client, ttl: ttl}
}

func (c *IdemCache) Get(ctx context.Context, key string) (rest.CachedResponse, bool, error) {
	raw, err := c.client.Get(ctx, "idem:"+key).Bytes()
	if errors.Is(err, redis.Nil) {
		return rest.CachedResponse{}, false, nil
	}
	if err != nil {
		return rest.CachedResponse{}, false, fmt.Errorf("idem cache get: %w", err)
	}
	var res rest.CachedResponse
	if err := json.Unmarshal(raw, &res); err != nil {
		return rest.CachedResponse{}, false, fmt.Errorf("idem cache decode: %w", err)
	}
	return res, true, nil
}

func (c *IdemCache) Set(ctx context.Context, key string, res rest.CachedResponse) error {
	raw, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("idem cache encode: %w", err)
	}
	if err := c.client.Set(ctx, "idem:"+key, raw, c.ttl).Err(); err != nil {
		return fmt.Errorf("idem cache set: %w", err)
	}
	return nil
}

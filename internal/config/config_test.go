package config_test

import (
	"testing"
	"time"

	"github.com/rizkysafdila/wallet-go/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL": "postgres://wallet:wallet@localhost:5432/wallet?sslmode=disable",
		"JWT_SECRET":   "0123456789abcdef0123456789abcdef",
	}
}

func TestLoad_DefaultsApplied(t *testing.T) {
	cfg, err := config.Load(env(validEnv()))
	require.NoError(t, err)
	assert.Equal(t, ":8080", cfg.HTTPAddr)
	assert.Equal(t, ":9090", cfg.GRPCAddr)
	assert.Equal(t, "localhost:6379", cfg.RedisAddr)
	assert.Equal(t, 15*time.Minute, cfg.JWTTTL)
	assert.Equal(t, 10.0, cfg.RateLimitRPS)
	assert.Equal(t, 20, cfg.RateLimitBurst)
}

func TestLoad_MissingDatabaseURL(t *testing.T) {
	m := validEnv()
	delete(m, "DATABASE_URL")
	_, err := config.Load(env(m))
	assert.ErrorContains(t, err, "DATABASE_URL")
}

func TestLoad_ShortJWTSecret(t *testing.T) {
	m := validEnv()
	m["JWT_SECRET"] = "short"
	_, err := config.Load(env(m))
	assert.ErrorContains(t, err, "JWT_SECRET")
}

func TestLoad_BadDuration(t *testing.T) {
	m := validEnv()
	m["JWT_TTL"] = "banana"
	_, err := config.Load(env(m))
	assert.ErrorContains(t, err, "JWT_TTL")
}

func TestLoad_Overrides(t *testing.T) {
	m := validEnv()
	m["HTTP_ADDR"] = ":3000"
	m["RATE_LIMIT_RPS"] = "2.5"
	m["RATE_LIMIT_BURST"] = "5"
	cfg, err := config.Load(env(m))
	require.NoError(t, err)
	assert.Equal(t, ":3000", cfg.HTTPAddr)
	assert.Equal(t, 2.5, cfg.RateLimitRPS)
	assert.Equal(t, 5, cfg.RateLimitBurst)
}

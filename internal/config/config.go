// Package config loads and validates application configuration from
// environment variables. Load takes a getenv func so tests never mutate
// process state.
package config

import (
	"fmt"
	"strconv"
	"time"
)

type Config struct {
	HTTPAddr       string
	GRPCAddr       string
	DatabaseURL    string
	RedisAddr      string
	JWTSecret      string
	JWTTTL         time.Duration
	RateLimitRPS   float64
	RateLimitBurst int
}

func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:    orDefault(getenv("HTTP_ADDR"), ":8080"),
		GRPCAddr:    orDefault(getenv("GRPC_ADDR"), ":9090"),
		DatabaseURL: getenv("DATABASE_URL"),
		RedisAddr:   orDefault(getenv("REDIS_ADDR"), "localhost:6379"),
		JWTSecret:   getenv("JWT_SECRET"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if len(cfg.JWTSecret) < 32 {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least 32 bytes")
	}

	ttl, err := time.ParseDuration(orDefault(getenv("JWT_TTL"), "15m"))
	if err != nil {
		return Config{}, fmt.Errorf("parse JWT_TTL: %w", err)
	}
	cfg.JWTTTL = ttl

	rps, err := strconv.ParseFloat(orDefault(getenv("RATE_LIMIT_RPS"), "10"), 64)
	if err != nil {
		return Config{}, fmt.Errorf("parse RATE_LIMIT_RPS: %w", err)
	}
	cfg.RateLimitRPS = rps

	burst, err := strconv.Atoi(orDefault(getenv("RATE_LIMIT_BURST"), "20"))
	if err != nil {
		return Config{}, fmt.Errorf("parse RATE_LIMIT_BURST: %w", err)
	}
	cfg.RateLimitBurst = burst

	return cfg, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

# Wallet/Ledger Service Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Production-grade Go wallet service with double-entry ledger, JWT auth, REST + gRPC transports, Postgres + Redis, full test pyramid.

**Architecture:** Clean-ish layered: `domain` (entities/errors/interfaces) ← `service` (business logic) ← `repository/postgres` + `repository/redis` (adapters) ← `transport/rest` + `transport/rpc` (edges). DI via constructors, interfaces defined where consumed, composition root in `cmd/server`.

**Tech Stack:** Go ≥1.24, chi, pgx/v5 + sqlc, golang-migrate, go-redis, slog, prometheus/client_golang, golang-jwt/v5, alexedwards/argon2id, grpc + buf, testcontainers-go, miniredis, moq, testify.

## Global Constraints

- Module path: `github.com/rizkysafdila/wallet-go` — if GitHub username differs, replace EVERYWHERE consistently (go.mod, imports, proto go_package).
- Money is `int64` minor units (IDR). Floats for money are forbidden.
- All sentinel errors live in `internal/domain/errors.go`; wrap with `fmt.Errorf("...: %w", err)`; check with `errors.Is`.
- System account UUID: `00000000-0000-0000-0000-000000000001` (constant `domain.SystemAccountID`).
- Every DB/network call takes `context.Context` as first param.
- Unit tests: `go test -race -cover ./...` must pass with Docker OFF. Integration tests carry build tag `integration` and require Docker Desktop running.
- Commits: conventional format (`feat:`, `test:`, `chore:`...), one commit per task minimum.
- Windows host: run commands in PowerShell from `D:\Code\wallet-go`. `make` targets exist but every step lists the raw command.
- moq pinned: `go run github.com/matryer/moq@v0.5.3`. sqlc: `go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest`. buf: `go run github.com/bufbuild/buf/cmd/buf@latest`.

---

### Task 1: Project Scaffold

**Files:**
- Create: `go.mod` (via command), `.gitignore`, `.env.example`, `docker-compose.yml`, `Makefile`, `.golangci.yml`, `.air.toml`

**Interfaces:**
- Produces: module `github.com/rizkysafdila/wallet-go`; compose services `postgres` (5432, user/pass/db = wallet) and `redis` (6379).

- [ ] **Step 1: Init module**

Run: `go mod init github.com/rizkysafdila/wallet-go`
Expected: `go: creating new go.mod: module github.com/rizkysafdila/wallet-go`

- [ ] **Step 2: Write config files**

`.gitignore`:
```
.env
tmp/
bin/
coverage.out
*.exe
```

`.env.example`:
```
HTTP_ADDR=:8080
GRPC_ADDR=:9090
DATABASE_URL=postgres://wallet:wallet@localhost:5432/wallet?sslmode=disable
REDIS_ADDR=localhost:6379
JWT_SECRET=change-me-to-a-random-string-32-bytes-min!!
JWT_TTL=15m
RATE_LIMIT_RPS=10
RATE_LIMIT_BURST=20
```

`docker-compose.yml`:
```yaml
services:
  postgres:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: wallet
      POSTGRES_PASSWORD: wallet
      POSTGRES_DB: wallet
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U wallet"]
      interval: 5s
      timeout: 3s
      retries: 10
  redis:
    image: redis:7-alpine
    ports:
      - "6379:6379"
```

`Makefile`:
```make
.PHONY: run test test-integration lint sqlc proto up down

run:
	go run ./cmd/server

test:
	go test -race -cover ./...

test-integration:
	go test -race -count=1 -tags integration ./internal/repository/postgres/...

lint:
	golangci-lint run

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate

proto:
	go run github.com/bufbuild/buf/cmd/buf@latest generate

up:
	docker compose up -d

down:
	docker compose down -v
```

`.golangci.yml`:
```yaml
version: "2"
linters:
  enable:
    - misspell
    - gocritic
    - revive
    - gosec
    - bodyclose
    - noctx
    - copyloopvar
    - sqlclosecheck
```

`.air.toml`:
```toml
root = "."
tmp_dir = "tmp"

[build]
cmd = "go build -o ./tmp/main.exe ./cmd/server"
bin = "tmp/main.exe"
include_ext = ["go"]
exclude_dir = ["tmp", "docs", "gen"]
```

- [ ] **Step 3: Verify**

Run: `docker compose config --quiet; go build ./...`
Expected: no output, exit 0.

- [ ] **Step 4: Commit**

```bash
git add .
git commit -m "chore: scaffold project (compose, makefile, lint, air)"
```

---

### Task 2: Config Package

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces: `config.Load(getenv func(string) string) (Config, error)`; `Config{HTTPAddr, GRPCAddr, DatabaseURL, RedisAddr, JWTSecret string; JWTTTL time.Duration; RateLimitRPS float64; RateLimitBurst int}`.

- [ ] **Step 1: Write failing test**

`internal/config/config_test.go`:
```go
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
```

- [ ] **Step 2: Get deps, run test, verify failure**

Run: `go get github.com/stretchr/testify@latest` then `go test ./internal/config/`
Expected: FAIL — `undefined: config.Load` (package doesn't exist yet → build error).

- [ ] **Step 3: Implement**

`internal/config/config.go`:
```go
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
```

- [ ] **Step 4: Run tests, verify pass**

Run: `go test -race ./internal/config/`
Expected: `ok  github.com/rizkysafdila/wallet-go/internal/config`

- [ ] **Step 5: Commit**

```bash
git add internal/config go.mod go.sum
git commit -m "feat: env config loader with validation"
```

---

### Task 3: Domain Package

**Files:**
- Create: `internal/domain/wallet.go`, `internal/domain/errors.go`, `internal/domain/repos.go`

**Interfaces:**
- Produces (everything below is consumed by ALL later tasks — signatures are contract):
  - Types: `User`, `Account`, `Transaction`, `TransferParams`, `TxType` (+consts `TxDeposit`, `TxWithdraw`, `TxTransfer`), `SystemAccountID`
  - Errors: `ErrNotFound`, `ErrEmailTaken`, `ErrInvalidCredentials`, `ErrInvalidAmount`, `ErrSameAccount`, `ErrInsufficientBalance`, `ErrIdempotencyConflict`, `ErrInvalidCursor`
  - Interfaces: `UserRepo`, `AccountRepo`, `LedgerRepo`

- [ ] **Step 1: Write files** (types only — no behavior, build check replaces TDD here)

`internal/domain/wallet.go`:
```go
// Package domain holds the core entities, errors, and repository contracts.
// It depends on nothing inside this project.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// SystemAccountID is the double-entry counterparty for deposits and
// withdrawals. Seeded by migration 000001. Its balance may go negative.
var SystemAccountID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

type TxType string

const (
	TxDeposit  TxType = "deposit"
	TxWithdraw TxType = "withdraw"
	TxTransfer TxType = "transfer"
)

type User struct {
	ID           uuid.UUID
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

type Account struct {
	ID        uuid.UUID
	UserID    *uuid.UUID // nil for the system account
	Currency  string
	Balance   int64 // minor units, cached; source of truth is SUM(ledger_entries)
	CreatedAt time.Time
}

type Transaction struct {
	ID             uuid.UUID
	Type           TxType
	Status         string
	IdempotencyKey string
	FromAccountID  uuid.UUID
	ToAccountID    uuid.UUID
	Amount         int64 // minor units, always > 0
	CreatedAt      time.Time
}

// TransferParams describes one atomic money movement. Deposits use
// From=SystemAccountID; withdrawals use To=SystemAccountID.
type TransferParams struct {
	IdempotencyKey string
	Type           TxType
	FromAccountID  uuid.UUID
	ToAccountID    uuid.UUID
	Amount         int64
}
```

`internal/domain/errors.go`:
```go
package domain

import "errors"

var (
	ErrNotFound            = errors.New("not found")
	ErrEmailTaken          = errors.New("email already registered")
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrInvalidAmount       = errors.New("amount must be positive")
	ErrSameAccount         = errors.New("cannot transfer to the same account")
	ErrInsufficientBalance = errors.New("insufficient balance")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different parameters")
	ErrInvalidCursor       = errors.New("invalid pagination cursor")
)
```

`internal/domain/repos.go`:
```go
package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

//go:generate go run github.com/matryer/moq@v0.5.3 -out ../service/mocks_test.go -pkg service . UserRepo AccountRepo LedgerRepo

type UserRepo interface {
	// CreateUserWithAccount atomically creates the user and their wallet.
	// Duplicate email returns ErrEmailTaken.
	CreateUserWithAccount(ctx context.Context, email, passwordHash string) (User, Account, error)
	// GetUserByEmail returns ErrNotFound on miss.
	GetUserByEmail(ctx context.Context, email string) (User, error)
}

type AccountRepo interface {
	// Both return ErrNotFound on miss.
	GetByUserID(ctx context.Context, userID uuid.UUID) (Account, error)
	GetByID(ctx context.Context, id uuid.UUID) (Account, error)
}

type LedgerRepo interface {
	// Execute runs one atomic double-entry movement. Idempotent: replay
	// with identical params returns the original Transaction; same key
	// with different params returns ErrIdempotencyConflict. Insufficient
	// funds (non-system From) returns ErrInsufficientBalance.
	Execute(ctx context.Context, p TransferParams) (Transaction, error)
	// GetByIdempotencyKey returns ErrNotFound on miss.
	GetByIdempotencyKey(ctx context.Context, key string) (Transaction, error)
	// ListByAccount pages transactions touching accountID, newest first.
	// Zero `before` means first page. Cursor = (before, beforeID) of the
	// last item already seen.
	ListByAccount(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]Transaction, error)
}
```

- [ ] **Step 2: Verify build**

Run: `go get github.com/google/uuid@latest` then `go build ./...`
Expected: exit 0.

- [ ] **Step 3: Commit**

```bash
git add internal/domain go.mod go.sum
git commit -m "feat: domain entities, sentinel errors, repo contracts"
```

---

### Task 4: Migrations + sqlc

**Files:**
- Create: `migrations/000001_init.up.sql`, `migrations/000001_init.down.sql`, `migrations/migrations.go`, `sqlc.yaml`, `internal/repository/postgres/queries/wallet.sql`
- Generated: `internal/repository/postgres/sqlcgen/*` (committed)

**Interfaces:**
- Produces: `migrations.FS embed.FS`; sqlc package `sqlcgen` with `New(pool)`, `Queries.WithTx(tx)`, and typed methods used in Tasks 5–6: `CreateUser`, `GetUserByEmail`, `CreateAccount`, `GetAccountByUserID`, `GetAccountByID`, `GetAccountForUpdate`, `UpdateAccountBalance`, `CreateTransaction`, `GetTransactionByIdempotencyKey`, `CreateLedgerEntry`, `ListTransactionsFirstPage`, `ListTransactionsAfterCursor`, `SumLedgerEntries`.

- [ ] **Step 1: Write migration SQL**

`migrations/000001_init.up.sql`:
```sql
CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE accounts (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    UUID UNIQUE REFERENCES users (id), -- NULL for system account
    currency   TEXT NOT NULL DEFAULT 'IDR',
    balance    BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE transactions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    type            TEXT NOT NULL CHECK (type IN ('deposit', 'withdraw', 'transfer')),
    status          TEXT NOT NULL DEFAULT 'completed',
    idempotency_key TEXT NOT NULL UNIQUE,
    from_account_id UUID NOT NULL REFERENCES accounts (id),
    to_account_id   UUID NOT NULL REFERENCES accounts (id),
    amount          BIGINT NOT NULL CHECK (amount > 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (from_account_id <> to_account_id)
);

CREATE TABLE ledger_entries (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id UUID NOT NULL REFERENCES transactions (id),
    account_id     UUID NOT NULL REFERENCES accounts (id),
    amount         BIGINT NOT NULL, -- signed: debit negative, credit positive
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_ledger_entries_account ON ledger_entries (account_id, created_at);
CREATE INDEX idx_tx_from ON transactions (from_account_id, created_at DESC, id DESC);
CREATE INDEX idx_tx_to ON transactions (to_account_id, created_at DESC, id DESC);

-- Double-entry invariant: entries of a transaction sum to zero.
-- Deferred so both rows insert before the check fires at COMMIT.
CREATE FUNCTION assert_transaction_balanced() RETURNS trigger AS $$
DECLARE total BIGINT;
BEGIN
    SELECT COALESCE(SUM(amount), 0) INTO total
    FROM ledger_entries WHERE transaction_id = NEW.transaction_id;
    IF total <> 0 THEN
        RAISE EXCEPTION 'unbalanced transaction %: sum=%', NEW.transaction_id, total;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_ledger_balanced
    AFTER INSERT ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION assert_transaction_balanced();

-- System account: counterparty for deposits/withdrawals.
INSERT INTO accounts (id, user_id, currency)
VALUES ('00000000-0000-0000-0000-000000000001', NULL, 'IDR');
```

`migrations/000001_init.down.sql`:
```sql
DROP TABLE ledger_entries;
DROP TABLE transactions;
DROP TABLE accounts;
DROP TABLE users;
DROP FUNCTION assert_transaction_balanced();
```

`migrations/migrations.go`:
```go
// Package migrations embeds SQL migrations so the binary and tests can
// self-migrate via golang-migrate's iofs source.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
```

- [ ] **Step 2: Write sqlc config + queries**

`sqlc.yaml`:
```yaml
version: "2"
sql:
  - engine: "postgresql"
    schema: "migrations"
    queries: "internal/repository/postgres/queries"
    gen:
      go:
        package: "sqlcgen"
        out: "internal/repository/postgres/sqlcgen"
        sql_package: "pgx/v5"
        overrides:
          - db_type: "uuid"
            go_type: "github.com/google/uuid.UUID"
          - db_type: "uuid"
            nullable: true
            go_type:
              import: "github.com/google/uuid"
              type: "UUID"
              pointer: true
          - db_type: "pg_catalog.timestamptz"
            go_type: "time.Time"
```

`internal/repository/postgres/queries/wallet.sql`:
```sql
-- name: CreateUser :one
INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: CreateAccount :one
INSERT INTO accounts (user_id) VALUES ($1) RETURNING *;

-- name: GetAccountByUserID :one
SELECT * FROM accounts WHERE user_id = $1;

-- name: GetAccountByID :one
SELECT * FROM accounts WHERE id = $1;

-- name: GetAccountForUpdate :one
SELECT * FROM accounts WHERE id = $1 FOR UPDATE;

-- name: UpdateAccountBalance :exec
UPDATE accounts SET balance = balance + $2 WHERE id = $1;

-- name: CreateTransaction :one
INSERT INTO transactions (type, idempotency_key, from_account_id, to_account_id, amount)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetTransactionByIdempotencyKey :one
SELECT * FROM transactions WHERE idempotency_key = $1;

-- name: CreateLedgerEntry :exec
INSERT INTO ledger_entries (transaction_id, account_id, amount) VALUES ($1, $2, $3);

-- name: ListTransactionsFirstPage :many
SELECT * FROM transactions
WHERE from_account_id = $1 OR to_account_id = $1
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: ListTransactionsAfterCursor :many
SELECT * FROM transactions
WHERE (from_account_id = $1 OR to_account_id = $1)
  AND (created_at < $2 OR (created_at = $2 AND id < $3))
ORDER BY created_at DESC, id DESC
LIMIT $4;

-- name: SumLedgerEntries :one
SELECT COALESCE(SUM(amount), 0)::BIGINT AS balance
FROM ledger_entries WHERE account_id = $1;
```

- [ ] **Step 3: Generate + build**

Run:
```
go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate
go get github.com/jackc/pgx/v5@latest
go build ./...
```
Expected: `sqlcgen` package appears under `internal/repository/postgres/sqlcgen/`, build exit 0. If sqlc complains about a query, fix the SQL — do NOT hand-edit generated files.

- [ ] **Step 4: Commit**

```bash
git add migrations sqlc.yaml internal/repository go.mod go.sum
git commit -m "feat: schema migrations, double-entry trigger, sqlc queries"
```

---

### Task 5: Postgres Repos — Users + Accounts (integration harness)

**Files:**
- Create: `internal/repository/postgres/postgres.go` (Migrate helper), `internal/repository/postgres/user_repo.go`, `internal/repository/postgres/account_repo.go`
- Test: `internal/repository/postgres/main_test.go` (testcontainers harness), `internal/repository/postgres/user_account_test.go`

**Interfaces:**
- Consumes: `domain.UserRepo`, `domain.AccountRepo` contracts (Task 3); `sqlcgen` (Task 4); `migrations.FS`.
- Produces: `postgres.Migrate(databaseURL string) error`; `postgres.NewUserRepo(pool *pgxpool.Pool) *UserRepo`; `postgres.NewAccountRepo(pool *pgxpool.Pool) *AccountRepo`. Both satisfy their domain interfaces. Test harness globals `testPool *pgxpool.Pool` + `resetDB(t)` reused by Tasks 6 and 16.

- [ ] **Step 1: Write Migrate helper** (needed by harness before tests can run)

`internal/repository/postgres/postgres.go`:
```go
// Package postgres implements the domain repository contracts on pgx + sqlc.
package postgres

import (
	"errors"
	"fmt"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers pgx5://
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/rizkysafdila/wallet-go/migrations"
)

// Migrate applies all embedded migrations. Safe to call on every startup:
// no-op when the schema is current.
func Migrate(databaseURL string) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("load migration source: %w", err)
	}
	url := strings.Replace(databaseURL, "postgres://", "pgx5://", 1)
	m, err := migrate.NewWithSourceInstance("iofs", src, url)
	if err != nil {
		return fmt.Errorf("init migrate: %w", err)
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
```

- [ ] **Step 2: Write test harness + failing repo tests**

`internal/repository/postgres/main_test.go`:
```go
//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx := context.Background()
	pgC, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("wallet"),
		tcpostgres.WithUsername("wallet"),
		tcpostgres.WithPassword("wallet"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres container:", err)
		os.Exit(1)
	}
	url, err := pgC.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintln(os.Stderr, "connection string:", err)
		os.Exit(1)
	}
	if err := postgres.Migrate(url); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	testPool, err = pgxpool.New(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool:", err)
		os.Exit(1)
	}
	code := m.Run()
	testPool.Close()
	_ = pgC.Terminate(ctx)
	os.Exit(code)
}

// resetDB wipes user data but keeps the seeded system account.
func resetDB(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(), `
		DELETE FROM ledger_entries;
		DELETE FROM transactions;
		DELETE FROM accounts WHERE user_id IS NOT NULL;
		DELETE FROM users;
		UPDATE accounts SET balance = 0 WHERE user_id IS NULL;
	`)
	if err != nil {
		t.Fatalf("resetDB: %v", err)
	}
}
```

`internal/repository/postgres/user_account_test.go`:
```go
//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

func TestIntegration_CreateUserWithAccount(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	users := postgres.NewUserRepo(testPool)
	accounts := postgres.NewAccountRepo(testPool)

	u, a, err := users.CreateUserWithAccount(ctx, "a@b.co", "hash")
	require.NoError(t, err)
	assert.Equal(t, "a@b.co", u.Email)
	require.NotNil(t, a.UserID)
	assert.Equal(t, u.ID, *a.UserID)
	assert.Equal(t, "IDR", a.Currency)
	assert.EqualValues(t, 0, a.Balance)

	got, err := accounts.GetByUserID(ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, a.ID, got.ID)

	byID, err := accounts.GetByID(ctx, a.ID)
	require.NoError(t, err)
	assert.Equal(t, a.ID, byID.ID)
}

func TestIntegration_DuplicateEmail(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	users := postgres.NewUserRepo(testPool)

	_, _, err := users.CreateUserWithAccount(ctx, "dup@b.co", "h")
	require.NoError(t, err)
	_, _, err = users.CreateUserWithAccount(ctx, "dup@b.co", "h")
	assert.ErrorIs(t, err, domain.ErrEmailTaken)
}

func TestIntegration_GetUserByEmail(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	users := postgres.NewUserRepo(testPool)

	_, _, err := users.CreateUserWithAccount(ctx, "x@y.co", "h")
	require.NoError(t, err)

	u, err := users.GetUserByEmail(ctx, "x@y.co")
	require.NoError(t, err)
	assert.Equal(t, "x@y.co", u.Email)

	_, err = users.GetUserByEmail(ctx, "nope@y.co")
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestIntegration_AccountNotFound(t *testing.T) {
	resetDB(t)
	accounts := postgres.NewAccountRepo(testPool)
	_, err := accounts.GetByUserID(context.Background(), uuid.New())
	assert.ErrorIs(t, err, domain.ErrNotFound)
}
```

- [ ] **Step 3: Get deps, run, verify failure**

Run:
```
go get github.com/golang-migrate/migrate/v4@latest github.com/testcontainers/testcontainers-go@latest github.com/testcontainers/testcontainers-go/modules/postgres@latest
go test -tags integration ./internal/repository/postgres/
```
Expected: FAIL — `undefined: postgres.NewUserRepo`.

- [ ] **Step 4: Implement repos**

`internal/repository/postgres/user_repo.go`:
```go
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

const pgUniqueViolation = "23505"

type UserRepo struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool, q: sqlcgen.New(pool)}
}

func (r *UserRepo) CreateUserWithAccount(ctx context.Context, email, passwordHash string) (domain.User, domain.Account, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	q := r.q.WithTx(tx)
	u, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{Email: email, PasswordHash: passwordHash})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return domain.User{}, domain.Account{}, domain.ErrEmailTaken
		}
		return domain.User{}, domain.Account{}, fmt.Errorf("create user: %w", err)
	}
	a, err := q.CreateAccount(ctx, &u.ID)
	if err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("create account: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, domain.Account{}, fmt.Errorf("commit: %w", err)
	}
	return toDomainUser(u), toDomainAccount(a), nil
}

func (r *UserRepo) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	u, err := r.q.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("get user by email: %w", err)
	}
	return toDomainUser(u), nil
}

func toDomainUser(u sqlcgen.User) domain.User {
	return domain.User{ID: u.ID, Email: u.Email, PasswordHash: u.PasswordHash, CreatedAt: u.CreatedAt}
}

func toDomainAccount(a sqlcgen.Account) domain.Account {
	return domain.Account{ID: a.ID, UserID: a.UserID, Currency: a.Currency, Balance: a.Balance, CreatedAt: a.CreatedAt}
}
```

`internal/repository/postgres/account_repo.go`:
```go
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

type AccountRepo struct {
	q *sqlcgen.Queries
}

func NewAccountRepo(pool *pgxpool.Pool) *AccountRepo {
	return &AccountRepo{q: sqlcgen.New(pool)}
}

func (r *AccountRepo) GetByUserID(ctx context.Context, userID uuid.UUID) (domain.Account, error) {
	a, err := r.q.GetAccountByUserID(ctx, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("get account by user: %w", err)
	}
	return toDomainAccount(a), nil
}

func (r *AccountRepo) GetByID(ctx context.Context, id uuid.UUID) (domain.Account, error) {
	a, err := r.q.GetAccountByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Account{}, fmt.Errorf("get account by id: %w", err)
	}
	return toDomainAccount(a), nil
}
```

Note: if sqlc generated `CreateAccount`/`GetAccountByUserID` params as `uuid.UUID` (not `*uuid.UUID`) or `pgtype` types, adjust the call sites to match the generated signatures — generated code wins; never edit it.

Add compile-time contract checks — in `user_repo.go`:
```go
var _ domain.UserRepo = (*UserRepo)(nil)
```
and in `account_repo.go`:
```go
var _ domain.AccountRepo = (*AccountRepo)(nil)
```

- [ ] **Step 5: Run, verify pass** (Docker Desktop must be running)

Run: `go test -race -count=1 -tags integration ./internal/repository/postgres/`
Expected: `ok` — all 4 tests pass.

- [ ] **Step 6: Verify unit suite still green without Docker**

Run: `go test -race ./...`
Expected: `ok` everywhere; integration files excluded by build tag.

- [ ] **Step 7: Commit**

```bash
git add internal/repository go.mod go.sum
git commit -m "feat: postgres user/account repos with testcontainers harness"
```

---

### Task 6: Postgres Ledger Repo (core money engine)

**Files:**
- Create: `internal/repository/postgres/ledger_repo.go`
- Test: `internal/repository/postgres/ledger_test.go`

**Interfaces:**
- Consumes: harness from Task 5 (`testPool`, `resetDB`), `sqlcgen`, `domain.LedgerRepo` contract.
- Produces: `postgres.NewLedgerRepo(pool *pgxpool.Pool) *LedgerRepo` satisfying `domain.LedgerRepo`.

- [ ] **Step 1: Write failing tests**

`internal/repository/postgres/ledger_test.go`:
```go
//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

func seedUserAccount(t *testing.T, email string) domain.Account {
	t.Helper()
	_, a, err := postgres.NewUserRepo(testPool).CreateUserWithAccount(context.Background(), email, "h")
	require.NoError(t, err)
	return a
}

func deposit(t *testing.T, ledger *postgres.LedgerRepo, to uuid.UUID, amount int64, key string) domain.Transaction {
	t.Helper()
	txn, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: key, Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: to, Amount: amount,
	})
	require.NoError(t, err)
	return txn
}

func TestIntegration_DepositCreatesBalancedEntries(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "d@x.co")

	txn := deposit(t, ledger, a.ID, 5000, "dep-1")
	assert.Equal(t, domain.TxDeposit, txn.Type)
	assert.EqualValues(t, 5000, txn.Amount)

	got, err := postgres.NewAccountRepo(testPool).GetByID(ctx, a.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 5000, got.Balance)

	var count int
	err = testPool.QueryRow(ctx,
		`SELECT COUNT(*) FROM ledger_entries WHERE transaction_id = $1`, txn.ID).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}

func TestIntegration_TransferMovesMoney(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "t1@x.co")
	b := seedUserAccount(t, "t2@x.co")
	deposit(t, ledger, a.ID, 10000, "dep-a")

	_, err := ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: "tr-1", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: b.ID, Amount: 4000,
	})
	require.NoError(t, err)

	accounts := postgres.NewAccountRepo(testPool)
	ga, _ := accounts.GetByID(ctx, a.ID)
	gb, _ := accounts.GetByID(ctx, b.ID)
	assert.EqualValues(t, 6000, ga.Balance)
	assert.EqualValues(t, 4000, gb.Balance)
}

func TestIntegration_InsufficientBalance(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "p1@x.co")
	b := seedUserAccount(t, "p2@x.co")
	deposit(t, ledger, a.ID, 100, "dep-p")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "tr-poor", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: b.ID, Amount: 101,
	})
	assert.ErrorIs(t, err, domain.ErrInsufficientBalance)
}

func TestIntegration_IdempotentReplay(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "i@x.co")

	p := domain.TransferParams{
		IdempotencyKey: "dep-same", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 700,
	}
	first, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	second, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)

	got, _ := postgres.NewAccountRepo(testPool).GetByID(ctx, a.ID)
	assert.EqualValues(t, 700, got.Balance, "replay must not double-credit")
}

func TestIntegration_IdempotencyConflict(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "c@x.co")

	p := domain.TransferParams{
		IdempotencyKey: "dep-c", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 100,
	}
	_, err := ledger.Execute(ctx, p)
	require.NoError(t, err)
	p.Amount = 200 // same key, different params
	_, err = ledger.Execute(ctx, p)
	assert.ErrorIs(t, err, domain.ErrIdempotencyConflict)
}

func TestIntegration_ExecuteValidation(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "v@x.co")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "v1", Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: a.ID, Amount: 0,
	})
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)

	_, err = ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "v2", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: a.ID, Amount: 10,
	})
	assert.ErrorIs(t, err, domain.ErrSameAccount)
}

func TestIntegration_TransferToMissingAccount(t *testing.T) {
	resetDB(t)
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "m@x.co")
	deposit(t, ledger, a.ID, 100, "dep-m")

	_, err := ledger.Execute(context.Background(), domain.TransferParams{
		IdempotencyKey: "tr-m", Type: domain.TxTransfer,
		FromAccountID: a.ID, ToAccountID: uuid.New(), Amount: 50,
	})
	assert.ErrorIs(t, err, domain.ErrNotFound)
}

func TestIntegration_ListByAccountPagination(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)
	a := seedUserAccount(t, "l@x.co")
	for i := 0; i < 5; i++ {
		deposit(t, ledger, a.ID, 100, "dep-l-"+string(rune('a'+i)))
	}

	page1, err := ledger.ListByAccount(ctx, a.ID, time.Time{}, uuid.Nil, 3)
	require.NoError(t, err)
	require.Len(t, page1, 3)

	last := page1[2]
	page2, err := ledger.ListByAccount(ctx, a.ID, last.CreatedAt, last.ID, 3)
	require.NoError(t, err)
	require.Len(t, page2, 2)

	seen := map[uuid.UUID]bool{}
	for _, tx := range append(page1, page2...) {
		assert.False(t, seen[tx.ID], "no duplicates across pages")
		seen[tx.ID] = true
	}
}
```

- [ ] **Step 2: Run, verify failure**

Run: `go test -race -count=1 -tags integration ./internal/repository/postgres/`
Expected: FAIL — `undefined: postgres.NewLedgerRepo`.

- [ ] **Step 3: Implement**

`internal/repository/postgres/ledger_repo.go`:
```go
package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres/sqlcgen"
)

type LedgerRepo struct {
	pool *pgxpool.Pool
	q    *sqlcgen.Queries
}

var _ domain.LedgerRepo = (*LedgerRepo)(nil)

func NewLedgerRepo(pool *pgxpool.Pool) *LedgerRepo {
	return &LedgerRepo{pool: pool, q: sqlcgen.New(pool)}
}

// Execute performs one atomic double-entry movement:
//  1. lock both accounts FOR UPDATE in deterministic ID order (prevents
//     deadlock when two transfers cross),
//  2. check balance inside the lock (system account may go negative),
//  3. insert transaction + two ledger entries, update cached balances.
//
// The unique index on idempotency_key makes retries safe: a duplicate key
// aborts the insert and we return the original transaction instead.
func (r *LedgerRepo) Execute(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
	if p.Amount <= 0 {
		return domain.Transaction{}, domain.ErrInvalidAmount
	}
	if p.FromAccountID == p.ToAccountID {
		return domain.Transaction{}, domain.ErrSameAccount
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit

	q := r.q.WithTx(tx)

	first, second := p.FromAccountID, p.ToAccountID
	if bytes.Compare(second[:], first[:]) < 0 {
		first, second = second, first
	}
	firstAcct, err := lockAccount(ctx, q, first)
	if err != nil {
		return domain.Transaction{}, err
	}
	secondAcct, err := lockAccount(ctx, q, second)
	if err != nil {
		return domain.Transaction{}, err
	}

	fromBalance := firstAcct.Balance
	if secondAcct.ID == p.FromAccountID {
		fromBalance = secondAcct.Balance
	}
	if p.FromAccountID != domain.SystemAccountID && fromBalance < p.Amount {
		return domain.Transaction{}, domain.ErrInsufficientBalance
	}

	txn, err := q.CreateTransaction(ctx, sqlcgen.CreateTransactionParams{
		Type:           string(p.Type),
		IdempotencyKey: p.IdempotencyKey,
		FromAccountID:  p.FromAccountID,
		ToAccountID:    p.ToAccountID,
		Amount:         p.Amount,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			// Aborted tx is useless now; replay reads via the pool.
			_ = tx.Rollback(ctx)
			return r.replay(ctx, p)
		}
		return domain.Transaction{}, fmt.Errorf("create transaction: %w", err)
	}

	entries := []sqlcgen.CreateLedgerEntryParams{
		{TransactionID: txn.ID, AccountID: p.FromAccountID, Amount: -p.Amount},
		{TransactionID: txn.ID, AccountID: p.ToAccountID, Amount: p.Amount},
	}
	for _, e := range entries {
		if err := q.CreateLedgerEntry(ctx, e); err != nil {
			return domain.Transaction{}, fmt.Errorf("create ledger entry: %w", err)
		}
	}
	if err := q.UpdateAccountBalance(ctx, sqlcgen.UpdateAccountBalanceParams{ID: p.FromAccountID, Balance: -p.Amount}); err != nil {
		return domain.Transaction{}, fmt.Errorf("debit balance: %w", err)
	}
	if err := q.UpdateAccountBalance(ctx, sqlcgen.UpdateAccountBalanceParams{ID: p.ToAccountID, Balance: p.Amount}); err != nil {
		return domain.Transaction{}, fmt.Errorf("credit balance: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Transaction{}, fmt.Errorf("commit: %w", err)
	}
	return toDomainTransaction(txn), nil
}

// replay resolves an idempotency-key collision: identical params return the
// original transaction, differing params are a client bug -> conflict.
func (r *LedgerRepo) replay(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
	existing, err := r.GetByIdempotencyKey(ctx, p.IdempotencyKey)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("load existing transaction: %w", err)
	}
	if existing.Type != p.Type || existing.FromAccountID != p.FromAccountID ||
		existing.ToAccountID != p.ToAccountID || existing.Amount != p.Amount {
		return domain.Transaction{}, domain.ErrIdempotencyConflict
	}
	return existing, nil
}

func (r *LedgerRepo) GetByIdempotencyKey(ctx context.Context, key string) (domain.Transaction, error) {
	txn, err := r.q.GetTransactionByIdempotencyKey(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Transaction{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get by idempotency key: %w", err)
	}
	return toDomainTransaction(txn), nil
}

func (r *LedgerRepo) ListByAccount(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
	var (
		rows []sqlcgen.Transaction
		err  error
	)
	if before.IsZero() {
		rows, err = r.q.ListTransactionsFirstPage(ctx, sqlcgen.ListTransactionsFirstPageParams{
			FromAccountID: accountID, Limit: limit,
		})
	} else {
		rows, err = r.q.ListTransactionsAfterCursor(ctx, sqlcgen.ListTransactionsAfterCursorParams{
			FromAccountID: accountID, CreatedAt: before, ID: beforeID, Limit: limit,
		})
	}
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	out := make([]domain.Transaction, len(rows))
	for i, row := range rows {
		out[i] = toDomainTransaction(row)
	}
	return out, nil
}

func lockAccount(ctx context.Context, q *sqlcgen.Queries, id uuid.UUID) (sqlcgen.Account, error) {
	a, err := q.GetAccountForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.Account{}, fmt.Errorf("account %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return sqlcgen.Account{}, fmt.Errorf("lock account: %w", err)
	}
	return a, nil
}

func toDomainTransaction(t sqlcgen.Transaction) domain.Transaction {
	return domain.Transaction{
		ID: t.ID, Type: domain.TxType(t.Type), Status: t.Status,
		IdempotencyKey: t.IdempotencyKey, FromAccountID: t.FromAccountID,
		ToAccountID: t.ToAccountID, Amount: t.Amount, CreatedAt: t.CreatedAt,
	}
}
```

Note: sqlc names the generated params by column; if `ListTransactionsFirstPage` generated a single positional param or different field names, match the generated struct. Same for `UpdateAccountBalance` (second param is the delta added to balance — sqlc may name it `Balance` after the column; rename the SQL param with `sqlc.arg(delta)` if you want a nicer name: `UPDATE accounts SET balance = balance + sqlc.arg(delta) WHERE id = $1`, then regenerate).

- [ ] **Step 4: Run, verify pass**

Run: `go test -race -count=1 -tags integration ./internal/repository/postgres/`
Expected: all tests pass, including Task 5's.

- [ ] **Step 5: Commit**

```bash
git add internal/repository
git commit -m "feat: atomic double-entry ledger repo with idempotency and ordered locking"
```

---

### Task 7: Auth Service

**Files:**
- Create: `internal/service/auth.go`
- Test: `internal/service/auth_test.go`, generated `internal/service/mocks_test.go`

**Interfaces:**
- Consumes: `domain.UserRepo` (mocked via moq).
- Produces: `service.NewAuthService(users domain.UserRepo, secret []byte, ttl time.Duration) *AuthService` with methods `Register(ctx, email, password string) (domain.User, error)`, `Login(ctx, email, password string) (string, error)`, `VerifyToken(token string) (uuid.UUID, error)`. Struct has private `now func() time.Time` field (tests override).

- [ ] **Step 1: Generate mocks**

Run: `go run github.com/matryer/moq@v0.5.3 -out internal/service/mocks_test.go -pkg service ./internal/domain UserRepo AccountRepo LedgerRepo`
Expected: `internal/service/mocks_test.go` created with `UserRepoMock`, `AccountRepoMock`, `LedgerRepoMock`.

- [ ] **Step 2: Write failing tests**

`internal/service/auth_test.go`:
```go
package service

import (
	"context"
	"testing"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func newAuth(users domain.UserRepo) *AuthService {
	return NewAuthService(users, testSecret, 15*time.Minute)
}

func TestRegister_HashesPassword(t *testing.T) {
	users := &UserRepoMock{
		CreateUserWithAccountFunc: func(ctx context.Context, email, hash string) (domain.User, domain.Account, error) {
			return domain.User{ID: uuid.New(), Email: email, PasswordHash: hash}, domain.Account{}, nil
		},
	}
	u, err := newAuth(users).Register(context.Background(), "a@b.co", "secretpw1")
	require.NoError(t, err)
	assert.Equal(t, "a@b.co", u.Email)

	sentHash := users.CreateUserWithAccountCalls()[0].PasswordHash
	assert.NotEqual(t, "secretpw1", sentHash, "must never store plaintext")
	ok, err := argon2id.ComparePasswordAndHash("secretpw1", sentHash)
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestRegister_Validation(t *testing.T) {
	users := &UserRepoMock{}
	auth := newAuth(users)

	_, err := auth.Register(context.Background(), "not-an-email", "secretpw1")
	assert.Error(t, err)

	_, err = auth.Register(context.Background(), "a@b.co", "short")
	assert.Error(t, err)

	assert.Empty(t, users.CreateUserWithAccountCalls(), "repo must not be hit on invalid input")
}

func TestRegister_DuplicateEmailPassesThrough(t *testing.T) {
	users := &UserRepoMock{
		CreateUserWithAccountFunc: func(ctx context.Context, email, hash string) (domain.User, domain.Account, error) {
			return domain.User{}, domain.Account{}, domain.ErrEmailTaken
		},
	}
	_, err := newAuth(users).Register(context.Background(), "a@b.co", "secretpw1")
	assert.ErrorIs(t, err, domain.ErrEmailTaken)
}

func TestLogin_SuccessIssuesVerifiableToken(t *testing.T) {
	hash, err := argon2id.CreateHash("secretpw1", argon2id.DefaultParams)
	require.NoError(t, err)
	id := uuid.New()
	users := &UserRepoMock{
		GetUserByEmailFunc: func(ctx context.Context, email string) (domain.User, error) {
			return domain.User{ID: id, Email: email, PasswordHash: hash}, nil
		},
	}
	auth := newAuth(users)
	token, err := auth.Login(context.Background(), "a@b.co", "secretpw1")
	require.NoError(t, err)

	got, err := auth.VerifyToken(token)
	require.NoError(t, err)
	assert.Equal(t, id, got)
}

func TestLogin_WrongPassword(t *testing.T) {
	hash, _ := argon2id.CreateHash("rightpw12", argon2id.DefaultParams)
	users := &UserRepoMock{
		GetUserByEmailFunc: func(ctx context.Context, email string) (domain.User, error) {
			return domain.User{ID: uuid.New(), PasswordHash: hash}, nil
		},
	}
	_, err := newAuth(users).Login(context.Background(), "a@b.co", "wrongpw12")
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials)
}

func TestLogin_UnknownEmailMasksNotFound(t *testing.T) {
	users := &UserRepoMock{
		GetUserByEmailFunc: func(ctx context.Context, email string) (domain.User, error) {
			return domain.User{}, domain.ErrNotFound
		},
	}
	_, err := newAuth(users).Login(context.Background(), "ghost@b.co", "whatever1")
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials, "must not leak account existence")
}

func TestVerifyToken_Expired(t *testing.T) {
	hash, _ := argon2id.CreateHash("secretpw1", argon2id.DefaultParams)
	users := &UserRepoMock{
		GetUserByEmailFunc: func(ctx context.Context, email string) (domain.User, error) {
			return domain.User{ID: uuid.New(), PasswordHash: hash}, nil
		},
	}
	auth := newAuth(users)
	auth.now = func() time.Time { return time.Now().Add(-time.Hour) } // issue in the past
	token, err := auth.Login(context.Background(), "a@b.co", "secretpw1")
	require.NoError(t, err)

	_, err = auth.VerifyToken(token)
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials)
}

func TestVerifyToken_Garbage(t *testing.T) {
	_, err := newAuth(&UserRepoMock{}).VerifyToken("not.a.jwt")
	assert.ErrorIs(t, err, domain.ErrInvalidCredentials)
}
```

- [ ] **Step 3: Get deps, run, verify failure**

Run:
```
go get github.com/alexedwards/argon2id@latest github.com/golang-jwt/jwt/v5@latest
go test ./internal/service/
```
Expected: FAIL — `undefined: NewAuthService`.

- [ ] **Step 4: Implement**

`internal/service/auth.go`:
```go
// Package service contains the business logic, depending only on domain
// contracts. Transports call into here; repositories are injected.
package service

import (
	"context"
	"fmt"
	"net/mail"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

const minPasswordLen = 8

type AuthService struct {
	users  domain.UserRepo
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewAuthService(users domain.UserRepo, secret []byte, ttl time.Duration) *AuthService {
	return &AuthService{users: users, secret: secret, ttl: ttl, now: time.Now}
}

func (s *AuthService) Register(ctx context.Context, email, password string) (domain.User, error) {
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.User{}, fmt.Errorf("invalid email: %w", err)
	}
	if len(password) < minPasswordLen {
		return domain.User{}, fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	hash, err := argon2id.CreateHash(password, argon2id.DefaultParams)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}
	u, _, err := s.users.CreateUserWithAccount(ctx, email, hash)
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *AuthService) Login(ctx context.Context, email, password string) (string, error) {
	u, err := s.users.GetUserByEmail(ctx, email)
	if err != nil {
		// Mask not-found as invalid credentials: never reveal which
		// emails have accounts.
		return "", domain.ErrInvalidCredentials
	}
	ok, err := argon2id.ComparePasswordAndHash(password, u.PasswordHash)
	if err != nil {
		return "", fmt.Errorf("compare password: %w", err)
	}
	if !ok {
		return "", domain.ErrInvalidCredentials
	}

	now := s.now()
	claims := jwt.RegisteredClaims{
		Subject:   u.ID.String(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(s.ttl)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return token, nil
}

func (s *AuthService) VerifyToken(tokenString string) (uuid.UUID, error) {
	token, err := jwt.ParseWithClaims(tokenString, &jwt.RegisteredClaims{},
		func(t *jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}),
	)
	if err != nil || !token.Valid {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	claims, ok := token.Claims.(*jwt.RegisteredClaims)
	if !ok {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, domain.ErrInvalidCredentials
	}
	return id, nil
}
```

- [ ] **Step 5: Run, verify pass**

Run: `go test -race ./internal/service/`
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/service go.mod go.sum
git commit -m "feat: auth service with argon2id hashing and HS256 JWT"
```

---

### Task 8: Wallet Service

**Files:**
- Create: `internal/service/wallet.go`, `internal/service/cursor.go`
- Test: `internal/service/wallet_test.go`

**Interfaces:**
- Consumes: `domain.AccountRepo`, `domain.LedgerRepo` (mocks from Task 7 generation).
- Produces: `service.NewWalletService(accounts domain.AccountRepo, ledger domain.LedgerRepo) *WalletService` with:
  - `GetAccount(ctx, userID uuid.UUID) (domain.Account, error)`
  - `Deposit(ctx, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)`
  - `Withdraw(ctx, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)`
  - `Transfer(ctx, userID, toAccountID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)`
  - `ListTransactions(ctx, userID uuid.UUID, cursor string, limit int) ([]domain.Transaction, string, error)` — returns next cursor ("" when done)

- [ ] **Step 1: Write failing tests**

`internal/service/wallet_test.go`:
```go
package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func fixedAccount(userID uuid.UUID) domain.Account {
	return domain.Account{ID: uuid.New(), UserID: &userID, Currency: "IDR", Balance: 1000}
}

func accountsMockFor(a domain.Account) *AccountRepoMock {
	return &AccountRepoMock{
		GetByUserIDFunc: func(ctx context.Context, userID uuid.UUID) (domain.Account, error) {
			return a, nil
		},
	}
}

func echoLedger() *LedgerRepoMock {
	return &LedgerRepoMock{
		ExecuteFunc: func(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
			return domain.Transaction{
				ID: uuid.New(), Type: p.Type, Status: "completed",
				IdempotencyKey: p.IdempotencyKey,
				FromAccountID:  p.FromAccountID, ToAccountID: p.ToAccountID,
				Amount: p.Amount, CreatedAt: time.Now(),
			}, nil
		},
	}
}

func TestDeposit_RoutesFromSystemAccount(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(acct), ledger)

	txn, err := svc.Deposit(context.Background(), userID, 500, "k1")
	require.NoError(t, err)
	assert.Equal(t, domain.TxDeposit, txn.Type)

	call := ledger.ExecuteCalls()[0].P
	assert.Equal(t, domain.SystemAccountID, call.FromAccountID)
	assert.Equal(t, acct.ID, call.ToAccountID)
	assert.EqualValues(t, 500, call.Amount)
}

func TestWithdraw_RoutesToSystemAccount(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(acct), ledger)

	_, err := svc.Withdraw(context.Background(), userID, 300, "k2")
	require.NoError(t, err)

	call := ledger.ExecuteCalls()[0].P
	assert.Equal(t, acct.ID, call.FromAccountID)
	assert.Equal(t, domain.SystemAccountID, call.ToAccountID)
	assert.Equal(t, domain.TxWithdraw, call.Type)
}

func TestMoneyOps_RejectBadInputBeforeRepo(t *testing.T) {
	userID := uuid.New()
	ledger := echoLedger()
	svc := NewWalletService(accountsMockFor(fixedAccount(userID)), ledger)
	ctx := context.Background()

	_, err := svc.Deposit(ctx, userID, 0, "k")
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)
	_, err = svc.Deposit(ctx, userID, -5, "k")
	assert.ErrorIs(t, err, domain.ErrInvalidAmount)
	_, err = svc.Deposit(ctx, userID, 5, "")
	assert.Error(t, err, "empty idempotency key must be rejected")

	assert.Empty(t, ledger.ExecuteCalls())
}

func TestTransfer_ToOwnAccountRejected(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	svc := NewWalletService(accountsMockFor(acct), echoLedger())

	_, err := svc.Transfer(context.Background(), userID, acct.ID, 100, "k3")
	assert.ErrorIs(t, err, domain.ErrSameAccount)
}

func TestListTransactions_CursorRoundTrip(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	now := time.Now().UTC().Truncate(time.Microsecond)

	txns := make([]domain.Transaction, 3)
	for i := range txns {
		txns[i] = domain.Transaction{ID: uuid.New(), CreatedAt: now.Add(-time.Duration(i) * time.Minute)}
	}
	ledger := &LedgerRepoMock{
		ListByAccountFunc: func(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
			if before.IsZero() {
				return txns, nil
			}
			assert.True(t, before.Equal(txns[2].CreatedAt))
			assert.Equal(t, txns[2].ID, beforeID)
			return nil, nil
		},
	}
	svc := NewWalletService(accountsMockFor(acct), ledger)

	items, next, err := svc.ListTransactions(context.Background(), userID, "", 3)
	require.NoError(t, err)
	assert.Len(t, items, 3)
	require.NotEmpty(t, next, "full page -> next cursor")

	items, next2, err := svc.ListTransactions(context.Background(), userID, next, 3)
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Empty(t, next2, "short page -> no cursor")
}

func TestListTransactions_BadCursor(t *testing.T) {
	userID := uuid.New()
	svc := NewWalletService(accountsMockFor(fixedAccount(userID)), echoLedger())
	_, _, err := svc.ListTransactions(context.Background(), userID, "!!garbage!!", 10)
	assert.ErrorIs(t, err, domain.ErrInvalidCursor)
}

func TestListTransactions_LimitClamped(t *testing.T) {
	userID := uuid.New()
	acct := fixedAccount(userID)
	var gotLimit int32
	ledger := &LedgerRepoMock{
		ListByAccountFunc: func(ctx context.Context, accountID uuid.UUID, before time.Time, beforeID uuid.UUID, limit int32) ([]domain.Transaction, error) {
			gotLimit = limit
			return nil, nil
		},
	}
	svc := NewWalletService(accountsMockFor(acct), ledger)

	_, _, err := svc.ListTransactions(context.Background(), userID, "", 0)
	require.NoError(t, err)
	assert.EqualValues(t, 20, gotLimit, "default limit")

	_, _, err = svc.ListTransactions(context.Background(), userID, "", 9999)
	require.NoError(t, err)
	assert.EqualValues(t, 100, gotLimit, "max limit")
}
```

- [ ] **Step 2: Run, verify failure**

Run: `go test ./internal/service/`
Expected: FAIL — `undefined: NewWalletService`.

- [ ] **Step 3: Implement**

`internal/service/cursor.go`:
```go
package service

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

// Cursor format: base64url("RFC3339Nano|uuid"). Opaque to clients.
func encodeCursor(t time.Time, id uuid.UUID) string {
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(s string) (time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, domain.ErrInvalidCursor
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, uuid.Nil, domain.ErrInvalidCursor
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, domain.ErrInvalidCursor
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, domain.ErrInvalidCursor
	}
	return ts, id, nil
}
```

`internal/service/wallet.go`:
```go
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

const (
	defaultPageLimit = 20
	maxPageLimit     = 100
)

type WalletService struct {
	accounts domain.AccountRepo
	ledger   domain.LedgerRepo
}

func NewWalletService(accounts domain.AccountRepo, ledger domain.LedgerRepo) *WalletService {
	return &WalletService{accounts: accounts, ledger: ledger}
}

func (s *WalletService) GetAccount(ctx context.Context, userID uuid.UUID) (domain.Account, error) {
	return s.accounts.GetByUserID(ctx, userID)
}

func (s *WalletService) Deposit(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error) {
	acct, err := s.moneyOpAccount(ctx, userID, amount, idempotencyKey)
	if err != nil {
		return domain.Transaction{}, err
	}
	return s.ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: idempotencyKey, Type: domain.TxDeposit,
		FromAccountID: domain.SystemAccountID, ToAccountID: acct.ID, Amount: amount,
	})
}

func (s *WalletService) Withdraw(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error) {
	acct, err := s.moneyOpAccount(ctx, userID, amount, idempotencyKey)
	if err != nil {
		return domain.Transaction{}, err
	}
	return s.ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: idempotencyKey, Type: domain.TxWithdraw,
		FromAccountID: acct.ID, ToAccountID: domain.SystemAccountID, Amount: amount,
	})
}

func (s *WalletService) Transfer(ctx context.Context, userID, toAccountID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error) {
	acct, err := s.moneyOpAccount(ctx, userID, amount, idempotencyKey)
	if err != nil {
		return domain.Transaction{}, err
	}
	if acct.ID == toAccountID {
		return domain.Transaction{}, domain.ErrSameAccount
	}
	return s.ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: idempotencyKey, Type: domain.TxTransfer,
		FromAccountID: acct.ID, ToAccountID: toAccountID, Amount: amount,
	})
}

func (s *WalletService) ListTransactions(ctx context.Context, userID uuid.UUID, cursor string, limit int) ([]domain.Transaction, string, error) {
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	acct, err := s.accounts.GetByUserID(ctx, userID)
	if err != nil {
		return nil, "", err
	}

	var before time.Time
	var beforeID uuid.UUID
	if cursor != "" {
		before, beforeID, err = decodeCursor(cursor)
		if err != nil {
			return nil, "", err
		}
	}

	items, err := s.ledger.ListByAccount(ctx, acct.ID, before, beforeID, int32(limit))
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(items) == limit {
		last := items[len(items)-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// moneyOpAccount validates shared money-op input and resolves the caller's
// account.
func (s *WalletService) moneyOpAccount(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Account, error) {
	if amount <= 0 {
		return domain.Account{}, domain.ErrInvalidAmount
	}
	if idempotencyKey == "" {
		return domain.Account{}, fmt.Errorf("idempotency key is required")
	}
	return s.accounts.GetByUserID(ctx, userID)
}
```

- [ ] **Step 4: Run, verify pass**

Run: `go test -race ./internal/service/`
Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add internal/service
git commit -m "feat: wallet service with cursor pagination and money-op validation"
```

---

### Task 9: REST Foundations — problem+json, middleware

**Files:**
- Create: `internal/transport/rest/interfaces.go`, `internal/transport/rest/problem.go`, `internal/transport/rest/respond.go`, `internal/transport/rest/middleware.go`
- Test: `internal/transport/rest/middleware_test.go`, `internal/transport/rest/problem_test.go`

**Interfaces:**
- Consumes: `domain` errors; `uuid`.
- Produces (used by Tasks 10–13):
  - Consumer-defined service interfaces `AuthService`, `WalletService`, `Limiter`, `ResponseCache` + `CachedResponse{Status int; Body []byte}`
  - `writeJSON(w, status, v)`, `writeProblem(w, status, title, detail)`, `writeError(w, r, err)`
  - Middleware: `RequestID`, `Logger(l *slog.Logger)`, `Recover`, `Auth(verify func(string) (uuid.UUID, error))`, `RequireIdempotencyKey`, `RateLimit(l Limiter)`, `IdempotencyReplay(c ResponseCache)`
  - `UserIDFromContext(ctx) (uuid.UUID, bool)`, `RequestIDFromContext(ctx) string`

- [ ] **Step 1: Write interfaces file** (contracts only; moq comes in Task 10)

`internal/transport/rest/interfaces.go`:
```go
// Package rest is the HTTP edge: routing, middleware, JSON codecs, and
// RFC 7807 error mapping. It depends on service behavior through its own
// interfaces (consumer-defined), never on concrete service types.
package rest

import (
	"context"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

//go:generate go run github.com/matryer/moq@v0.5.3 -out mocks_test.go -pkg rest . AuthService WalletService

type AuthService interface {
	Register(ctx context.Context, email, password string) (domain.User, error)
	Login(ctx context.Context, email, password string) (string, error)
	VerifyToken(token string) (uuid.UUID, error)
}

type WalletService interface {
	GetAccount(ctx context.Context, userID uuid.UUID) (domain.Account, error)
	Deposit(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	Withdraw(ctx context.Context, userID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	Transfer(ctx context.Context, userID, toAccountID uuid.UUID, amount int64, idempotencyKey string) (domain.Transaction, error)
	ListTransactions(ctx context.Context, userID uuid.UUID, cursor string, limit int) ([]domain.Transaction, string, error)
}

// Limiter gates requests per key (user ID or client IP).
type Limiter interface {
	Allow(ctx context.Context, key string) (bool, error)
}

type CachedResponse struct {
	Status int
	Body   []byte
}

// ResponseCache stores successful money-op responses per idempotency key
// for fast replay. The DB unique constraint is the durable safety net.
type ResponseCache interface {
	Get(ctx context.Context, key string) (CachedResponse, bool, error)
	Set(ctx context.Context, key string, res CachedResponse) error
}
```

- [ ] **Step 2: Write failing tests**

`internal/transport/rest/problem_test.go`:
```go
package rest

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func TestWriteError_Mapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{domain.ErrInvalidCredentials, 401},
		{domain.ErrNotFound, 404},
		{domain.ErrEmailTaken, 409},
		{domain.ErrIdempotencyConflict, 409},
		{domain.ErrInsufficientBalance, 422},
		{domain.ErrInvalidAmount, 400},
		{domain.ErrSameAccount, 400},
		{domain.ErrInvalidCursor, 400},
		{errors.New("boom"), 500},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		writeError(w, r, tc.err)
		assert.Equal(t, tc.status, w.Code, tc.err.Error())
		assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
	}
}

func TestWriteError_HidesInternalDetail(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	writeError(w, r, errors.New("pq: secret table exploded"))
	assert.NotContains(t, w.Body.String(), "secret table")
}
```

`internal/transport/rest/middleware_test.go`:
```go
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

type fakeLimiter struct{ allow bool }

func (f fakeLimiter) Allow(ctx context.Context, key string) (bool, error) { return f.allow, nil }

func TestRateLimit(t *testing.T) {
	h := RateLimit(fakeLimiter{allow: false})(okHandler(t, nil))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 429, w.Code)

	h = RateLimit(fakeLimiter{allow: true})(okHandler(t, nil))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	assert.Equal(t, 200, w.Code)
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
```

- [ ] **Step 3: Run, verify failure**

Run: `go get github.com/go-chi/chi/v5@latest` then `go test ./internal/transport/rest/`
Expected: FAIL — `undefined: writeError` etc.

- [ ] **Step 4: Implement**

`internal/transport/rest/respond.go`:
```go
package rest

import (
	"encoding/json"
	"net/http"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
```

`internal/transport/rest/problem.go`:
```go
package rest

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

// problem is an RFC 7807 error body.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type: "about:blank", Title: title, Status: status, Detail: detail,
	})
}

// writeError maps domain errors to HTTP statuses. Unknown errors become an
// opaque 500 — internals never leak to clients.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeProblem(w, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
	case errors.Is(err, domain.ErrEmailTaken), errors.Is(err, domain.ErrIdempotencyConflict):
		writeProblem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, domain.ErrInsufficientBalance):
		writeProblem(w, http.StatusUnprocessableEntity, "insufficient balance", err.Error())
	case errors.Is(err, domain.ErrInvalidAmount), errors.Is(err, domain.ErrSameAccount), errors.Is(err, domain.ErrInvalidCursor):
		writeProblem(w, http.StatusBadRequest, "bad request", err.Error())
	default:
		slog.ErrorContext(r.Context(), "request failed",
			"error", err, "request_id", RequestIDFromContext(r.Context()))
		writeProblem(w, http.StatusInternalServerError, "internal server error", "")
	}
}
```

`internal/transport/rest/middleware.go`:
```go
package rest

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

type ctxKey int

const (
	ctxKeyUserID ctxKey = iota
	ctxKeyRequestID
)

func withUserID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, ctxKeyUserID, id)
}

func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(ctxKeyUserID).(uuid.UUID)
	return id, ok
}

func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(ctxKeyRequestID).(string)
	return id
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = uuid.NewString()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyRequestID, id)))
	})
}

// statusRecorder captures the response status for logging/metrics.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func Logger(l *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			l.InfoContext(r.Context(), "http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", RequestIDFromContext(r.Context()),
			)
		})
	}
}

func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.ErrorContext(r.Context(), "panic recovered",
					"panic", rec, "request_id", RequestIDFromContext(r.Context()))
				writeProblem(w, http.StatusInternalServerError, "internal server error", "")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func Auth(verify func(string) (uuid.UUID, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				writeProblem(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
				return
			}
			userID, err := verify(token)
			if err != nil {
				writeProblem(w, http.StatusUnauthorized, "unauthorized", "invalid token")
				return
			}
			next.ServeHTTP(w, r.WithContext(withUserID(r.Context(), userID)))
		})
	}
}

func RequireIdempotencyKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") == "" {
			writeProblem(w, http.StatusBadRequest, "bad request", "Idempotency-Key header is required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RateLimit(l Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.RemoteAddr
			if id, ok := UserIDFromContext(r.Context()); ok {
				key = id.String()
			}
			allowed, err := l.Allow(r.Context(), key)
			if err != nil {
				// Fail open: rate limiting is protection, not a feature
				// gate. Log and continue.
				slog.WarnContext(r.Context(), "rate limiter error", "error", err)
				allowed = true
			}
			if !allowed {
				writeProblem(w, http.StatusTooManyRequests, "too many requests", "rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// bufferingRecorder duplicates the response body so it can be cached.
type bufferingRecorder struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (r *bufferingRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *bufferingRecorder) Write(b []byte) (int, error) {
	r.body = append(r.body, b...)
	return r.ResponseWriter.Write(b)
}

// IdempotencyReplay serves cached responses for repeated idempotency keys.
// Scope the cache key by user so keys cannot collide across accounts.
func IdempotencyReplay(c ResponseCache) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID, ok := UserIDFromContext(r.Context())
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			key := userID.String() + ":" + r.Header.Get("Idempotency-Key")

			if cached, hit, err := c.Get(r.Context(), key); err == nil && hit {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Idempotent-Replay", "true")
				w.WriteHeader(cached.Status)
				_, _ = w.Write(cached.Body)
				return
			}

			rec := &bufferingRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			if rec.status < 300 {
				if err := c.Set(r.Context(), key, CachedResponse{Status: rec.status, Body: rec.body}); err != nil {
					slog.WarnContext(r.Context(), "idempotency cache set failed", "error", err)
				}
			}
		})
	}
}
```

- [ ] **Step 5: Run, verify pass**

Run: `go test -race ./internal/transport/rest/`
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/transport go.mod go.sum
git commit -m "feat: rest middleware stack and rfc7807 error mapping"
```

---

### Task 10: REST Handlers — Auth

**Files:**
- Create: `internal/transport/rest/auth_handler.go`
- Test: `internal/transport/rest/auth_handler_test.go`, generated `internal/transport/rest/mocks_test.go`

**Interfaces:**
- Consumes: `AuthService` interface (Task 9), `writeJSON`/`writeError`.
- Produces: `NewAuthHandler(auth AuthService) *AuthHandler` with `Register(w, r)`, `Login(w, r)` — wired by Task 11 router.

- [ ] **Step 1: Generate rest mocks**

Run: `go generate ./internal/transport/rest/`
Expected: `mocks_test.go` with `AuthServiceMock`, `WalletServiceMock`.

- [ ] **Step 2: Write failing tests**

`internal/transport/rest/auth_handler_test.go`:
```go
package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func TestRegister_Created(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{ID: uuid.New(), Email: email}, nil
		},
	}
	h := NewAuthHandler(auth)

	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)

	assert.Equal(t, 201, w.Code)
	assert.Contains(t, w.Body.String(), "a@b.co")
	assert.NotContains(t, w.Body.String(), "password")
}

func TestRegister_BadJSON(t *testing.T) {
	h := NewAuthHandler(&AuthServiceMock{})
	r := httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(`{nope`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 400, w.Code)
}

func TestRegister_DuplicateEmail(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{}, domain.ErrEmailTaken
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 409, w.Code)
}

func TestLogin_ReturnsToken(t *testing.T) {
	auth := &AuthServiceMock{
		LoginFunc: func(ctx context.Context, email, password string) (string, error) {
			return "tok-abc", nil
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Login(w, r)

	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"access_token":"tok-abc"`)
	assert.Contains(t, w.Body.String(), `"token_type":"Bearer"`)
}

func TestLogin_BadCredentials(t *testing.T) {
	auth := &AuthServiceMock{
		LoginFunc: func(ctx context.Context, email, password string) (string, error) {
			return "", domain.ErrInvalidCredentials
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"email":"a@b.co","password":"wrong"}`))
	w := httptest.NewRecorder()
	h.Login(w, r)
	assert.Equal(t, 401, w.Code)
}
```

- [ ] **Step 3: Run, verify failure**

Run: `go test ./internal/transport/rest/`
Expected: FAIL — `undefined: NewAuthHandler`.

- [ ] **Step 4: Implement**

`internal/transport/rest/auth_handler.go`:
```go
package rest

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

type AuthHandler struct {
	auth AuthService
}

func NewAuthHandler(auth AuthService) *AuthHandler {
	return &AuthHandler{auth: auth}
}

// decodeStrict rejects unknown fields — malformed client payloads fail
// loudly instead of silently dropping data. Returns false after writing
// the 400 response itself.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeProblem(w, http.StatusBadRequest, "bad request", "invalid JSON body")
		return false
	}
	return true
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	u, err := h.auth.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, domain.ErrEmailTaken) {
			writeError(w, r, err)
			return
		}
		// Validation errors from the service are client errors.
		writeProblem(w, http.StatusBadRequest, "bad request", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, userResponse{ID: u.ID.String(), Email: u.Email})
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	token, err := h.auth.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, tokenResponse{AccessToken: token, TokenType: "Bearer"})
}
```

- [ ] **Step 5: Run, verify pass**

Run: `go test -race ./internal/transport/rest/`
Expected: all pass.

- [ ] **Step 6: Commit**

```bash
git add internal/transport/rest
git commit -m "feat: auth register/login http handlers"
```

---

### Task 11: REST Handlers — Wallet + Router

**Files:**
- Create: `internal/transport/rest/wallet_handler.go`, `internal/transport/rest/router.go`
- Test: `internal/transport/rest/wallet_handler_test.go`, `internal/transport/rest/router_test.go`

**Interfaces:**
- Consumes: `WalletService`, middleware + interfaces (Task 9), `NewAuthHandler` (Task 10).
- Produces:
  - `NewWalletHandler(wallet WalletService) *WalletHandler` with `Me`, `Deposit`, `Withdraw`, `Transfer`, `ListTransactions`
  - `NewRouter(deps Deps) http.Handler`; `Deps{Auth AuthService; Wallet WalletService; Limiter Limiter; IdemCache ResponseCache; Logger *slog.Logger; Ready func(ctx context.Context) error}` — Task 13 adds `Registry` field, Task 15 consumes.

- [ ] **Step 1: Write failing tests**

`internal/transport/rest/wallet_handler_test.go`:
```go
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
```

`internal/transport/rest/router_test.go`:
```go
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
```

- [ ] **Step 2: Run, verify failure**

Run: `go test ./internal/transport/rest/`
Expected: FAIL — `undefined: NewWalletHandler`, `undefined: NewRouter`.

- [ ] **Step 3: Implement**

`internal/transport/rest/wallet_handler.go`:
```go
package rest

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

type WalletHandler struct {
	wallet WalletService
}

func NewWalletHandler(wallet WalletService) *WalletHandler {
	return &WalletHandler{wallet: wallet}
}

type accountResponse struct {
	AccountID string `json:"account_id"`
	Currency  string `json:"currency"`
	Balance   int64  `json:"balance"`
}

type txnResponse struct {
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	Status        string    `json:"status"`
	FromAccountID string    `json:"from_account_id"`
	ToAccountID   string    `json:"to_account_id"`
	Amount        int64     `json:"amount"`
	CreatedAt     time.Time `json:"created_at"`
}

func toTxnResponse(t domain.Transaction) txnResponse {
	return txnResponse{
		ID: t.ID.String(), Type: string(t.Type), Status: t.Status,
		FromAccountID: t.FromAccountID.String(), ToAccountID: t.ToAccountID.String(),
		Amount: t.Amount, CreatedAt: t.CreatedAt,
	}
}

// mustUserID: routes are behind Auth middleware, so a missing user ID is a
// programming error surfaced as 500, not a client error.
func mustUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := UserIDFromContext(r.Context())
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "internal server error", "")
	}
	return id, ok
}

func (h *WalletHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	acct, err := h.wallet.GetAccount(r.Context(), userID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, accountResponse{
		AccountID: acct.ID.String(), Currency: acct.Currency, Balance: acct.Balance,
	})
}

type amountRequest struct {
	Amount int64 `json:"amount"`
}

func (h *WalletHandler) Deposit(w http.ResponseWriter, r *http.Request) {
	h.moneyOp(w, r, h.wallet.Deposit)
}

func (h *WalletHandler) Withdraw(w http.ResponseWriter, r *http.Request) {
	h.moneyOp(w, r, h.wallet.Withdraw)
}

func (h *WalletHandler) moneyOp(w http.ResponseWriter, r *http.Request,
	op func(ctx context.Context, userID uuid.UUID, amount int64, key string) (domain.Transaction, error),
) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	var req amountRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	txn, err := op(r.Context(), userID, req.Amount, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTxnResponse(txn))
}

type transferRequest struct {
	ToAccountID string `json:"to_account_id"`
	Amount      int64  `json:"amount"`
}

func (h *WalletHandler) Transfer(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	var req transferRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	to, err := uuid.Parse(req.ToAccountID)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "bad request", "to_account_id must be a UUID")
		return
	}
	txn, err := h.wallet.Transfer(r.Context(), userID, to, req.Amount, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTxnResponse(txn))
}

type listResponse struct {
	Items      []txnResponse `json:"items"`
	NextCursor string        `json:"next_cursor"`
}

func (h *WalletHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "bad request", "limit must be an integer")
			return
		}
		limit = n
	}
	items, next, err := h.wallet.ListTransactions(r.Context(), userID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := listResponse{Items: make([]txnResponse, len(items)), NextCursor: next}
	for i, t := range items {
		out.Items[i] = toTxnResponse(t)
	}
	writeJSON(w, http.StatusOK, out)
}
```

Add `"context"` to the import block (used by `moneyOp`'s function parameter).

`internal/transport/rest/router.go`:
```go
package rest

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

type Deps struct {
	Auth      AuthService
	Wallet    WalletService
	Limiter   Limiter
	IdemCache ResponseCache
	Logger    *slog.Logger
	Ready     func(ctx context.Context) error
}

func NewRouter(deps Deps) http.Handler {
	authH := NewAuthHandler(deps.Auth)
	walletH := NewWalletHandler(deps.Wallet)

	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(Logger(deps.Logger))
	r.Use(Recover)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		if err := deps.Ready(req.Context()); err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "not ready", "")
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", authH.Register)
		r.Post("/auth/login", authH.Login)

		r.Group(func(r chi.Router) {
			r.Use(Auth(deps.Auth.VerifyToken))
			r.Use(RateLimit(deps.Limiter))

			r.Get("/accounts/me", walletH.Me)
			r.Get("/transactions", walletH.ListTransactions)

			r.Group(func(r chi.Router) {
				r.Use(RequireIdempotencyKey)
				r.Use(IdempotencyReplay(deps.IdemCache))

				r.Post("/deposits", walletH.Deposit)
				r.Post("/withdrawals", walletH.Withdraw)
				r.Post("/transfers", walletH.Transfer)
			})
		})
	})
	return r
}
```

- [ ] **Step 4: Run, verify pass**

Run: `go test -race ./internal/transport/rest/`
Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add internal/transport/rest
git commit -m "feat: wallet http handlers and chi router with middleware groups"
```

---

### Task 12: Redis Adapters — Rate Limiter + Idempotency Cache

**Files:**
- Create: `internal/repository/redisrepo/ratelimit.go`, `internal/repository/redisrepo/idemcache.go`
- Test: `internal/repository/redisrepo/ratelimit_test.go`, `internal/repository/redisrepo/idemcache_test.go`

**Interfaces:**
- Consumes: `rest.Limiter` and `rest.ResponseCache` contracts (structural — no import of rest needed for impl; tests assert compatibility).
- Produces: `redisrepo.NewRateLimiter(client *redis.Client, rps float64, burst int) *RateLimiter` with `Allow(ctx, key string) (bool, error)`; `redisrepo.NewIdemCache(client *redis.Client, ttl time.Duration) *IdemCache` with `Get(ctx, key string) (rest.CachedResponse, bool, error)` and `Set(ctx, key string, res rest.CachedResponse) error`.

- [ ] **Step 1: Write failing tests**

`internal/repository/redisrepo/ratelimit_test.go`:
```go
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
```

`internal/repository/redisrepo/idemcache_test.go`:
```go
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
```

- [ ] **Step 2: Run, verify failure**

Run:
```
go get github.com/redis/go-redis/v9@latest github.com/alicebob/miniredis/v2@latest
go test ./internal/repository/redisrepo/
```
Expected: FAIL — `undefined: NewRateLimiter`.

- [ ] **Step 3: Implement**

`internal/repository/redisrepo/ratelimit.go`:
```go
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
redis.call('PEXPIRE', key, 60000)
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
```

`internal/repository/redisrepo/idemcache.go`:
```go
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
```

Note: `IdemCache` imports `rest` for the `CachedResponse` type — adapter depends on consumer's contract type. Acceptable here; the alternative (duplicate struct) buys nothing.

- [ ] **Step 4: Run, verify pass**

Run: `go test -race ./internal/repository/redisrepo/`
Expected: all pass.

- [ ] **Step 5: Commit**

```bash
git add internal/repository/redisrepo go.mod go.sum
git commit -m "feat: redis token-bucket rate limiter and idempotency cache"
```

---

### Task 13: Observability — Prometheus Metrics

**Files:**
- Create: `internal/transport/rest/metrics.go`
- Modify: `internal/transport/rest/router.go` (add `Registry` to `Deps`, mount `/metrics`, use middleware)
- Test: `internal/transport/rest/metrics_test.go`

**Interfaces:**
- Consumes: router from Task 11.
- Produces: `Deps.Registry *prometheus.Registry` (nil-safe: metrics skipped when nil); `Metrics(reg prometheus.Registerer) func(http.Handler) http.Handler` recording `http_request_duration_seconds` histogram with labels `method`, `route`, `status`.

- [ ] **Step 1: Write failing test**

`internal/transport/rest/metrics_test.go`:
```go
package rest

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetrics_RecordsAndExposes(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := NewRouter(Deps{
		Auth: &AuthServiceMock{}, Wallet: &WalletServiceMock{},
		Limiter: allowAll{}, IdemCache: noopCache{},
		Logger:   slog.Default(),
		Ready:    func(ctx context.Context) error { return nil },
		Registry: reg,
	})

	// Generate one request, then scrape.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	require.Equal(t, 200, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, 200, w.Code)
	body := w.Body.String()
	assert.True(t, strings.Contains(body, "http_request_duration_seconds"),
		"histogram must be exposed, got:\n%s", body)
}
```

- [ ] **Step 2: Run, verify failure**

Run: `go get github.com/prometheus/client_golang@latest` then `go test ./internal/transport/rest/`
Expected: FAIL — `unknown field Registry in struct literal`.

- [ ] **Step 3: Implement**

`internal/transport/rest/metrics.go`:
```go
package rest

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics records a duration histogram per method/route/status. Route is
// the chi pattern (e.g. /api/v1/deposits), never the raw path — raw paths
// with IDs would explode label cardinality.
func Metrics(reg prometheus.Registerer) func(http.Handler) http.Handler {
	histogram := promauto.With(reg).NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "route", "status"})

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			route := chi.RouteContext(r.Context()).RoutePattern()
			if route == "" {
				route = "unmatched"
			}
			histogram.WithLabelValues(r.Method, route, http.StatusText(rec.status)).
				Observe(time.Since(start).Seconds())
		})
	}
}
```

Modify `internal/transport/rest/router.go` — add to `Deps`:
```go
	Registry *prometheus.Registry // nil disables metrics
```
Add imports `"github.com/prometheus/client_golang/prometheus"` and `"github.com/prometheus/client_golang/prometheus/promhttp"`. In `NewRouter`, after `r.Use(Recover)`:
```go
	if deps.Registry != nil {
		r.Use(Metrics(deps.Registry))
		r.Handle("/metrics", promhttp.HandlerFor(deps.Registry, promhttp.HandlerOpts{}))
	}
```

- [ ] **Step 4: Run, verify pass**

Run: `go test -race ./internal/transport/rest/`
Expected: all pass (existing router tests still green — they pass nil Registry).

- [ ] **Step 5: Commit**

```bash
git add internal/transport/rest go.mod go.sum
git commit -m "feat: prometheus request metrics and /metrics endpoint"
```

---

### Task 14: gRPC Transport

**Files:**
- Create: `proto/wallet/v1/wallet.proto`, `buf.yaml`, `buf.gen.yaml`, `internal/transport/rpc/server.go`
- Generated: `gen/wallet/v1/*.pb.go` (committed)
- Test: `internal/transport/rpc/server_test.go`, generated `internal/transport/rpc/mocks_test.go`

**Interfaces:**
- Consumes: `domain.TransferParams`, `domain.Account`, domain errors.
- Produces: `rpc.NewServer(accounts rpc.Accounts, ledger rpc.Ledger) *Server` implementing `walletv1.WalletServiceServer`; consumer interfaces `Accounts{GetByID(ctx, uuid.UUID) (domain.Account, error)}` and `Ledger{Execute(ctx, domain.TransferParams) (domain.Transaction, error)}` — satisfied by `postgres.AccountRepo` / `postgres.LedgerRepo` (wired in Task 15).

- [ ] **Step 1: Write proto + buf config**

`buf.yaml`:
```yaml
version: v2
modules:
  - path: proto
lint:
  use:
    - STANDARD
breaking:
  use:
    - FILE
```

`buf.gen.yaml`:
```yaml
version: v2
plugins:
  - remote: buf.build/protocolbuffers/go
    out: gen
    opt: paths=source_relative
  - remote: buf.build/grpc/go
    out: gen
    opt: paths=source_relative
```

`proto/wallet/v1/wallet.proto`:
```proto
syntax = "proto3";

package wallet.v1;

option go_package = "github.com/rizkysafdila/wallet-go/gen/wallet/v1;walletv1";

// WalletService is the internal (trusted, no auth) API for other services.
service WalletService {
  rpc GetBalance(GetBalanceRequest) returns (GetBalanceResponse);
  rpc Transfer(TransferRequest) returns (TransferResponse);
}

message GetBalanceRequest {
  string account_id = 1;
}

message GetBalanceResponse {
  int64 balance = 1;
  string currency = 2;
}

message TransferRequest {
  string idempotency_key = 1;
  string from_account_id = 2;
  string to_account_id = 3;
  int64 amount = 4;
}

message TransferResponse {
  string transaction_id = 1;
  string status = 2;
}
```

- [ ] **Step 2: Generate**

Run:
```
go run github.com/bufbuild/buf/cmd/buf@latest generate
go get google.golang.org/grpc@latest google.golang.org/protobuf@latest
go build ./...
```
Expected: `gen/wallet/v1/wallet.pb.go` and `wallet_grpc.pb.go` exist; build exit 0. (buf remote plugins need network access.)

- [ ] **Step 3: Write failing tests**

`internal/transport/rpc/server_test.go`:
```go
package rpc

import (
	"context"
	"net"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	walletv1 "github.com/rizkysafdila/wallet-go/gen/wallet/v1"
	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func dialServer(t *testing.T, srv *Server) walletv1.WalletServiceClient {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	g := grpc.NewServer()
	walletv1.RegisterWalletServiceServer(g, srv)
	go func() { _ = g.Serve(lis) }()
	t.Cleanup(g.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return walletv1.NewWalletServiceClient(conn)
}

func TestGetBalance(t *testing.T) {
	id := uuid.New()
	accounts := &AccountsMock{
		GetByIDFunc: func(ctx context.Context, got uuid.UUID) (domain.Account, error) {
			assert.Equal(t, id, got)
			return domain.Account{ID: got, Currency: "IDR", Balance: 4200}, nil
		},
	}
	client := dialServer(t, NewServer(accounts, &LedgerMock{}))

	res, err := client.GetBalance(context.Background(), &walletv1.GetBalanceRequest{AccountId: id.String()})
	require.NoError(t, err)
	assert.EqualValues(t, 4200, res.Balance)
	assert.Equal(t, "IDR", res.Currency)
}

func TestGetBalance_BadID(t *testing.T) {
	client := dialServer(t, NewServer(&AccountsMock{}, &LedgerMock{}))
	_, err := client.GetBalance(context.Background(), &walletv1.GetBalanceRequest{AccountId: "nope"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestGetBalance_NotFound(t *testing.T) {
	accounts := &AccountsMock{
		GetByIDFunc: func(ctx context.Context, got uuid.UUID) (domain.Account, error) {
			return domain.Account{}, domain.ErrNotFound
		},
	}
	client := dialServer(t, NewServer(accounts, &LedgerMock{}))
	_, err := client.GetBalance(context.Background(), &walletv1.GetBalanceRequest{AccountId: uuid.NewString()})
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestTransfer_Success(t *testing.T) {
	txnID := uuid.New()
	ledger := &LedgerMock{
		ExecuteFunc: func(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
			assert.Equal(t, domain.TxTransfer, p.Type)
			assert.EqualValues(t, 100, p.Amount)
			return domain.Transaction{ID: txnID, Status: "completed"}, nil
		},
	}
	client := dialServer(t, NewServer(&AccountsMock{}, ledger))

	res, err := client.Transfer(context.Background(), &walletv1.TransferRequest{
		IdempotencyKey: "grpc-k1",
		FromAccountId:  uuid.NewString(),
		ToAccountId:    uuid.NewString(),
		Amount:         100,
	})
	require.NoError(t, err)
	assert.Equal(t, txnID.String(), res.TransactionId)
}

func TestTransfer_DomainErrorsMapToCodes(t *testing.T) {
	cases := []struct {
		err  error
		code codes.Code
	}{
		{domain.ErrInsufficientBalance, codes.FailedPrecondition},
		{domain.ErrIdempotencyConflict, codes.AlreadyExists},
		{domain.ErrNotFound, codes.NotFound},
		{domain.ErrInvalidAmount, codes.InvalidArgument},
		{domain.ErrSameAccount, codes.InvalidArgument},
	}
	for _, tc := range cases {
		ledger := &LedgerMock{
			ExecuteFunc: func(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
				return domain.Transaction{}, tc.err
			},
		}
		client := dialServer(t, NewServer(&AccountsMock{}, ledger))
		_, err := client.Transfer(context.Background(), &walletv1.TransferRequest{
			IdempotencyKey: "k", FromAccountId: uuid.NewString(),
			ToAccountId: uuid.NewString(), Amount: 1,
		})
		assert.Equal(t, tc.code, status.Code(err), tc.err.Error())
	}
}
```

- [ ] **Step 4: Run, verify failure**

Run: `go test ./internal/transport/rpc/`
Expected: FAIL — `undefined: NewServer` (and missing mocks).

- [ ] **Step 5: Implement**

`internal/transport/rpc/server.go`:
```go
// Package rpc is the internal gRPC edge. No auth: it is meant for trusted
// service-to-service traffic on a non-public port.
package rpc

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	walletv1 "github.com/rizkysafdila/wallet-go/gen/wallet/v1"
	"github.com/rizkysafdila/wallet-go/internal/domain"
)

//go:generate go run github.com/matryer/moq@v0.5.3 -out mocks_test.go -pkg rpc . Accounts Ledger

type Accounts interface {
	GetByID(ctx context.Context, id uuid.UUID) (domain.Account, error)
}

type Ledger interface {
	Execute(ctx context.Context, p domain.TransferParams) (domain.Transaction, error)
}

type Server struct {
	walletv1.UnimplementedWalletServiceServer
	accounts Accounts
	ledger   Ledger
}

func NewServer(accounts Accounts, ledger Ledger) *Server {
	return &Server{accounts: accounts, ledger: ledger}
}

func (s *Server) GetBalance(ctx context.Context, req *walletv1.GetBalanceRequest) (*walletv1.GetBalanceResponse, error) {
	id, err := uuid.Parse(req.GetAccountId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "account_id must be a UUID")
	}
	acct, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return nil, toStatus(err)
	}
	return &walletv1.GetBalanceResponse{Balance: acct.Balance, Currency: acct.Currency}, nil
}

func (s *Server) Transfer(ctx context.Context, req *walletv1.TransferRequest) (*walletv1.TransferResponse, error) {
	from, err := uuid.Parse(req.GetFromAccountId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "from_account_id must be a UUID")
	}
	to, err := uuid.Parse(req.GetToAccountId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "to_account_id must be a UUID")
	}
	if req.GetIdempotencyKey() == "" {
		return nil, status.Error(codes.InvalidArgument, "idempotency_key is required")
	}
	txn, err := s.ledger.Execute(ctx, domain.TransferParams{
		IdempotencyKey: req.GetIdempotencyKey(),
		Type:           domain.TxTransfer,
		FromAccountID:  from,
		ToAccountID:    to,
		Amount:         req.GetAmount(),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	return &walletv1.TransferResponse{TransactionId: txn.ID.String(), Status: txn.Status}, nil
}

// toStatus maps domain errors to canonical gRPC codes.
func toStatus(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, domain.ErrInsufficientBalance):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, domain.ErrIdempotencyConflict):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, domain.ErrInvalidAmount), errors.Is(err, domain.ErrSameAccount):
		return status.Error(codes.InvalidArgument, err.Error())
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
```

Generate mocks: `go generate ./internal/transport/rpc/`

- [ ] **Step 6: Run, verify pass**

Run: `go test -race ./internal/transport/rpc/`
Expected: all pass.

- [ ] **Step 7: Commit**

```bash
git add proto buf.yaml buf.gen.yaml gen internal/transport/rpc go.mod go.sum
git commit -m "feat: internal grpc wallet service with domain error mapping"
```

---

### Task 15: Composition Root, Graceful Shutdown, Dockerfile, README

**Files:**
- Create: `cmd/server/main.go`, `Dockerfile`, `README.md`

**Interfaces:**
- Consumes: everything. This is the only file that knows concrete types on both sides.

- [ ] **Step 1: Write main**

`cmd/server/main.go`:
```go
// Command server wires the wallet service together and runs the HTTP and
// gRPC servers until SIGINT/SIGTERM, then drains connections gracefully.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"

	walletv1 "github.com/rizkysafdila/wallet-go/gen/wallet/v1"
	"github.com/rizkysafdila/wallet-go/internal/config"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
	"github.com/rizkysafdila/wallet-go/internal/repository/redisrepo"
	"github.com/rizkysafdila/wallet-go/internal/service"
	"github.com/rizkysafdila/wallet-go/internal/transport/rest"
	"github.com/rizkysafdila/wallet-go/internal/transport/rpc"
)

const shutdownTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if err := postgres.Migrate(cfg.DatabaseURL); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	logger.Info("migrations applied")

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping postgres: %w", err)
	}

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}

	// Repositories.
	userRepo := postgres.NewUserRepo(pool)
	accountRepo := postgres.NewAccountRepo(pool)
	ledgerRepo := postgres.NewLedgerRepo(pool)

	// Services.
	authSvc := service.NewAuthService(userRepo, []byte(cfg.JWTSecret), cfg.JWTTTL)
	walletSvc := service.NewWalletService(accountRepo, ledgerRepo)

	// Observability.
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	// HTTP.
	router := rest.NewRouter(rest.Deps{
		Auth:      authSvc,
		Wallet:    walletSvc,
		Limiter:   redisrepo.NewRateLimiter(rdb, cfg.RateLimitRPS, cfg.RateLimitBurst),
		IdemCache: redisrepo.NewIdemCache(rdb, 24*time.Hour),
		Logger:    logger,
		Registry:  registry,
		Ready: func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			if err := pool.Ping(ctx); err != nil {
				return fmt.Errorf("postgres: %w", err)
			}
			if err := rdb.Ping(ctx).Err(); err != nil {
				return fmt.Errorf("redis: %w", err)
			}
			return nil
		},
	})
	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// gRPC.
	grpcSrv := grpc.NewServer()
	walletv1.RegisterWalletServiceServer(grpcSrv, rpc.NewServer(accountRepo, ledgerRepo))

	g, gctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		logger.Info("http listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	})

	g.Go(func() error {
		lis, err := net.Listen("tcp", cfg.GRPCAddr)
		if err != nil {
			return fmt.Errorf("grpc listen: %w", err)
		}
		logger.Info("grpc listening", "addr", cfg.GRPCAddr)
		if err := grpcSrv.Serve(lis); err != nil {
			return fmt.Errorf("grpc server: %w", err)
		}
		return nil
	})

	g.Go(func() error {
		<-gctx.Done()
		logger.Info("shutting down")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			logger.Warn("http shutdown", "error", err)
		}

		done := make(chan struct{})
		go func() {
			grpcSrv.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-shutdownCtx.Done():
			grpcSrv.Stop()
		}
		return nil
	})

	return g.Wait()
}
```

- [ ] **Step 2: Build + get deps**

Run: `go get golang.org/x/sync@latest` then `go build ./...` and `go vet ./...`
Expected: exit 0.

- [ ] **Step 3: Write Dockerfile**

`Dockerfile`:
```dockerfile
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /bin/server /server
EXPOSE 8080 9090
ENTRYPOINT ["/server"]
```

- [ ] **Step 4: Write README**

`README.md`:
```markdown
# wallet-go

Learning project: a wallet/ledger service written with production-grade Go
practices. Double-entry ledger on Postgres, JWT auth, REST + internal gRPC,
Redis rate limiting and idempotency caching, structured logs, Prometheus
metrics, graceful shutdown, unit + integration tests.

## Quickstart

```
docker compose up -d          # postgres + redis
copy .env.example .env        # then edit JWT_SECRET
go run ./cmd/server           # migrations auto-apply
```

## Try it

```
curl -s -X POST localhost:8080/api/v1/auth/register -d '{"email":"a@b.co","password":"secretpw1"}'
TOKEN=$(curl -s -X POST localhost:8080/api/v1/auth/login -d '{"email":"a@b.co","password":"secretpw1"}' | jq -r .access_token)
curl -s -X POST localhost:8080/api/v1/deposits -H "Authorization: Bearer $TOKEN" -H "Idempotency-Key: dep-1" -d '{"amount":100000}'
curl -s localhost:8080/api/v1/accounts/me -H "Authorization: Bearer $TOKEN"
```

## Commands

| Command | What |
|---|---|
| `make test` | unit tests, race detector, coverage |
| `make test-integration` | testcontainers suite (needs Docker) |
| `make lint` | golangci-lint |
| `make sqlc` / `make proto` | regenerate DB / gRPC code |

## Design

See `docs/superpowers/specs/2026-07-10-wallet-ledger-design.md`.
Key invariants: money is int64 minor units; every transaction writes two
ledger entries summing to zero (enforced by a deferred DB trigger); account
rows lock in ID order; the `Idempotency-Key` header makes money endpoints
safe to retry.
```

- [ ] **Step 5: Smoke test end-to-end** (Docker Desktop running)

Run:
```
docker compose up -d
$env:DATABASE_URL='postgres://wallet:wallet@localhost:5432/wallet?sslmode=disable'
$env:JWT_SECRET='0123456789abcdef0123456789abcdef'
go run ./cmd/server
```
Expected log lines: `migrations applied`, `http listening`, `grpc listening`.
In second terminal, run the README curl flow; expect 201/200 responses. Ctrl+C the server; expect `shutting down` and clean exit.

- [ ] **Step 6: Full suite**

Run: `go test -race -cover ./...` and `go test -race -count=1 -tags integration ./internal/repository/postgres/`
Expected: all green.

- [ ] **Step 7: Commit**

```bash
git add cmd Dockerfile README.md go.mod go.sum
git commit -m "feat: composition root with graceful shutdown, dockerfile, readme"
```

---

### Task 16: Concurrency Invariant Test

**Files:**
- Test: `internal/repository/postgres/concurrency_test.go`

**Interfaces:**
- Consumes: harness (`testPool`, `resetDB`), `LedgerRepo`, seed helpers from Task 6 tests.

- [ ] **Step 1: Write the test**

`internal/repository/postgres/concurrency_test.go`:
```go
//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

// TestIntegration_ConcurrentTransfers hammers two accounts with opposing
// transfers from 50 goroutines. Invariants that must survive:
//  1. total money is conserved,
//  2. no user balance goes negative,
//  3. the cached balance column equals SUM(ledger_entries) per account.
func TestIntegration_ConcurrentTransfers(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	ledger := postgres.NewLedgerRepo(testPool)

	a := seedUserAccount(t, "conc-a@x.co")
	b := seedUserAccount(t, "conc-b@x.co")
	const seed = int64(1_000_000)
	deposit(t, ledger, a.ID, seed, "seed-a")
	deposit(t, ledger, b.ID, seed, "seed-b")

	const workers = 50
	const amount = int64(1000)
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			from, to := a.ID, b.ID
			if i%2 == 0 {
				from, to = b.ID, a.ID
			}
			_, err := ledger.Execute(ctx, domain.TransferParams{
				IdempotencyKey: fmt.Sprintf("conc-%d", i),
				Type:           domain.TxTransfer,
				FromAccountID:  from, ToAccountID: to, Amount: amount,
			})
			// ErrInsufficientBalance is a legal outcome under contention;
			// anything else is a bug.
			if err != nil && !errors.Is(err, domain.ErrInsufficientBalance) {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("unexpected transfer error: %v", err)
	}

	accounts := postgres.NewAccountRepo(testPool)
	ga, err := accounts.GetByID(ctx, a.ID)
	require.NoError(t, err)
	gb, err := accounts.GetByID(ctx, b.ID)
	require.NoError(t, err)

	// 1. Conservation: user money total unchanged.
	assert.Equal(t, 2*seed, ga.Balance+gb.Balance, "money must be conserved")

	// 2. No negative user balances.
	assert.GreaterOrEqual(t, ga.Balance, int64(0))
	assert.GreaterOrEqual(t, gb.Balance, int64(0))

	// 3. Cached balance == ledger truth, for every account incl. system.
	for _, id := range []uuid.UUID{a.ID, b.ID, domain.SystemAccountID} {
		var cached, ledgerSum int64
		err := testPool.QueryRow(ctx,
			`SELECT balance, (SELECT COALESCE(SUM(amount),0) FROM ledger_entries WHERE account_id = $1)
			 FROM accounts WHERE id = $1`, id).Scan(&cached, &ledgerSum)
		require.NoError(t, err)
		assert.Equal(t, ledgerSum, cached, "account %s: cache drifted from ledger", id)
	}

	// 4. Ledger globally balanced: all entries sum to zero.
	var total int64
	require.NoError(t, testPool.QueryRow(ctx,
		`SELECT COALESCE(SUM(amount),0) FROM ledger_entries`).Scan(&total))
	assert.EqualValues(t, 0, total)
}
```

- [ ] **Step 2: Run (race detector on)**

Run: `go test -race -count=1 -tags integration -run ConcurrentTransfers ./internal/repository/postgres/ -v`
Expected: PASS in a few seconds. If it deadlocks or money leaks, the locking order in `LedgerRepo.Execute` is broken — fix the implementation, not the test.

- [ ] **Step 3: Run everything one last time**

Run:
```
go test -race -cover ./...
go test -race -count=1 -tags integration ./internal/repository/postgres/
go vet ./...
```
Expected: all green.

- [ ] **Step 4: Commit**

```bash
git add internal/repository/postgres
git commit -m "test: concurrent transfer invariant suite"
```

---

## Execution Notes

- Task order is dependency order; don't reorder past a "Produces/Consumes" edge.
- Generated code (`sqlcgen/`, `gen/`, `mocks_test.go`) is committed, never hand-edited. Regenerate via `make sqlc` / `make proto` / `go generate ./...`.
- If sqlc-generated field names differ from the plan's snippets (nullable types, param naming), adapt call sites to the generated code and note it in the commit message.
- `golangci-lint run` before the final commit if the binary is installed; fix findings, don't suppress without a reason comment.


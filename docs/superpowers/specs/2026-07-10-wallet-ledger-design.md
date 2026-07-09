# Design: wallet-go — Wallet/Ledger Service

**Date:** 2026-07-10
**Status:** Approved
**Purpose:** Learning project demonstrating expert-level Go best practices via a realistic, correctness-critical domain.

## Goals

- Teach production-grade Go: layered architecture, DI via constructors, consumer-defined interfaces, context propagation, graceful shutdown, structured logging, metrics, error wrapping, idiomatic testing.
- Domain chosen for depth: money movement forces DB transactions, row locking, idempotency, and concurrency safety.

## Non-Goals

- Multi-currency, cross-currency FX.
- CI pipeline, load testing (deferred; may be added later).
- Horizontal scaling concerns (single instance assumed).

## Domain Model

| Table | Purpose |
|---|---|
| `users` | id (UUID), email (unique), argon2id password hash, timestamps |
| `accounts` | one wallet per user; currency fixed `IDR`; cached `balance` column (materialized, not source of truth) |
| `transactions` | id (UUID), type (`deposit` / `withdraw` / `transfer`), status, `idempotency_key` (unique), timestamps |
| `ledger_entries` | double-entry rows; each transaction writes exactly 2 (debit + credit); amount in **int64 minor units** |

Rules:

- **No floats for money.** All amounts `int64` minor units (IDR smallest unit).
- **Double-entry invariant:** entries per transaction sum to zero. Enforced by DB constraint and asserted in tests.
- **Balance source of truth** = `SUM(ledger_entries.amount)` per account. Cached `accounts.balance` updated inside the same DB transaction for fast reads; a consistency check compares the two in tests.
- **System account** is the counterparty for deposits and withdrawals, keeping every movement double-entry.

## Correctness Mechanics

- Transfer executes in a single Postgres transaction:
  1. `SELECT ... FOR UPDATE` on both account rows, **ordered by account ID** (deadlock prevention).
  2. Insufficient-balance check inside the lock.
  3. Insert transaction + 2 ledger entries, update cached balances.
- `Idempotency-Key` header **required** on all money endpoints (`/deposits`, `/withdrawals`, `/transfers`). Replay with the same key returns the originally stored response; never double-spends. Fast path via Redis response cache; durable dedup via unique column.
- Concurrency test: ~50 goroutines hammer the same account concurrently; invariants must hold; suite runs with `-race`.

## API Surface

### REST (chi, prefix `/api/v1`)

| Endpoint | Auth | Notes |
|---|---|---|
| `POST /auth/register` | — | argon2id hashing |
| `POST /auth/login` | — | returns JWT access token |
| `GET /accounts/me` | JWT | balance + account info |
| `POST /deposits` | JWT | Idempotency-Key required |
| `POST /withdrawals` | JWT | Idempotency-Key required |
| `POST /transfers` | JWT | Idempotency-Key required |
| `GET /transactions?cursor=&limit=` | JWT | cursor pagination |
| `GET /healthz`, `GET /readyz` | — | liveness / readiness |
| `GET /metrics` | — | Prometheus |

### gRPC (separate port, internal)

`WalletService`: `GetBalance`, `Transfer`. Protobuf sources in `proto/`, codegen via `buf`. REST and gRPC share the same service layer — transport-agnostic core.

## Architecture

Clean-ish layered, package-per-layer. Interfaces defined by the consumer; dependency injection via constructors; no DI framework.

```
wallet-go/
  cmd/server/main.go        # composition root, graceful shutdown
  internal/
    domain/                 # entities, sentinel errors, interfaces
    service/                # business logic (transfer, auth, account)
    repository/postgres/    # pgx + sqlc implementations
    transport/
      http/                 # chi handlers, middleware (JWT, request-ID, rate limit)
      grpc/                 # gRPC server
    config/                 # env → validated struct
    pkg/                    # small shared utils
  proto/                    # protobuf definitions
  migrations/               # golang-migrate SQL files
  docker-compose.yml        # postgres, redis
  Dockerfile                # multi-stage, distroless
  Makefile                  # run, test, lint, migrate, proto, sqlc
  .air.toml                 # dev hot reload
```

## Tech Stack

| Concern | Choice |
|---|---|
| Router | `chi` (stdlib-compatible) |
| DB | Postgres via `pgx/v5` + `sqlc` (generated type-safe queries) |
| Migrations | `golang-migrate` |
| Cache / rate limit | Redis — token-bucket rate limiting middleware + idempotency response cache |
| Logging | `log/slog`, JSON handler, request-ID correlation |
| Metrics | `prometheus/client_golang` |
| Auth | JWT (HS256), argon2id password hashing |
| Config | env vars → validated struct; `.env.example` committed |
| gRPC | `google.golang.org/grpc`, codegen via `buf` |

## Error Handling

- Sentinel domain errors: `ErrInsufficientBalance`, `ErrAccountNotFound`, `ErrDuplicateIdempotencyKey`, etc.
- Wrapped with `%w` through layers; checked with `errors.Is` / `errors.As`.
- HTTP transport maps domain errors to status codes and RFC 7807 `application/problem+json` bodies.
- gRPC transport maps to canonical status codes.

## Graceful Shutdown

Signal-aware context (`signal.NotifyContext`); `http.Server.Shutdown` and `grpc.GracefulStop` with timeout; DB/Redis pools closed last.

## Testing Strategy

| Layer | Approach |
|---|---|
| Service (unit) | Table-driven tests; dependencies mocked via consumer-defined interfaces + `moq` |
| Repository (integration) | `testcontainers-go` spins real Postgres + Redis |
| HTTP handlers | `httptest`, including JWT middleware paths |
| Concurrency | Parallel-transfer invariant test under `-race` |
| Gate | `make test` runs `go test -race -cover ./...` |

## Tooling

- `Makefile`: `run`, `test`, `lint`, `migrate-up`, `migrate-down`, `proto`, `sqlc`.
- `golangci-lint` strict config.
- Multi-stage `Dockerfile` (distroless final image).
- `docker-compose.yml` for Postgres + Redis.
- `.air.toml` hot reload for development.

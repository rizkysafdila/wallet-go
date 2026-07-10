# wallet-go

Learning project: a wallet/ledger service written with production-grade Go
practices. Double-entry ledger on Postgres, JWT auth, REST + internal gRPC,
Redis rate limiting and idempotency caching, structured logs, Prometheus
metrics, graceful shutdown, unit + integration tests.

## Quickstart

```
docker compose up -d          # postgres + redis
export DATABASE_URL='postgres://wallet:wallet@localhost:5432/wallet?sslmode=disable'
export JWT_SECRET='change-me-to-a-random-string-32-bytes-min!!'
go run ./cmd/server           # migrations auto-apply
```

The server reads plain environment variables — nothing loads a `.env`
file automatically. `.env.example` documents every variable and its
default; only `DATABASE_URL` and `JWT_SECRET` are required.

## Local development without Docker

If Docker isn't available, point the service at any local PostgreSQL
instance (17.x recommended) and a local Redis instance instead of
`docker compose`. Example using a Laragon-managed PostgreSQL 17.5 at
`127.0.0.1:5432`:

```
$env:DATABASE_URL='postgres://postgres@127.0.0.1:5432/wallet?sslmode=disable'
$env:JWT_SECRET='0123456789abcdef0123456789abcdef'
go run ./cmd/server
```

Adjust the DSN's username, password, host, and port to match your local
Postgres setup — any reachable Postgres 17+ instance works, this is just
an example.

For the integration test suite, point `TEST_DATABASE_URL` at a scratch
database (any local Postgres works; example below uses the same Laragon
instance) and run with the `integration` build tag:

```
$env:TEST_DATABASE_URL='postgres://asusl@127.0.0.1:5432/wallet_test?sslmode=disable'
go test -tags integration ./...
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

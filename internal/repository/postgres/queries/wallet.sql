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

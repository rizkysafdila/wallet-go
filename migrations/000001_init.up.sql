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
CREATE INDEX idx_ledger_entries_tx ON ledger_entries (transaction_id);
CREATE INDEX idx_tx_from ON transactions (from_account_id, created_at DESC, id DESC);
CREATE INDEX idx_tx_to ON transactions (to_account_id, created_at DESC, id DESC);

-- Double-entry invariant: entries of a transaction sum to zero and exactly 2 entries per transaction.
-- Deferred so both rows insert before the check fires at COMMIT.
CREATE FUNCTION assert_transaction_balanced() RETURNS trigger AS $$
DECLARE
    entry_count integer;
    entry_sum   bigint;
BEGIN
    SELECT COUNT(*), COALESCE(SUM(amount), 0)
    INTO entry_count, entry_sum
    FROM ledger_entries WHERE transaction_id = NEW.transaction_id;

    IF entry_count <> 2 THEN
        RAISE EXCEPTION 'transaction % has % ledger entries, want exactly 2', NEW.transaction_id, entry_count;
    END IF;
    IF entry_sum <> 0 THEN
        RAISE EXCEPTION 'transaction % ledger entries sum to %, want 0', NEW.transaction_id, entry_sum;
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

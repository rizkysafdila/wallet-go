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

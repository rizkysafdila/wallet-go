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

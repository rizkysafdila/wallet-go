// Package rpc is the internal gRPC edge. No auth: it is meant for trusted
// service-to-service traffic on a non-public port.
package rpc

import (
	"context"
	"errors"
	"log/slog"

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
		return nil, toStatus(ctx, err)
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
		return nil, toStatus(ctx, err)
	}
	return &walletv1.TransferResponse{TransactionId: txn.ID.String(), Status: txn.Status}, nil
}

// toStatus maps domain errors to canonical gRPC codes. Unrecognized errors
// are logged here (the gRPC edge has no equivalent of the REST problem.go
// logging) before being reported to the client as an opaque internal error.
func toStatus(ctx context.Context, err error) error {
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
		slog.ErrorContext(ctx, "rpc request failed", "error", err)
		return status.Error(codes.Internal, "internal error")
	}
}

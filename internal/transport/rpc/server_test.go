package rpc

import (
	"context"
	"errors"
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

func TestTransfer_UnknownErrorMapsToInternalWithoutLeakingDetail(t *testing.T) {
	ledger := &LedgerMock{
		ExecuteFunc: func(ctx context.Context, p domain.TransferParams) (domain.Transaction, error) {
			return domain.Transaction{}, errors.New("boom")
		},
	}
	client := dialServer(t, NewServer(&AccountsMock{}, ledger))

	_, err := client.Transfer(context.Background(), &walletv1.TransferRequest{
		IdempotencyKey: "k", FromAccountId: uuid.NewString(),
		ToAccountId: uuid.NewString(), Amount: 1,
	})
	require.Error(t, err)
	assert.Equal(t, codes.Internal, status.Code(err))
	assert.Equal(t, "internal error", status.Convert(err).Message())
	assert.NotContains(t, err.Error(), "boom")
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

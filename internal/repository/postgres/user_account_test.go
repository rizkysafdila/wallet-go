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

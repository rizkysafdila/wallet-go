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
	assert.ErrorIs(t, err, domain.ErrInvalidEmail)

	_, err = auth.Register(context.Background(), "a@b.co", "short")
	assert.ErrorIs(t, err, domain.ErrWeakPassword)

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

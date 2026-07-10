package rest

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func TestRegister_BodyOverLimitRejectedNotPanicked(t *testing.T) {
	h := NewAuthHandler(&AuthServiceMock{})

	// Build a JSON body whose value exceeds the 1 MiB decodeStrict cap.
	huge := strings.Repeat("a", 2<<20)
	body := `{"email":"a@b.co","password":"` + huge + `"}`

	r := httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(body))
	w := httptest.NewRecorder()

	require.NotPanics(t, func() { h.Register(w, r) })
	assert.Equal(t, 400, w.Code)
}

func TestRegister_Created(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{ID: uuid.New(), Email: email}, nil
		},
	}
	h := NewAuthHandler(auth)

	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)

	assert.Equal(t, 201, w.Code)
	assert.Contains(t, w.Body.String(), "a@b.co")
	assert.NotContains(t, w.Body.String(), "password")
}

func TestRegister_BadJSON(t *testing.T) {
	h := NewAuthHandler(&AuthServiceMock{})
	r := httptest.NewRequest("POST", "/api/v1/auth/register", strings.NewReader(`{nope`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 400, w.Code)
}

func TestRegister_DuplicateEmail(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{}, domain.ErrEmailTaken
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 409, w.Code)
}

func TestRegister_ValidationError(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{}, domain.ErrWeakPassword
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"short"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 400, w.Code)
}

func TestRegister_InternalErrorHidesDetail(t *testing.T) {
	auth := &AuthServiceMock{
		RegisterFunc: func(ctx context.Context, email, password string) (domain.User, error) {
			return domain.User{}, errors.New("db down")
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/register",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Register(w, r)
	assert.Equal(t, 500, w.Code)
	assert.NotContains(t, w.Body.String(), "db down")
}

func TestLogin_ReturnsToken(t *testing.T) {
	auth := &AuthServiceMock{
		LoginFunc: func(ctx context.Context, email, password string) (string, error) {
			return "tok-abc", nil
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"email":"a@b.co","password":"secretpw1"}`))
	w := httptest.NewRecorder()
	h.Login(w, r)

	require.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"access_token":"tok-abc"`)
	assert.Contains(t, w.Body.String(), `"token_type":"Bearer"`)
}

func TestLogin_BadCredentials(t *testing.T) {
	auth := &AuthServiceMock{
		LoginFunc: func(ctx context.Context, email, password string) (string, error) {
			return "", domain.ErrInvalidCredentials
		},
	}
	h := NewAuthHandler(auth)
	r := httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"email":"a@b.co","password":"wrong"}`))
	w := httptest.NewRecorder()
	h.Login(w, r)
	assert.Equal(t, 401, w.Code)
}

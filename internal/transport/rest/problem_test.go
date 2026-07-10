package rest

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

func TestWriteError_Mapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
	}{
		{domain.ErrInvalidCredentials, 401},
		{domain.ErrNotFound, 404},
		{domain.ErrEmailTaken, 409},
		{domain.ErrIdempotencyConflict, 409},
		{domain.ErrInsufficientBalance, 422},
		{domain.ErrInvalidAmount, 400},
		{domain.ErrSameAccount, 400},
		{domain.ErrInvalidCursor, 400},
		{domain.ErrMissingIdempotencyKey, 400},
		{domain.ErrInvalidEmail, 400},
		{domain.ErrWeakPassword, 400},
		{errors.New("boom"), 500},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		writeError(w, r, tc.err)
		assert.Equal(t, tc.status, w.Code, tc.err.Error())
		assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
	}
}

func TestWriteError_HidesInternalDetail(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	writeError(w, r, errors.New("pq: secret table exploded"))
	assert.NotContains(t, w.Body.String(), "secret table")
}

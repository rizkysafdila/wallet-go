package rest

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

// problem is an RFC 7807 error body.
type problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problem{
		Type: "about:blank", Title: title, Status: status, Detail: detail,
	})
}

// writeError maps domain errors to HTTP statuses. Unknown errors become an
// opaque 500 — internals never leak to clients.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeProblem(w, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
	case errors.Is(err, domain.ErrEmailTaken), errors.Is(err, domain.ErrIdempotencyConflict):
		writeProblem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, domain.ErrInsufficientBalance):
		writeProblem(w, http.StatusUnprocessableEntity, "insufficient balance", err.Error())
	case errors.Is(err, domain.ErrInvalidAmount), errors.Is(err, domain.ErrSameAccount), errors.Is(err, domain.ErrInvalidCursor), errors.Is(err, domain.ErrMissingIdempotencyKey), errors.Is(err, domain.ErrInvalidEmail), errors.Is(err, domain.ErrWeakPassword):
		writeProblem(w, http.StatusBadRequest, "bad request", err.Error())
	default:
		slog.ErrorContext(r.Context(), "request failed",
			"error", err, "request_id", RequestIDFromContext(r.Context()))
		writeProblem(w, http.StatusInternalServerError, "internal server error", "")
	}
}

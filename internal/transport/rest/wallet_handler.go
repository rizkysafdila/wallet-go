package rest

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/rizkysafdila/wallet-go/internal/domain"
)

type WalletHandler struct {
	wallet WalletService
}

func NewWalletHandler(wallet WalletService) *WalletHandler {
	return &WalletHandler{wallet: wallet}
}

type accountResponse struct {
	AccountID string `json:"account_id"`
	Currency  string `json:"currency"`
	Balance   int64  `json:"balance"`
}

type txnResponse struct {
	ID            string    `json:"id"`
	Type          string    `json:"type"`
	Status        string    `json:"status"`
	FromAccountID string    `json:"from_account_id"`
	ToAccountID   string    `json:"to_account_id"`
	Amount        int64     `json:"amount"`
	CreatedAt     time.Time `json:"created_at"`
}

func toTxnResponse(t domain.Transaction) txnResponse {
	return txnResponse{
		ID: t.ID.String(), Type: string(t.Type), Status: t.Status,
		FromAccountID: t.FromAccountID.String(), ToAccountID: t.ToAccountID.String(),
		Amount: t.Amount, CreatedAt: t.CreatedAt,
	}
}

// mustUserID: routes are behind Auth middleware, so a missing user ID is a
// programming error surfaced as 500, not a client error.
func mustUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := UserIDFromContext(r.Context())
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "internal server error", "")
	}
	return id, ok
}

func (h *WalletHandler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	acct, err := h.wallet.GetAccount(r.Context(), userID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, accountResponse{
		AccountID: acct.ID.String(), Currency: acct.Currency, Balance: acct.Balance,
	})
}

type amountRequest struct {
	Amount int64 `json:"amount"`
}

func (h *WalletHandler) Deposit(w http.ResponseWriter, r *http.Request) {
	h.moneyOp(w, r, h.wallet.Deposit)
}

func (h *WalletHandler) Withdraw(w http.ResponseWriter, r *http.Request) {
	h.moneyOp(w, r, h.wallet.Withdraw)
}

func (h *WalletHandler) moneyOp(w http.ResponseWriter, r *http.Request,
	op func(ctx context.Context, userID uuid.UUID, amount int64, key string) (domain.Transaction, error),
) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	var req amountRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	txn, err := op(r.Context(), userID, req.Amount, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTxnResponse(txn))
}

type transferRequest struct {
	ToAccountID string `json:"to_account_id"`
	Amount      int64  `json:"amount"`
}

func (h *WalletHandler) Transfer(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	var req transferRequest
	if !decodeStrict(w, r, &req) {
		return
	}
	to, err := uuid.Parse(req.ToAccountID)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "bad request", "to_account_id must be a UUID")
		return
	}
	txn, err := h.wallet.Transfer(r.Context(), userID, to, req.Amount, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTxnResponse(txn))
}

type listResponse struct {
	Items      []txnResponse `json:"items"`
	NextCursor string        `json:"next_cursor"`
}

func (h *WalletHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	userID, ok := mustUserID(w, r)
	if !ok {
		return
	}
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "bad request", "limit must be an integer")
			return
		}
		limit = n
	}
	items, next, err := h.wallet.ListTransactions(r.Context(), userID, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := listResponse{Items: make([]txnResponse, len(items)), NextCursor: next}
	for i, t := range items {
		out.Items[i] = toTxnResponse(t)
	}
	writeJSON(w, http.StatusOK, out)
}

package rest

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Deps struct {
	Auth      AuthService
	Wallet    WalletService
	Limiter   Limiter
	IdemCache ResponseCache
	Logger    *slog.Logger
	Ready     func(ctx context.Context) error
	Registry  *prometheus.Registry // nil disables metrics
}

func NewRouter(deps Deps) http.Handler {
	authH := NewAuthHandler(deps.Auth)
	walletH := NewWalletHandler(deps.Wallet)

	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(Logger(deps.Logger))
	r.Use(Recover)

	if deps.Registry != nil {
		r.Use(Metrics(deps.Registry))
		r.Handle("/metrics", promhttp.HandlerFor(deps.Registry, promhttp.HandlerOpts{}))
	}

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		if err := deps.Ready(req.Context()); err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "not ready", "")
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(RateLimit(deps.Limiter))

			r.Post("/auth/register", authH.Register)
			r.Post("/auth/login", authH.Login)
		})

		r.Group(func(r chi.Router) {
			r.Use(Auth(deps.Auth.VerifyToken))
			r.Use(RateLimit(deps.Limiter))

			r.Get("/accounts/me", walletH.Me)
			r.Get("/transactions", walletH.ListTransactions)

			r.Group(func(r chi.Router) {
				r.Use(RequireIdempotencyKey)
				r.Use(IdempotencyReplay(deps.IdemCache))

				r.Post("/deposits", walletH.Deposit)
				r.Post("/withdrawals", walletH.Withdraw)
				r.Post("/transfers", walletH.Transfer)
			})
		})
	})
	return r
}

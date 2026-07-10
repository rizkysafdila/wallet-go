package rest

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMetrics_RecordsAndExposes(t *testing.T) {
	reg := prometheus.NewRegistry()
	h := NewRouter(Deps{
		Auth: &AuthServiceMock{}, Wallet: &WalletServiceMock{},
		Limiter: allowAll{}, IdemCache: noopCache{},
		Logger:   slog.Default(),
		Ready:    func(ctx context.Context) error { return nil },
		Registry: reg,
	})

	// Generate one request, then scrape.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	require.Equal(t, 200, w.Code)

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	require.Equal(t, 200, w.Code)
	body := w.Body.String()
	assert.True(t, strings.Contains(body, "http_request_duration_seconds"),
		"histogram must be exposed, got:\n%s", body)
}

package rest

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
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

func TestMetrics_RecordsPanickingRequests(t *testing.T) {
	// Recover logs panics via the package-level slog default (not
	// Deps.Logger), so swap in a discard handler for the duration of this
	// test to keep the expected panic-recovery log out of test output.
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	reg := prometheus.NewRegistry()

	r := chi.NewRouter()
	// Mirror the real router's r.Use order: Recover before Metrics, so a
	// handler panic unwinds through Metrics before Recover writes the 500.
	r.Use(Recover)
	r.Use(Metrics(reg))
	r.Get("/boom", func(http.ResponseWriter, *http.Request) {
		panic("kaboom")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))
	require.Equal(t, http.StatusInternalServerError, w.Code)

	scrape := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(scrape, httptest.NewRequest("GET", "/metrics", nil))
	body := scrape.Body.String()
	assert.True(t,
		strings.Contains(body, `route="/boom"`) && strings.Contains(body, `status="500"`),
		"panicking request must be recorded with numeric status 500, got:\n%s", body)
}

func TestMetrics_BareWriteRecordsAs200(t *testing.T) {
	// Handlers that write a body without ever calling WriteHeader get
	// net/http's implicit 200 (promhttp's success path does exactly this).
	// The recorder must observe them as 200, not fall through to the
	// panic-sentinel 500.
	reg := prometheus.NewRegistry()

	r := chi.NewRouter()
	r.Use(Metrics(reg))
	r.Get("/bare", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok")) // no WriteHeader call
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/bare", nil))
	require.Equal(t, http.StatusOK, w.Code)

	scrape := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(scrape, httptest.NewRequest("GET", "/metrics", nil))
	body := scrape.Body.String()
	assert.True(t,
		strings.Contains(body, `route="/bare"`) && strings.Contains(body, `status="200"`),
		"bare-Write request must be recorded as 200, got:\n%s", body)
	assert.False(t, strings.Contains(body, `status="500"`),
		"bare-Write request must not be recorded as 500, got:\n%s", body)
}

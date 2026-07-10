package rest

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics records a duration histogram per method/route/status. Route is
// the chi pattern (e.g. /api/v1/deposits), never the raw path — raw paths
// with IDs would explode label cardinality.
func Metrics(reg prometheus.Registerer) func(http.Handler) http.Handler {
	histogram := promauto.With(reg).NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "route", "status"})

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			route := chi.RouteContext(r.Context()).RoutePattern()
			if route == "" {
				route = "unmatched"
			}
			histogram.WithLabelValues(r.Method, route, http.StatusText(rec.status)).
				Observe(time.Since(start).Seconds())
		})
	}
}

package rest

import (
	"net/http"
	"strconv"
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
			rec := &statusRecorder{ResponseWriter: w, status: 0}
			defer func() {
				// A panic unwinds through here before Recover writes its
				// 500 response, so a status of 0 means nothing was
				// written yet: record it as the 500 Recover is about to
				// send. Defers still run during panic unwind, so this
				// observation happens whether or not the handler panicked.
				status := rec.status
				if status == 0 {
					status = http.StatusInternalServerError
				}

				route := chi.RouteContext(r.Context()).RoutePattern()
				if route == "" {
					route = "unmatched"
				}
				histogram.WithLabelValues(r.Method, route, strconv.Itoa(status)).
					Observe(time.Since(start).Seconds())
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

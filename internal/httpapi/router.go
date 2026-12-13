package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/time/rate"
)

// RouterOptions configures HTTP routes and middleware.
type RouterOptions struct {
	Zone                  *time.Location
	AllowedUIDs           map[string]bool
	Logger                *slog.Logger
	CORSAllowedOrigins    string
	MaxConcurrentRequests int
}

// NewRouter registers routes on Go 1.22+ stdlib ServeMux and wraps them with middleware.
func NewRouter(h *Handler, opts RouterOptions) http.Handler {
	mux := http.NewServeMux()
	h.allowedUIDs = opts.AllowedUIDs

	mux.HandleFunc("GET /health", h.Health)
	if opts.Zone != nil {
		h.zone = opts.Zone
	}
	// Limit Firebase operations separately from expensive photo processing.
	keys := withConcurrencyLimit(8, http.HandlerFunc(h.Keys))
	mux.Handle("GET /api/v1/receipts/keys", keys)
	mux.Handle("POST /api/v1/receipts/keys", keys)
	mux.Handle("DELETE /api/v1/receipts/keys/{id}", keys)
	// Both scans share the same memory/concurrency budget.
	scan := withConcurrencyLimit(opts.MaxConcurrentRequests, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.analyze(w, r, r.URL.Path == "/api/v1/receipts/analyze-and-save")
	}))
	mux.Handle("POST /api/v1/receipts/analyze", scan)
	mux.Handle("POST /api/v1/receipts/analyze-and-save", scan)

	var root http.Handler = mux
	root = withRateLimit(rate.NewLimiter(8, 24), root)
	root = withCORS(opts.CORSAllowedOrigins, root)
	root = withLogging(opts.Logger, root)
	root = withRecovery(opts.Logger, root)
	root = withRequestID(root)
	return root
}

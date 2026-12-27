package handlers

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

type ctxLogKey struct{}

// LoggerFromCtx returns the request-scoped slog.Logger injected by RequestLogger.
// Falls back to the default logger when called outside an HTTP request context.
func LoggerFromCtx(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxLogKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// statusRecorder wraps ResponseWriter to capture the HTTP status code.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.wroteHeader {
		return
	}
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		r.ResponseWriter.WriteHeader(code)
		return
	}
	r.wroteHeader = true
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// RequestLogger is a middleware that:
//  1. Preserves X-Request-ID or generates one, and returns it to the caller
//  2. Injects a slog.Logger pre-seeded with req_id into the request context
//  3. Logs arrival of business requests and completion with status + duration
//
// Successful health and readyz probes are logged only once. Failures always log.
// All handlers call LoggerFromCtx(ctx) to get the scoped logger — no manual
// req_id string formatting needed anywhere.
func RequestLogger(next http.Handler) http.Handler {
	var healthOnce, readyzOnce sync.Once

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		isHealth := path == "/health" || path == "/v1/workflow/health"
		isReadyz := path == "/readyz" || path == "/v1/workflow/readyz"

		start := time.Now()
		rid := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if rid == "" || len(rid) > 128 || strings.ContainsAny(rid, "\r\n") {
			rid = rand.Text()
		}
		w.Header().Set("X-Request-ID", rid)

		logger := slog.With("req_id", rid, "method", r.Method, "path", path)
		ctx := context.WithValue(r.Context(), ctxLogKey{}, logger)
		if !isHealth && !isReadyz && path != "/metrics" {
			logger.InfoContext(ctx, "http request started")
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(ctx))

		if isHealth && rec.status < 400 {
			healthOnce.Do(func() {
				logger.InfoContext(ctx, "http",
					"status", rec.status,
					"note", "probe logging suppressed after first hit",
				)
			})
			return
		}
		if isReadyz && rec.status < 400 {
			readyzOnce.Do(func() {
				logger.InfoContext(ctx, "http",
					"status", rec.status,
					"note", "probe logging suppressed after first hit",
				)
			})
			return
		}

		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelError
		} else if rec.status >= 400 {
			level = slog.LevelWarn
		}
		logger.Log(ctx, level, "http",
			"status", rec.status,
			"duration", time.Since(start).Round(time.Millisecond).String(),
		)
	})
}

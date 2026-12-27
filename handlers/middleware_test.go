package handlers

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func captureRequestLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func readRequestLogs(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var logs []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log: %v", err)
		}
		logs = append(logs, entry)
	}
	return logs
}

func TestRequestLoggerLogsArrivalBeforeHandlerReturns(t *testing.T) {
	buf := captureRequestLogs(t)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
	}))
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/workflow/zto-maintenance-record", nil))
	}()
	defer func() { close(release); <-done }()
	<-entered
	logs := readRequestLogs(t, buf)
	if len(logs) != 1 || logs[0]["msg"] != "http request started" || logs[0]["req_id"] == "" {
		t.Fatalf("request arrival must be visible while handler is blocked, got %v", logs)
	}
}

func TestRequestLoggerCorrelatesCallerRequestID(t *testing.T) {
	buf := captureRequestLogs(t)
	h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		LoggerFromCtx(r.Context()).Error("vendor validation failed", "err", "HTTP 403")
		http.Error(w, "vendor unavailable", http.StatusInternalServerError)
	}))
	req := httptest.NewRequest(http.MethodPost, "/v1/workflow/zto-maintenance-record", nil)
	req.Header.Set("X-Request-ID", "8df5adbe-9fba-9440-9b4b-8e4589b532ae")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("X-Request-ID"); got != "8df5adbe-9fba-9440-9b4b-8e4589b532ae" {
		t.Errorf("response request ID = %q", got)
	}
	logs := readRequestLogs(t, buf)
	for _, entry := range logs {
		if entry["req_id"] != "8df5adbe-9fba-9440-9b4b-8e4589b532ae" {
			t.Errorf("uncorrelated log entry: %v", entry)
		}
	}
	last := logs[len(logs)-1]
	if last["status"] != float64(500) || last["level"] != "ERROR" {
		t.Errorf("missing failure status/severity: %v", last)
	}
}

func TestRequestLoggerDoesNotSuppressProbeFailures(t *testing.T) {
	for _, path := range []string{"/health", "/readyz", "/v1/workflow/health", "/v1/workflow/readyz"} {
		t.Run(path, func(t *testing.T) {
			buf := captureRequestLogs(t)
			status := http.StatusOK
			h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			for _, code := range []int{200, 200, 503, 503} {
				status = code
				h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
			}
			logs := readRequestLogs(t, buf)
			failures := 0
			for _, entry := range logs {
				if entry["status"] == float64(503) && entry["level"] == "ERROR" {
					failures++
				}
			}
			if failures != 2 {
				t.Fatalf("want both probe failures logged, got %v", logs)
			}
		})
	}
}

func TestRequestLoggerRecordsStatusActuallySent(t *testing.T) {
	for _, implicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "explicit", true: "implicit"}[implicit], func(t *testing.T) {
			buf := captureRequestLogs(t)
			h := RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if implicit {
					_, _ = w.Write([]byte("OK"))
				} else {
					w.WriteHeader(http.StatusCreated)
				}
				w.WriteHeader(http.StatusInternalServerError)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/workflow/event", nil))
			logs := readRequestLogs(t, buf)
			last := logs[len(logs)-1]
			if last["status"] != float64(rec.Code) {
				t.Fatalf("logged status %v differs from HTTP status %d", last["status"], rec.Code)
			}
		})
	}
}

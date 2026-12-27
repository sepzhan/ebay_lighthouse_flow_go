package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"

	"lighthouse-flow-go/handlers"
	"lighthouse-flow-go/rpci"
	"lighthouse-flow-go/rpci/consumer"
	"lighthouse-flow-go/rpci/drivers"
	"lighthouse-flow-go/rpci/engine"
	_ "lighthouse-flow-go/rpci/engine/actions" // register builtin actions via init()
	"lighthouse-flow-go/rpci/engine/cron"
	mv "lighthouse-flow-go/rpci/microvault"
)

var mysqlReady bool

// switchableHandler lets us serve health probes immediately, then swap in the
// full business-logic handler once MySQL is ready — without any data races.
type switchableHandler struct {
	mu sync.RWMutex
	h  http.Handler
}

func (s *switchableHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	h := s.h
	s.mu.RUnlock()
	h.ServeHTTP(w, r)
}

func (s *switchableHandler) swap(h http.Handler) {
	s.mu.Lock()
	s.h = h
	s.mu.Unlock()
}

func main() {
	// Preserve call sites when legacy log.Printf calls are bridged into slog.
	log.SetFlags(log.Lshortfile)
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{AddSource: true})))

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	log.Println("Starting lighthouse-flow-go server...")

	loadSecrets(ctx)

	// Start HTTP server immediately so liveness probes pass during MySQL connect.
	sh := &switchableHandler{}
	sh.swap(startupMux())

	addr := ":" + getenv("PORT", "8080")
	srv := &http.Server{Addr: addr, Handler: handlers.RequestLogger(sh)}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %v", err)
		}
	}()
	log.Printf("Health endpoints live on %s — waiting for MySQL...", addr)

	var db *sql.DB
	var err error
	for !mysqlReady {
		db, err = connectMySQL(ctx)
		if err != nil {
			log.Printf("Failed to connect to MySQL, retrying in 5s: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		mysqlReady = true
	}
	defer db.Close()

	log.Println("Successfully connected to MySQL database")

	server := rpci.New(db)

	rdb := connectRedis()
	drivers.RegisterZtoMaintenanceActions(db, rdb)
	drivers.RegisterLocalTaskActions(db)
	drivers.RegisterCertRenewActions(db)
	drivers.RegisterCertPortalActions()
	drivers.RegisterAnsibleActions()
	drivers.RegisterSnowActions()
	h := handlers.NewHTTPHandler(server)

	// Start the workflow engine in the background.
	eng := engine.New(server, db, engine.Config{
		Interval: 2 * time.Second,
		Workers:  10,
		QueueBuf: 50,
	})
	go eng.Run(ctx)

	// Start ZTO maintenance cron — fires CreateOrAggregateEvent for plans whose
	// plan_start_at has arrived and haven't been triggered yet.
	ztoCronInterval := parseDurationSeconds(getenv("ZTO_CRON_INTERVAL_SECONDS", "60"))
	go cron.RunZtoMaintenanceCron(ctx, server, db, ztoCronInterval)

	// Start RabbitMQ consumer — reads lh-workflow-event and calls
	// CreateOrAggregateEvent for each message (lb-cert-renewal path).
	// If RABBITMQ_URL is not set the consumer is skipped (useful for local dev
	// without a running broker).
	if rmqURL := getenv("RABBITMQ_URL", ""); rmqURL != "" {
		rmqQueue := getenv("RABBITMQ_QUEUE", "lh-workflow-event")
		c := consumer.New(rmqURL, rmqQueue, server)
		go c.Run(ctx)
		log.Printf("RabbitMQ consumer started: queue=%s", rmqQueue)
	} else {
		log.Printf("RABBITMQ_URL not set — RabbitMQ consumer disabled")
	}

	// Swap in the full handler now that MySQL and all drivers are ready.
	sh.swap(buildFullMux(h))
	log.Printf("All endpoints live on %s", addr)

	<-ctx.Done()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	srv.Shutdown(shutCtx) //nolint:errcheck
	log.Println("Server stopped.")
}

// startupMux serves only health/metrics during MySQL connect — no business routes.
func startupMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if !mysqlReady {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintln(w, "MySQL Not Ready")
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	})
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}

// buildFullMux adds all business-logic routes on top of the health routes.
func buildFullMux(h *handlers.HTTPHandler) http.Handler {
	mux := http.NewServeMux()

	// ── event ──────────────────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/event", h.EventHandler)
	mux.HandleFunc("/v1/workflow/event/", h.EventHandler)

	// ── event_template ─────────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/event-template", h.EventTemplateHandler)
	mux.HandleFunc("/v1/workflow/event-template/", h.EventTemplateHandler)

	// ── workflow ───────────────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/workflow", h.WorkflowHandler)
	mux.HandleFunc("/v1/workflow/workflow/", h.WorkflowHandler)

	// ── workflow_template ──────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/workflow-template", h.WorkflowTemplateHandler)
	mux.HandleFunc("/v1/workflow/workflow-template/", h.WorkflowTemplateHandler)

	// ── node ───────────────────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/node", h.NodeHandler)
	mux.HandleFunc("/v1/workflow/node/", h.NodeHandler)

	// ── node_operation ─────────────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/node-operation", h.NodeOperationHandler)
	mux.HandleFunc("/v1/workflow/node-operation/", h.NodeOperationHandler)

	// ── zto_maintenance_record ─────────────────────────────────────────────
	mux.HandleFunc("/v1/workflow/zto-maintenance-record", h.ZtoMaintenanceRecordHandler)
	mux.HandleFunc("/v1/workflow/zto-maintenance-record/", h.ZtoMaintenanceRecordHandler)

	// ── health, metrics & docs ─────────────────────────────────────────────
	healthHandler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	}
	readyzHandler := func(w http.ResponseWriter, r *http.Request) {
		if !mysqlReady {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintln(w, "MySQL Not Ready")
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	}
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/readyz", readyzHandler)
	mux.HandleFunc("/v1/workflow/health", healthHandler)
	mux.HandleFunc("/v1/workflow/readyz", readyzHandler)
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/swagger", swaggerHandler)

	return mux
}

// loadSecrets reads Fidelius secrets via the Microvault sidecar at startup.
// Each secret is identified by a _PATH env var (set in the ConfigMap for k8s).
// After this function returns every downstream os.Getenv("MYSQL_PASSWORD") etc.
// will return the resolved value — no driver changes required.
func loadSecrets(ctx context.Context) {
	pairs := []struct{ pathKey, valKey string }{
		{"MYSQL_PASSWORD_PATH", "MYSQL_PASSWORD"},
		{"N8N_PASSWORD_PATH", "N8N_PASSWORD"},
		{"SLACK_BOT_TOKEN_PATH", "SLACK_BOT_TOKEN"},
		{"SLACK_APP_TOKEN_PATH", "SLACK_APP_TOKEN"},
		{"SLACK_WEBHOOK_URL_PATH", "SLACK_WEBHOOK_URL"},
		{"RABBITMQ_URL_PATH", "RABBITMQ_URL"},
		{"MERAKI_API_KEY_PATH", "MERAKI_API_KEY"},
		{"MIST_API_TOKEN_PATH", "MIST_API_TOKEN"},
	}
	for _, p := range pairs {
		path := os.Getenv(p.pathKey)
		if path == "" {
			continue
		}
		val, err := mv.GetSecret(ctx, path)
		if err != nil {
			log.Fatalf("loadSecrets: %s → %s: %v", p.pathKey, path, err)
		}
		os.Setenv(p.valKey, val) //nolint:errcheck
		log.Printf("loadSecrets: resolved %s from Microvault (path=%s)", p.valKey, path)
	}
}

func connectMySQL(ctx context.Context) (*sql.DB, error) {
	user := getenv("MYSQL_USER", "root")
	// Use LookupEnv so an explicitly-set empty MYSQL_PASSWORD is respected
	// (os.Getenv cannot distinguish "unset" from "set to empty").
	password, passwordSet := os.LookupEnv("MYSQL_PASSWORD")
	if !passwordSet {
		password = ""
	}
	host := getenv("MYSQL_HOST", "localhost")
	port := getenv("MYSQL_PORT", "3306")
	dbName := getenv("MYSQL_DB", "lighthouse_flow")

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true", user, password, host, port, dbName)

	log.Printf("Connecting to MySQL at %s:%s/%s as user %s", host, port, dbName, user)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	// Size based on: workers(10) + engine overhead(5) + HTTP handlers(5) + cron(2) + headroom.
	// Deployment rule: MySQL max_connections >= N_pods × 50 + 20 (admin headroom).
	db.SetMaxOpenConns(50)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	return db, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// connectRedis creates a Redis client for n8n result polling.
// Env: N8N_RESULT_REDIS_HOST, N8N_RESULT_REDIS_PORT (default 6379), N8N_RESULT_REDIS_DB (default 4),
// N8N_RESULT_REDIS_TLS (true/false, default false) — set true for Azure Redis (rediss://).
func connectRedis() *redis.Client {
	host := getenv("N8N_RESULT_REDIS_HOST", "lvs-ntcrd-001.corp.ebay.com")
	port := getenv("N8N_RESULT_REDIS_PORT", "6379")
	dbStr := getenv("N8N_RESULT_REDIS_DB", "4")
	db := 4
	if n, err := strconv.Atoi(dbStr); err == nil {
		db = n
	}
	addr := fmt.Sprintf("%s:%s", host, port)
	opts := &redis.Options{
		Addr: addr,
		DB:   db,
	}
	if strings.EqualFold(getenv("N8N_RESULT_REDIS_TLS", "false"), "true") {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	log.Printf("Redis client configured: %s db=%d tls=%s", addr, db, getenv("N8N_RESULT_REDIS_TLS", "false"))
	return redis.NewClient(opts)
}

func parseDurationSeconds(s string) time.Duration {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		log.Printf("invalid duration %q, defaulting to 60s", s)
		return 60 * time.Second
	}
	return time.Duration(n) * time.Second
}

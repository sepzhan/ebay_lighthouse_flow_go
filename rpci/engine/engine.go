package engine

import (
	"context"
	"database/sql"
	"log"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"lighthouse-flow-go/rpci/engine/metrics"
	"lighthouse-flow-go/rpci/engine/notify"
	lf "lighthouse-flow-go/protos"
	"lighthouse-flow-go/rpci"
)

// Config holds tunable engine parameters.
type Config struct {
	// Interval between engine polling ticks (default: 2s).
	Interval time.Duration
	// Workers is the size of the bounded worker pool (default: 10).
	Workers int
	// QueueBuf is the job channel buffer size (default: 50).
	QueueBuf int
}

func (c *Config) withDefaults() Config {
	if c.Interval == 0 {
		c.Interval = 2 * time.Second
	}
	if c.Workers == 0 {
		c.Workers = 10
	}
	if c.QueueBuf == 0 {
		c.QueueBuf = 50
	}
	return *c
}

// Engine is the workflow execution engine. It polls the DB every Interval,
// acquires distributed locks on eligible workflows, and dispatches them to
// a bounded worker pool for execution.
type Engine struct {
	server   *rpci.Server
	db       *sql.DB
	pool     *WorkerPool
	cfg      Config
	notifier *notify.Notifier
	alerter  *notify.WorkflowAlerter
}

// New creates an Engine. Call Run(ctx) in a goroutine to start it.
func New(server *rpci.Server, db *sql.DB, cfg Config) *Engine {
	cfg = cfg.withDefaults()
	e := &Engine{
		server:   server,
		db:       db,
		cfg:      cfg,
		notifier: notify.New(),
		alerter:  notify.NewWorkflowAlerter(db),
	}
	e.pool = newWorkerPool(cfg.Workers, cfg.QueueBuf, e.processJob)
	return e
}

// Run starts the engine polling loop. It blocks until ctx is cancelled.
// Call this in a goroutine: go eng.Run(ctx)
func (e *Engine) Run(ctx context.Context) {
	log.Printf("engine: started interval=%s workers=%d queue=%d",
		e.cfg.Interval, e.cfg.Workers, e.cfg.QueueBuf)
	ticker := time.NewTicker(e.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			e.runOnce(ctx)
		case <-ctx.Done():
			log.Printf("engine: shutting down")
			e.pool.Shutdown()
			return
		}
	}
}

// runOnce fetches READY and RUNNING workflows, tries to lock each one,
// and submits locked workflows to the worker pool.
func (e *Engine) runOnce(ctx context.Context) {
	timer := prometheus.NewTimer(metrics.EngineLoopDuration)
	defer timer.ObserveDuration()

	// Fetch READY and RUNNING workflows in parallel — they are independent queries.
	var ready, running []*lf.Workflow
	var readyErr, runningErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		ready, readyErr = e.server.GetWorkflowsByStatus(ctx, lf.WorkflowStatusReady)
	}()
	go func() {
		defer wg.Done()
		running, runningErr = e.server.GetWorkflowsByStatus(ctx, lf.WorkflowStatusRunning)
	}()
	wg.Wait()

	if readyErr != nil {
		log.Printf("engine: GetWorkflowsByStatus(READY): %v", readyErr)
		return
	}
	if runningErr != nil {
		log.Printf("engine: GetWorkflowsByStatus(RUNNING): %v", runningErr)
		return
	}

	all := append(ready, running...)
	submitted := 0

	// Submit each workflow ID to the worker pool. The lock is acquired inside
	// the worker goroutine (processJob), not here. This means:
	//  - No MySQL connections are pinned in the engine goroutine during queuing.
	//  - Peak held connections per pod drops from (workers + buffer) to workers only.
	//  - If the pool is full and a job is dropped, no lock needs to be released.
	for _, wf := range all {
		if contextDone(ctx) {
			break
		}
		if e.pool.Submit(Job{WorkflowID: wf.ID}) {
			submitted++
		}
	}

	depth := e.pool.queueDepth()
	metrics.WorkerQueueDepth.Set(float64(depth))
}

// processJob is called by each worker goroutine. It acquires the distributed lock,
// fetches the workflow detail, and executes one tick. The lock is held only for the
// duration of actual execution — not during channel queuing — so peak DB connections
// per pod equals the number of workers (10), not workers + buffer (60).
func (e *Engine) processJob(job Job) {
	ctx := context.Background()

	acquired, release, err := TryLock(ctx, e.db, job.WorkflowID)
	if err != nil {
		log.Printf("engine: TryLock workflow %d: %v", job.WorkflowID, err)
		return
	}
	if !acquired {
		metrics.LockAttempts.WithLabelValues("false").Inc()
		return // another pod grabbed it between engine submit and worker execution
	}
	metrics.LockAttempts.WithLabelValues("true").Inc()
	defer release()

	detail, err := e.server.GetWorkflowDetail(ctx, job.WorkflowID)
	if err != nil {
		log.Printf("engine: GetWorkflowDetail %d: %v", job.WorkflowID, err)
		return
	}
	if err := ExecuteWorkflowTick(ctx, detail, e.server, e.notifier, e.alerter); err != nil {
		log.Printf("engine: ExecuteWorkflowTick workflow %d: %v", job.WorkflowID, err)
	}
}

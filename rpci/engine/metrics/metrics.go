package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// WorkflowsProcessed counts workflows that reached a terminal status.
	// Labels: status (GOOD_END, BAD_END, CANCELED_END, ERROR_TERMINATED, ERROR_PAUSED, NOT_MATCH)
	//         template_name
	WorkflowsProcessed = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "lf_workflow_processed_total",
			Help: "Total workflows that reached a terminal status.",
		},
		[]string{"status", "template_name"},
	)

	// NodeExecDuration observes how long a single node action takes.
	// Labels: action, result (done, outer_error, inner_error)
	NodeExecDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "lf_node_exec_duration_seconds",
			Help:    "Duration of node action execution.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"action", "result"},
	)

	// EngineLoopDuration observes how long each runOnce tick takes.
	EngineLoopDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "lf_engine_loop_duration_seconds",
			Help:    "Duration of one engine polling loop iteration.",
			Buckets: prometheus.DefBuckets,
		},
	)

	// WorkerQueueDepth tracks how many jobs are queued waiting for a worker.
	WorkerQueueDepth = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "lf_worker_queue_depth",
			Help: "Number of workflow jobs currently queued in the worker pool.",
		},
	)

	// LockAttempts counts distributed lock acquisition attempts.
	// Labels: acquired (true/false)
	LockAttempts = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "lf_lock_attempts_total",
			Help: "Total distributed lock acquisition attempts.",
		},
		[]string{"acquired"},
	)

	// CollectAttempts counts every COLLECT action poll invocation.
	// Labels: action (e.g. collect_n8n_result), result (pending/success/error)
	// Use this to understand polling frequency and convergence speed —
	// a high "pending" count for a given action means n8n/external system is slow.
	CollectAttempts = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "lf_collect_attempts_total",
			Help: "Total COLLECT action polling attempts, by action and result.",
		},
		[]string{"action", "result"},
	)
)

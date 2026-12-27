package engine

import (
	"context"
	"log"
	"sync"
)

// Job represents a single workflow to be processed by a worker.
// The lock is acquired inside the worker goroutine (not in the engine goroutine),
// so Job carries only the workflow ID — no pre-fetched detail, no release function.
type Job struct {
	WorkflowID int64
}

// WorkerPool is a bounded pool of goroutines that process workflow jobs.
// Jobs are submitted via a buffered channel; if the channel is full the job is
// dropped (backpressure) — the engine will pick it up again on the next tick.
type WorkerPool struct {
	jobs chan Job
	wg   sync.WaitGroup
}

// newWorkerPool creates a pool with n workers and a job channel buffered to bufSize.
// exec is called for each job in its own goroutine.
func newWorkerPool(n, bufSize int, exec func(Job)) *WorkerPool {
	p := &WorkerPool{
		jobs: make(chan Job, bufSize),
	}
	p.wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer p.wg.Done()
			for job := range p.jobs {
				safeExec(exec, job)
			}
		}()
	}
	return p
}

// Submit enqueues a job. Non-blocking: drops the job if the channel is full.
// Returns true if the job was accepted. No lock is held at this point — if the
// job is dropped the workflow simply retries on the next engine tick.
func (p *WorkerPool) Submit(job Job) bool {
	select {
	case p.jobs <- job:
		return true
	default:
		log.Printf("worker: pool full, dropping workflow %d (will retry next tick)", job.WorkflowID)
		return false
	}
}

// Shutdown closes the job channel and waits for all in-flight jobs to finish.
func (p *WorkerPool) Shutdown() {
	close(p.jobs)
	p.wg.Wait()
}

// safeExec wraps exec in a recover so a panicking action never kills a worker.
// The distributed lock is acquired and released inside exec (processJob), so
// safeExec does not need to manage it.
func safeExec(exec func(Job), job Job) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("worker: panic processing workflow %d: %v", job.WorkflowID, r)
		}
	}()
	exec(job)
}

// queueDepth returns the number of jobs currently waiting in the channel.
func (p *WorkerPool) queueDepth() int {
	return len(p.jobs)
}

// contextDone is a helper used in the engine loop to check context cancellation
// without blocking on the job channel.
func contextDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

package submission

import (
	"context"
	"log"
	"runtime/debug"
	"sync"
	"time"
)

// IntakeWorker drains accepted rows from SQLite submission_intake and grades them in batches.
type IntakeWorker struct {
	intake       *IntakeService
	batchSize    int
	pollInterval time.Duration
	wakeCh       chan struct{}
	stopCh       chan struct{}
	stopOnce     sync.Once
	wg           sync.WaitGroup
}

func NewIntakeWorker(intake *IntakeService, batchSize int, pollInterval time.Duration) *IntakeWorker {
	if batchSize <= 0 {
		batchSize = 5
	}
	if pollInterval <= 0 {
		pollInterval = 150 * time.Millisecond
	}
	return &IntakeWorker{
		intake:       intake,
		batchSize:    batchSize,
		pollInterval: pollInterval,
		wakeCh:       make(chan struct{}, 1),
		stopCh:       make(chan struct{}),
	}
}

// Notify wakes the worker immediately when a new submission is durably accepted.
func (w *IntakeWorker) Notify() {
	if w == nil {
		return
	}
	select {
	case w.wakeCh <- struct{}{}:
	default:
	}
}

// Run polls and grades accepted intake batches until ctx is cancelled or Stop is called.
func (w *IntakeWorker) Run(ctx context.Context) {
	w.wg.Add(1)
	defer w.wg.Done()
	log.Println("[INTAKE-WORKER] Started")

	timer := time.NewTimer(w.pollInterval)
	defer timer.Stop()

	for {
		select {
		case <-w.stopCh:
			log.Println("[INTAKE-WORKER] Stopped")
			return
		case <-ctx.Done():
			log.Println("[INTAKE-WORKER] Context cancelled, stopping")
			return
		default:
		}

		drained := w.drainOnce(ctx)
		if drained > 0 {
			// Immediately loop to drain remaining backlog without sleeping.
			continue
		}

		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(w.pollInterval)

		select {
		case <-w.stopCh:
			log.Println("[INTAKE-WORKER] Stopped")
			return
		case <-ctx.Done():
			log.Println("[INTAKE-WORKER] Context cancelled, stopping")
			return
		case <-w.wakeCh:
		case <-timer.C:
		}
	}
}

func (w *IntakeWorker) drainOnce(ctx context.Context) int {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[INTAKE-WORKER] PANIC recovered: %v\n%s", r, debug.Stack())
		}
	}()

	batch, err := w.intake.ClaimBatch(ctx, w.batchSize)
	if err != nil {
		log.Printf("[INTAKE-WORKER] claim error: %v", err)
		return 0
	}
	if len(batch) == 0 {
		return 0
	}
	if err := w.intake.ProcessClaimedBatch(ctx, batch); err != nil {
		log.Printf("[INTAKE-WORKER] process batch error: %v", err)
		// Recover stuck 'grading' rows back to 'accepted' so they retry cleanly.
		if _, recErr := w.intake.RecoverStartup(ctx); recErr != nil {
			log.Printf("[INTAKE-WORKER] recover after error failed: %v", recErr)
		}
		return 0
	}
	return len(batch)
}

// Stop halts the worker gracefully and waits for in-flight batches to finish.
func (w *IntakeWorker) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
	w.wg.Wait()
}

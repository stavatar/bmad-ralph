package plan

import (
	"context"
	"fmt"
	"sync"
)

// SessionFunc is the function signature for running a Claude session per epic.
type SessionFunc func(ctx context.Context, epicID string, prompt string) ([]byte, error)

// EpicTask represents a single epic task to be processed by the worker pool.
type EpicTask struct {
	ID         string
	Prompt     string
	OutputPath string
}

// Result holds the outcome of processing a single epic task.
type Result struct {
	EpicID string
	Output []byte
	Err    error
}

// RunPool executes tasks concurrently using at most maxWorkers goroutines.
// Results are collected via channel. Individual task errors do not stop
// other tasks. Context cancellation returns partial results with a pool error.
func RunPool(ctx context.Context, tasks []EpicTask, fn SessionFunc, maxWorkers int) ([]Result, error) {
	if len(tasks) == 0 {
		return []Result{}, nil
	}

	sem := make(chan struct{}, maxWorkers)
	resultCh := make(chan Result, len(tasks))
	var wg sync.WaitGroup

	for _, task := range tasks {
		wg.Add(1)
		go func(t EpicTask) {
			defer wg.Done()
			// Check context before acquiring semaphore.
			select {
			case <-ctx.Done():
				resultCh <- Result{EpicID: t.ID, Err: ctx.Err()}
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()

			output, err := fn(ctx, t.ID, t.Prompt)
			resultCh <- Result{EpicID: t.ID, Output: output, Err: err}
		}(task)
	}

	// Close channel after all goroutines complete.
	go func() {
		wg.Wait()
		close(resultCh)
	}()

	results := make([]Result, 0, len(tasks))
	for r := range resultCh {
		results = append(results, r)
	}

	// Check if context was cancelled.
	if ctx.Err() != nil {
		return results, fmt.Errorf("plan: pool: %w", ctx.Err())
	}
	return results, nil
}

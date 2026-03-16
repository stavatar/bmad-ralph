package plan

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func successFunc(_ context.Context, _ string, _ string) ([]byte, error) {
	return []byte("ok"), nil
}

func failFunc(_ context.Context, _ string, _ string) ([]byte, error) {
	return nil, fmt.Errorf("mock fail")
}

func slowFunc(d time.Duration) SessionFunc {
	return func(ctx context.Context, _ string, _ string) ([]byte, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
			return []byte("slow ok"), nil
		}
	}
}

func TestRunPool_AllSuccess(t *testing.T) {
	tasks := []EpicTask{
		{ID: "epic-1", Prompt: "p1"},
		{ID: "epic-2", Prompt: "p2"},
		{ID: "epic-3", Prompt: "p3"},
	}

	results, err := RunPool(context.Background(), tasks, successFunc, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("results count: got %d, want 3", len(results))
	}

	seen := make(map[string]bool)
	for _, r := range results {
		if r.Err != nil {
			t.Errorf("unexpected error for %q: %v", r.EpicID, r.Err)
		}
		if string(r.Output) != "ok" {
			t.Errorf("output for %q: got %q, want %q", r.EpicID, r.Output, "ok")
		}
		seen[r.EpicID] = true
	}
	for _, task := range tasks {
		if !seen[task.ID] {
			t.Errorf("missing result for %q", task.ID)
		}
	}
}

func TestRunPool_PartialFailure(t *testing.T) {
	failID := "epic-2"
	fn := func(ctx context.Context, epicID string, prompt string) ([]byte, error) {
		if epicID == failID {
			return failFunc(ctx, epicID, prompt)
		}
		return successFunc(ctx, epicID, prompt)
	}

	tasks := []EpicTask{
		{ID: "epic-1", Prompt: "p1"},
		{ID: failID, Prompt: "p2"},
		{ID: "epic-3", Prompt: "p3"},
	}

	results, err := RunPool(context.Background(), tasks, fn, 3)
	if err != nil {
		t.Fatalf("unexpected pool error: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("results count: got %d, want 3", len(results))
	}

	for _, r := range results {
		if r.EpicID == failID {
			if r.Err == nil {
				t.Error("expected error for failed task, got nil")
			}
			if !strings.Contains(r.Err.Error(), "mock fail") {
				t.Errorf("error message: got %q, want to contain %q", r.Err.Error(), "mock fail")
			}
		} else {
			if r.Err != nil {
				t.Errorf("unexpected error for %q: %v", r.EpicID, r.Err)
			}
		}
	}
}

func TestRunPool_ContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	tasks := []EpicTask{
		{ID: "epic-1", Prompt: "p1"},
		{ID: "epic-2", Prompt: "p2"},
		{ID: "epic-3", Prompt: "p3"},
	}

	// Cancel after a short delay.
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	results, err := RunPool(ctx, tasks, slowFunc(200*time.Millisecond), 1)
	if err == nil {
		t.Fatal("expected pool error on cancel, got nil")
	}
	if !strings.Contains(err.Error(), "plan: pool:") {
		t.Errorf("error message %q does not contain %q", err.Error(), "plan: pool:")
	}

	// Should have results for all tasks (some with context error).
	if len(results) != len(tasks) {
		t.Errorf("results count: got %d, want %d", len(results), len(tasks))
	}
}

func TestRunPool_EmptyTasks(t *testing.T) {
	results, err := RunPool(context.Background(), []EpicTask{}, successFunc, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("results count: got %d, want 0", len(results))
	}
}

func TestRunPool_MaxWorkersSaturation(t *testing.T) {
	const maxWorkers = 2
	const taskCount = 5
	var running int64
	var maxSeen int64

	fn := func(_ context.Context, _ string, _ string) ([]byte, error) {
		cur := atomic.AddInt64(&running, 1)
		defer atomic.AddInt64(&running, -1)

		// Track max concurrency.
		for {
			old := atomic.LoadInt64(&maxSeen)
			if cur <= old || atomic.CompareAndSwapInt64(&maxSeen, old, cur) {
				break
			}
		}

		time.Sleep(50 * time.Millisecond) // Hold slot.
		return []byte("ok"), nil
	}

	tasks := make([]EpicTask, taskCount)
	for i := range tasks {
		tasks[i] = EpicTask{ID: fmt.Sprintf("epic-%d", i), Prompt: "p"}
	}

	results, err := RunPool(context.Background(), tasks, fn, maxWorkers)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != taskCount {
		t.Fatalf("results count: got %d, want %d", len(results), taskCount)
	}

	observed := atomic.LoadInt64(&maxSeen)
	if observed > int64(maxWorkers) {
		t.Errorf("max concurrent workers: got %d, want <= %d", observed, maxWorkers)
	}
	if observed == 0 {
		t.Error("max concurrent workers was 0, expected at least 1")
	}

	for _, r := range results {
		if r.Err != nil {
			t.Errorf("unexpected error for %q: %v", r.EpicID, r.Err)
		}
	}
}

package jobs

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

func TestCancelStopsRunningHandlerWithoutStatusOverwrite(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manager := New(database)
	started := make(chan struct{})
	manager.Register("slow", func(ctx context.Context, _ domain.Job, _ func(string, int)) (any, *domain.AppError) {
		close(started)
		<-ctx.Done()
		return nil, domain.NewError("JOB_CANCELLED", "cancelled", true, "retry")
	})
	job, err := database.CreateJob(context.Background(), "slow", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if err = database.Set(context.Background(), job.ID+":concept_map", []byte("checkpoint")); err != nil {
		t.Fatal(err)
	}
	manager.Start(context.Background())
	defer manager.Stop()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not start")
	}
	if err = manager.Cancel(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		status, statusErr := database.JobStatus(context.Background(), job.ID)
		if statusErr != nil {
			t.Fatal(statusErr)
		}
		if status == "cancelled" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("job remained %s", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	status, _ := database.JobStatus(context.Background(), job.ID)
	if status != "cancelled" {
		t.Fatalf("handler overwrote cancellation with %s", status)
	}
	if _, found, checkpointErr := database.Get(context.Background(), job.ID+":concept_map"); checkpointErr != nil || found {
		t.Fatalf("cancelled job checkpoint was not removed: found=%v err=%v", found, checkpointErr)
	}
}

func TestLongJobEmitsProgressHeartbeat(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "heartbeat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manager := New(database)
	manager.Register("heartbeat", func(ctx context.Context, _ domain.Job, progress func(string, int)) (any, *domain.AppError) {
		progress("working", 20)
		select {
		case <-time.After(1200 * time.Millisecond):
			return map[string]bool{"ok": true}, nil
		case <-ctx.Done():
			return nil, domain.NewError("CANCELLED", "cancelled", true, "retry")
		}
	})
	var mu sync.Mutex
	progressEvents := 0
	manager.SetEventSink(func(name string, _ any) {
		if name == "job.progress" {
			mu.Lock()
			progressEvents++
			mu.Unlock()
		}
	})
	if _, err = database.CreateJob(context.Background(), "heartbeat", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	manager.Start(context.Background())
	defer manager.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		count := progressEvents
		mu.Unlock()
		if count >= 3 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	count := progressEvents
	mu.Unlock()
	t.Fatalf("expected initial progress and heartbeats, got %d", count)
}

func TestBlockedJobRetainsCheckpointAndRetries(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "blocked.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	manager := New(database)
	var attempts atomic.Int32
	manager.Register("blocked", func(ctx context.Context, job domain.Job, _ func(string, int)) (any, *domain.AppError) {
		if attempts.Add(1) == 1 {
			if setErr := database.Set(ctx, job.ID+":course_titles", []byte("checkpoint")); setErr != nil {
				return nil, domain.NewError("CHECKPOINT_WRITE_FAILED", setErr.Error(), false, "")
			}
			return nil, domain.NewError("MODEL_REQUIRED", "需要先配置模型", true, "打开设置")
		}
		if _, found, getErr := database.Get(ctx, job.ID+":course_titles"); getErr != nil || !found {
			return nil, domain.NewError("CHECKPOINT_MISSING", "blocked checkpoint was not retained", false, "")
		}
		return map[string]bool{"ok": true}, nil
	})
	blockedEvent := make(chan string, 1)
	completedEvent := make(chan struct{}, 1)
	manager.SetEventSink(func(name string, payload any) {
		if name == "job.completed" {
			completedEvent <- struct{}{}
		}
		if name != "job.failed" {
			return
		}
		values, ok := payload.(map[string]any)
		if !ok {
			return
		}
		status, _ := values["status"].(string)
		select {
		case blockedEvent <- status:
		default:
		}
	})
	job, err := database.CreateJob(context.Background(), "blocked", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	manager.Start(context.Background())
	defer manager.Stop()
	waitForStatus(t, database, job.ID, "blocked")
	if _, found, checkpointErr := database.Get(context.Background(), job.ID+":course_titles"); checkpointErr != nil || !found {
		t.Fatalf("blocked job checkpoint was not retained: found=%v err=%v", found, checkpointErr)
	}
	select {
	case status := <-blockedEvent:
		if status != "blocked" {
			t.Fatalf("blocked event reported %q", status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked job event was not emitted")
	}
	if err = manager.Retry(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, database, job.ID, "completed")
	select {
	case <-completedEvent:
	case <-time.After(2 * time.Second):
		t.Fatal("completion event was not emitted")
	}
	if attempts.Load() != 2 {
		t.Fatalf("retried job ran %d times", attempts.Load())
	}
	if _, found, checkpointErr := database.Get(context.Background(), job.ID+":course_titles"); checkpointErr != nil || found {
		t.Fatalf("completed retry checkpoint was not removed: found=%v err=%v", found, checkpointErr)
	}
}

func waitForStatus(t *testing.T, database *store.Store, jobID, expected string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status, err := database.JobStatus(context.Background(), jobID)
		if err != nil {
			t.Fatal(err)
		}
		if status == expected {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	status, _ := database.JobStatus(context.Background(), jobID)
	t.Fatalf("job remained %q, expected %q", status, expected)
}

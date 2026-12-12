package jobs

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

type Handler func(context.Context, domain.Job, func(stage string, progress int)) (any, *domain.AppError)
type EventSink func(name string, payload any)

type Manager struct {
	store    *store.Store
	handlers map[string]Handler
	events   EventSink
	cancel   context.CancelFunc
	wake     chan struct{}
	mu       sync.RWMutex
	running  map[string]context.CancelFunc
	wg       sync.WaitGroup
}

func New(database *store.Store) *Manager {
	return &Manager{store: database, handlers: map[string]Handler{}, wake: make(chan struct{}, 1), running: map[string]context.CancelFunc{}}
}

func (m *Manager) Register(kind string, handler Handler) { m.handlers[kind] = handler }

func (m *Manager) SetEventSink(sink EventSink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = sink
}

func (m *Manager) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	m.cancel = cancel
	m.wg.Add(1)
	go func() { defer m.wg.Done(); m.loop(ctx) }()
	m.Notify()
}

func (m *Manager) Stop() {
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.RLock()
	for _, cancel := range m.running {
		cancel()
	}
	m.mu.RUnlock()
	m.wg.Wait()
}

func (m *Manager) Notify() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) Cancel(ctx context.Context, id string) error {
	if err := m.store.CancelJob(ctx, id); err != nil {
		return err
	}
	m.mu.RLock()
	cancel := m.running[id]
	m.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	if err := m.store.DeleteCheckpointPrefix(ctx, id+":"); err != nil {
		slog.Warn("delete cancelled job checkpoints", "job_id", id, "error", err)
	}
	m.emit("job.cancelled", map[string]any{"id": id})
	return nil
}

func (m *Manager) Retry(ctx context.Context, id string) error {
	if err := m.store.RetryJob(ctx, id); err != nil {
		return err
	}
	m.Notify()
	return nil
}

func (m *Manager) loop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.wake:
		}
		for m.runNext(ctx) {
		}
	}
}

func (m *Manager) runNext(ctx context.Context) bool {
	job, ok, err := m.store.ClaimNextJob(ctx)
	if err != nil {
		slog.Error("claim job", "error", err)
		return false
	}
	if !ok {
		return false
	}
	jobCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	m.running[job.ID] = cancel
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.running, job.ID)
		m.mu.Unlock()
	}()
	handler := m.handlers[job.Kind]
	if handler == nil {
		appErr := domain.NewError("JOB_HANDLER_MISSING", "没有可执行此任务的处理器", false, "更新应用")
		_ = m.store.UpdateJob(ctx, job.ID, "failed", "failed", job.Progress, nil, appErr)
		slog.Error("job handler missing", "job_id", job.ID, "kind", job.Kind)
		m.emit("job.failed", map[string]any{"id": job.ID, "error": appErr})
		return true
	}
	var progressValue atomic.Int64
	progressValue.Store(int64(job.Progress))
	var stageMu sync.RWMutex
	currentStage := "starting"
	progress := func(stage string, value int) {
		if value < 0 {
			value = 0
		}
		if value > 100 {
			value = 100
		}
		if jobCtx.Err() != nil {
			return
		}
		progressValue.Store(int64(value))
		stageMu.Lock()
		currentStage = stage
		stageMu.Unlock()
		_ = m.store.UpdateJob(jobCtx, job.ID, "running", stage, value, nil, nil)
		m.emit("job.progress", map[string]any{"id": job.ID, "stage": stage, "progress": value})
	}
	heartbeatDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatDone:
				return
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				stageMu.RLock()
				stage := currentStage
				stageMu.RUnlock()
				m.emit("job.progress", map[string]any{"id": job.ID, "stage": stage, "progress": int(progressValue.Load())})
			}
		}
	}()
	result, appErr := handler(jobCtx, job, progress)
	close(heartbeatDone)
	status, _ := m.store.JobStatus(context.Background(), job.ID)
	if status == "cancelled" {
		return true
	}
	if ctx.Err() != nil {
		return false
	}
	if appErr != nil {
		status := "failed"
		if appErr.Recoverable && appErr.BlocksJob {
			status = "blocked"
		}
		_ = m.store.UpdateJob(ctx, job.ID, status, status, int(progressValue.Load()), nil, appErr)
		if status == "failed" {
			if err := m.store.DeleteCheckpointPrefix(ctx, job.ID+":"); err != nil {
				slog.Warn("delete failed job checkpoints", "job_id", job.ID, "error", err)
			}
			slog.Error("job failed", "job_id", job.ID, "kind", job.Kind, "code", appErr.Code)
		} else {
			slog.Warn("job blocked", "job_id", job.ID, "kind", job.Kind, "code", appErr.Code, "action", appErr.Action)
		}
		m.emit("job.failed", map[string]any{"id": job.ID, "status": status, "error": appErr})
		return true
	}
	_ = m.store.UpdateJob(ctx, job.ID, "completed", "completed", 100, result, nil)
	if err := m.store.DeleteCheckpointPrefix(ctx, job.ID+":"); err != nil {
		slog.Warn("delete completed job checkpoints", "job_id", job.ID, "error", err)
	}
	slog.Info("job completed", "job_id", job.ID, "kind", job.Kind)
	m.emit("job.completed", map[string]any{"id": job.ID, "result": result})
	return true
}

func (m *Manager) emit(name string, payload any) {
	m.mu.RLock()
	sink := m.events
	m.mu.RUnlock()
	if sink != nil {
		sink(name, payload)
	}
}

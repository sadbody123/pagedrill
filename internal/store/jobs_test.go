package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestRetryOnlyQueuesEligibleJobsOnce(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := context.Background()
	for _, test := range []struct {
		status      string
		recoverable bool
		allowed     bool
	}{
		{"blocked", true, true},
		{"failed", true, true},
		{"failed", false, false},
		{"queued", true, false},
		{"running", true, false},
		{"completed", true, false},
		{"cancelled", true, false},
	} {
		t.Run(test.status, func(t *testing.T) {
			job, err := database.CreateJob(ctx, "test", map[string]any{"goal": "keep payload"})
			if err != nil {
				t.Fatal(err)
			}
			if err = database.UpdateJob(ctx, job.ID, test.status, test.status, 42, nil, domain.NewError("TEST", "test", test.recoverable, "retry")); err != nil {
				t.Fatal(err)
			}
			err = database.RetryJob(ctx, job.ID)
			if (err == nil) != test.allowed {
				t.Fatalf("retry allowed=%v, got %v", test.allowed, err)
			}
			if !test.allowed {
				return
			}
			if err = database.RetryJob(ctx, job.ID); err == nil {
				t.Fatal("queued job accepted duplicate retry")
			}
			var status, payload string
			var cleared bool
			if err = database.DB().QueryRowContext(ctx, `SELECT status,payload,error IS NULL FROM jobs WHERE id=?`, job.ID).Scan(&status, &payload, &cleared); err != nil {
				t.Fatal(err)
			}
			if status != "queued" || payload != `{"goal":"keep payload"}` || !cleared {
				t.Fatalf("retry corrupted state: %s %s %v", status, payload, cleared)
			}
		})
	}
	if err = database.RetryJob(ctx, "missing"); err == nil {
		t.Fatal("missing job accepted retry")
	}
}

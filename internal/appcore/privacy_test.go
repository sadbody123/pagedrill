package appcore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestLibraryCloudProcessingRequiresExplicitUpdate(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Private", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if library.CloudProcessingAllowed {
		t.Fatal("new library opted into cloud processing without consent")
	}
	library, err = core.SetLibraryCloudProcessing(ctx, library.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !library.CloudProcessingAllowed {
		t.Fatal("explicit cloud processing consent was not stored")
	}
	library, err = core.SetLibraryCloudProcessing(ctx, library.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if library.CloudProcessingAllowed {
		t.Fatal("cloud processing consent was not revoked")
	}
}

func TestBootstrapKeepsRecentFailedJobsObservable(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	job, err := core.store.CreateJob(ctx, "import_sources", map[string]any{"library_id": "missing"})
	if err != nil {
		t.Fatal(err)
	}
	appErr := domain.NewError("IMPORT_FAILED", "资料导入失败", true, "检查文件后重试")
	if err = core.store.UpdateJob(ctx, job.ID, "failed", "failed", 25, nil, appErr); err != nil {
		t.Fatal(err)
	}
	state, err := core.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.ActiveJobs) != 0 {
		t.Fatalf("failed job remained active: %#v", state.ActiveJobs)
	}
	if len(state.RecentJobs) != 1 || state.RecentJobs[0].Error == nil || state.RecentJobs[0].Error.Action == "" {
		t.Fatalf("failed job was not observable: %#v", state.RecentJobs)
	}
}

func TestEmbeddingReindexQueuesSuccessorWhileOneIsRunning(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	settings := domain.Settings{Language: "zh", ModelProvider: "ollama", EmbeddingModel: "embed", OllamaURL: "http://127.0.0.1:11434"}
	if err = core.SaveSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if _, err = core.store.DB().ExecContext(ctx, `UPDATE jobs SET status='running' WHERE kind='embedding_reindex'`); err != nil {
		t.Fatal(err)
	}
	if err = core.queueEmbeddingReindex(ctx, settings); err != nil {
		t.Fatal(err)
	}
	var queued int
	if err = core.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE kind='embedding_reindex' AND status='queued'`).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 1 {
		t.Fatalf("expected one successor reindex job, got %d", queued)
	}
}

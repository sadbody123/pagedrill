package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/model"
	"github.com/sadbody123/pagedrill/internal/store"
)

func TestInvalidGenerationSettingsHaveNoSaveSideEffects(t *testing.T) {
	root := t.TempDir()
	secrets := &isolatedCredential{value: "explicit-test-credential"}
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy"), Credentials: secrets})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	baseline := domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "chat", EmbeddingModel: "embed", OllamaURL: "http://model.test", ReasoningEffort: "low", GenerationTimeoutSeconds: 180}
	if err := core.SaveSettings(ctx, baseline); err != nil {
		t.Fatal(err)
	}
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Settings regression"})
	if err != nil {
		t.Fatal(err)
	}
	if err := core.store.SaveDocument(ctx, store.DocumentRecord{ID: "settings-source", LibraryID: library.ID, Title: "Source", StoredPath: "fixture.md", MediaType: "text/markdown", ContentHash: "settings-source", Status: "ready", CreatedAt: time.Now()}, []store.ContentUnitRecord{{Heading: "Known vector", Body: "Preserve the indexed source", UnitType: "text", Status: "ready", Embedding: []float64{.1, .2}}}); err != nil {
		t.Fatal(err)
	}
	var jobID string
	if err := core.store.DB().QueryRowContext(ctx, `SELECT id FROM jobs WHERE kind='embedding_reindex' AND status='queued'`).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	rawBefore, err := core.store.Meta(ctx, "settings")
	if err != nil {
		t.Fatal(err)
	}
	readsBefore, writesBefore := secrets.reads, secrets.writes
	for _, scenario := range []struct {
		name string
		edit func(*domain.Settings)
		code string
	}{
		{"effort", func(settings *domain.Settings) { settings.ReasoningEffort = "unsupported" }, "INVALID_REASONING_EFFORT"},
		{"negative", func(settings *domain.Settings) { settings.GenerationTimeoutSeconds = -1 }, "INVALID_GENERATION_TIMEOUT"},
		{"too_short", func(settings *domain.Settings) { settings.GenerationTimeoutSeconds = 29 }, "INVALID_GENERATION_TIMEOUT"},
		{"too_long", func(settings *domain.Settings) { settings.GenerationTimeoutSeconds = 601 }, "INVALID_GENERATION_TIMEOUT"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			invalid := baseline
			// These would cancel reindex jobs, clear vectors and consult credentials
			// if generation settings were validated after the existing save path.
			invalid.ModelProvider = "openai-compatible"
			invalid.EmbeddingModel = "changed-embedding-model"
			invalid.BaseURL = "http://changed.test"
			invalid.OCRExecutable = "changed-ocr-command"
			scenario.edit(&invalid)
			err := core.SaveSettings(ctx, invalid)
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.Code != scenario.code {
				t.Fatalf("wrong validation failure: %v", err)
			}
			rawAfter, err := core.store.Meta(ctx, "settings")
			if err != nil || rawAfter != rawBefore {
				t.Fatalf("invalid configuration changed persisted settings: %v", err)
			}
			if status, err := core.store.JobStatus(ctx, jobID); err != nil || status != "queued" {
				t.Fatalf("invalid configuration cancelled existing work: %q %v", status, err)
			}
			var vector []byte
			if err := core.store.DB().QueryRowContext(ctx, `SELECT embedding FROM content_units WHERE document_id='settings-source'`).Scan(&vector); err != nil || string(vector) != "[0.1,0.2]" {
				t.Fatalf("invalid configuration invalidated indexed vectors: %q %v", vector, err)
			}
			if secrets.reads != readsBefore || secrets.writes != writesBefore {
				t.Fatal("invalid configuration reached credential side effects")
			}
		})
	}
}

func TestGenerationSettingsRoundTripAndSharedChatClient(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy"), Credentials: &isolatedCredential{}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	for _, scenario := range []struct {
		effort  string
		seconds int
	}{{"", 0}, {"low", 30}, {"medium", 180}, {"high", 600}, {"max", 120}} {
		settings := domain.Settings{Language: "zh", ModelProvider: "openai-compatible", ChatModel: "fixture", BaseURL: "http://model.test/v1", OllamaURL: "http://ollama.test", ReasoningEffort: scenario.effort, GenerationTimeoutSeconds: scenario.seconds}
		if err := core.SaveSettings(ctx, settings); err != nil {
			t.Fatal(err)
		}
		saved, err := core.GetSettings(ctx)
		if err != nil || saved != settings {
			t.Fatalf("settings did not round trip: %#v %v", saved, err)
		}
		client, err := chatModelClient(saved, "explicit-fixture-credential")
		wantTimeout, _ := model.GenerationTimeoutFromSeconds(scenario.seconds)
		if err != nil || client.BaseURL != settings.BaseURL || client.ReasoningEffort != scenario.effort || client.GenerationTimeout != wantTimeout {
			t.Fatalf("chat client lost saved options: %#v %v", client, err)
		}
		settings.ModelProvider = "ollama"
		client, err = chatModelClient(settings, "")
		if err != nil || client.BaseURL != settings.OllamaURL || client.GenerationTimeout != wantTimeout {
			t.Fatalf("Ollama chat configuration drifted: %#v %v", client, err)
		}
		settings.EmbeddingModel = "embedding-fixture"
		embedding, _, ready := core.embeddingClient(settings)
		if !ready || embedding.ReasoningEffort != "" || embedding.GenerationTimeout != 0 {
			t.Fatal("chat generation options leaked into the embedding client")
		}
	}
}

func TestGenerationSettingsRemainOptionalForExistingData(t *testing.T) {
	var settings domain.Settings
	if err := json.Unmarshal([]byte(`{"language":"zh","model_provider":"ollama","chat_model":"existing"}`), &settings); err != nil {
		t.Fatal(err)
	}
	client, err := chatModelClient(settings, "")
	if err != nil || client.ReasoningEffort != "" || client.GenerationTimeout != model.DefaultGenerationTimeout {
		t.Fatalf("existing settings lost compatible defaults: %#v %v", client, err)
	}
	encoded, err := json.Marshal(settings)
	if err != nil || strings.Contains(string(encoded), "reasoning_effort") || strings.Contains(string(encoded), "generation_timeout_seconds") {
		t.Fatalf("optional defaults became mandatory serialized fields: %s %v", encoded, err)
	}
}

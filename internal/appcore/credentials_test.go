package appcore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

type isolatedCredential struct {
	value         string
	reads, writes int
}

func (s *isolatedCredential) Get(string) (string, error) { s.reads++; return s.value, nil }
func (s *isolatedCredential) Set(_ string, value string) error {
	s.writes++
	s.value = value
	return nil
}
func (s *isolatedCredential) Delete(string) error { s.writes++; s.value = ""; return nil }

func TestInjectedCredentialStoreUsedByModelAndSettings(t *testing.T) {
	root := t.TempDir()
	secrets := &isolatedCredential{value: "isolated-test-credential"}
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy"), Credentials: secrets})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if !core.HasAPIKey() {
		t.Fatal("injected credential was not used")
	}
	ctx := context.Background()
	if err := core.SaveSettings(ctx, domain.Settings{ModelProvider: "openai-compatible", ChatModel: "test", BaseURL: "https://model.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := core.SaveAPIKey("replacement-test-credential"); err != nil {
		t.Fatal(err)
	}
	if secrets.value != "replacement-test-credential" || secrets.writes != 1 || secrets.reads == 0 {
		t.Fatal("model settings bypassed injected credentials")
	}
	if err := core.SaveAPIKey(""); err != nil {
		t.Fatal(err)
	}
	if core.HasAPIKey() || secrets.writes != 2 {
		t.Fatal("credential deletion bypassed injected store")
	}
	// Secrets belong only to the injected store, never persistent settings.
	var count int
	if err := core.Database().QueryRow(`SELECT count(*) FROM app_meta WHERE value LIKE '%credential%'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("credential leaked into persistent metadata")
	}
}

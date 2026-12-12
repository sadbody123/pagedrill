package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

func TestExportAndRestoreRoundTrip(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	database, err := store.Open(filepath.Join(root, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Backup"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(root, "sources"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "sources", "note.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.cgbak")
	if err = Export(context.Background(), database, root, archive); err != nil {
		t.Fatal(err)
	}
	database.Close()
	restored := filepath.Join(t.TempDir(), "restored")
	if err = Restore(archive, restored); err != nil {
		t.Fatal(err)
	}
	next, err := store.Open(filepath.Join(restored, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	libraries, err := next.ListLibraries(context.Background())
	if err != nil || len(libraries) != 1 || libraries[0].Name != "Backup" {
		t.Fatalf("database not restored: %#v %v", libraries, err)
	}
	data, err := os.ReadFile(filepath.Join(restored, "sources", "note.txt"))
	if err != nil || string(data) != "evidence" {
		t.Fatalf("file not restored: %q %v", data, err)
	}
}

func TestStageAndApplyRestore(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	database, err := store.Open(filepath.Join(root, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Before"}); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.cgbak")
	if err = Export(context.Background(), database, root, archive); err != nil {
		t.Fatal(err)
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	pending, err := StageRestore(archive, root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(pending); err != nil {
		t.Fatal(err)
	}
	if applied, applyErr := ApplyPendingRestore(root); applyErr != nil || !applied {
		t.Fatalf("pending restore not applied: %v %v", applied, applyErr)
	}
	if _, err = os.Stat(pending); !os.IsNotExist(err) {
		t.Fatalf("pending marker remains: %v", err)
	}
	restored, err := store.Open(filepath.Join(root, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	libraries, err := restored.ListLibraries(context.Background())
	if err != nil || len(libraries) != 1 || libraries[0].Name != "Before" {
		t.Fatalf("restored data mismatch: %#v %v", libraries, err)
	}
}

func TestRestoreRejectsMissingManifestFile(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "missing.cgbak")
	output, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(output)
	manifest := Manifest{Format: "course-generator-backup", Version: 1, Files: []File{{Path: "course-generator.db", SHA256: "0000000000000000000000000000000000000000000000000000000000000000", Size: 0}}}
	writer, _ := archive.Create("manifest.json")
	_ = json.NewEncoder(writer).Encode(manifest)
	_ = archive.Close()
	_ = output.Close()
	if err = Restore(archivePath, filepath.Join(t.TempDir(), "restore")); err == nil || err.Error() != "backup_manifest_file_missing" {
		t.Fatalf("missing archive member accepted: %v", err)
	}
}

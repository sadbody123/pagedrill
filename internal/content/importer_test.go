package content

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

type fakeEmbedder struct{ calls int }

func (f *fakeEmbedder) Embed(_ context.Context, inputs []string) ([][]float64, error) {
	f.calls++
	result := make([][]float64, len(inputs))
	for index := range inputs {
		result[index] = []float64{1, float64(index)}
	}
	return result, nil
}

func TestImporterDeduplicatesAndIndexes(t *testing.T) {
	root := t.TempDir()
	database, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	library, err := database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "测试资料库", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "lesson.md")
	if err = os.WriteFile(source, []byte("# 贝叶斯知识追踪\n\n掌握度根据可靠证据进行更新。"), 0o600); err != nil {
		t.Fatal(err)
	}
	importer := NewImporter(root, database)
	input := domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{source}}
	first, appErr := importer.Import(context.Background(), input, func(string, int) {})
	if appErr != nil || first.Imported != 1 {
		t.Fatalf("first import failed: %#v %v", first, appErr)
	}
	second, appErr := importer.Import(context.Background(), input, func(string, int) {})
	if appErr != nil || second.Duplicates != 1 {
		t.Fatalf("duplicate import failed: %#v %v", second, appErr)
	}
	var count int
	if err = database.DB().QueryRow(`SELECT COUNT(*) FROM content_units_fts WHERE content_units_fts MATCH '贝叶斯*'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one indexed unit, got %d", count)
	}
}

func TestImporterStoresEmbeddingsOnlyWithCloudConsent(t *testing.T) {
	root := t.TempDir()
	database, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	library, err := database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Private", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(root, "first.md")
	second := filepath.Join(root, "second.md")
	_ = os.WriteFile(first, []byte("# First\n\nPrivate course evidence."), 0o600)
	_ = os.WriteFile(second, []byte("# Second\n\nMore private course evidence."), 0o600)
	embedder := &fakeEmbedder{}
	importer := NewImporter(root, database)
	importer.SetEmbedder(embedder, true)
	if _, appErr := importer.Import(context.Background(), domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{first}}, func(string, int) {}); appErr != nil {
		t.Fatal(appErr)
	}
	if embedder.calls != 0 {
		t.Fatal("cloud embedding received data without library consent")
	}
	if _, err = database.DB().Exec(`UPDATE libraries SET cloud_processing_allowed=1 WHERE id=?`, library.ID); err != nil {
		t.Fatal(err)
	}
	if _, appErr := importer.Import(context.Background(), domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{second}}, func(string, int) {}); appErr != nil {
		t.Fatal(appErr)
	}
	if embedder.calls != 1 {
		t.Fatalf("expected one embedding batch, got %d", embedder.calls)
	}
	var stored int
	if err = database.DB().QueryRow(`SELECT COUNT(*) FROM content_units WHERE embedding IS NOT NULL`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Fatalf("expected one locally stored vector, got %d", stored)
	}
}

func TestCollectPathsRejectsOversizedSparseFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.pdf")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(MaxSourceBytes + 1); err != nil {
		file.Close()
		t.Skipf("filesystem does not support sparse files: %v", err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = collectPaths(context.Background(), []string{path}); err == nil {
		t.Fatal("oversized source was accepted")
	}
}

func TestFailedImportRemovesCopiedSourceAndAssets(t *testing.T) {
	root := t.TempDir()
	database, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	library, err := database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Cleanup", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "broken.pptx")
	if err = os.WriteFile(source, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	hash, err := hashFile(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	importer := NewImporter(root, database)
	result, appErr := importer.Import(context.Background(), domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{source}}, func(string, int) {})
	if appErr == nil || result.Failed != 1 {
		t.Fatalf("expected failed import, got %#v %v", result, appErr)
	}
	if _, err = os.Stat(filepath.Join(root, "sources", library.ID, hash)); !os.IsNotExist(err) {
		t.Fatalf("failed import directory remains: %v", err)
	}
}

package retrieval

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

type fixedEmbedder struct{ vector []float64 }

func (f fixedEmbedder) Embed(context.Context, []string) ([][]float64, error) {
	return [][]float64{f.vector}, nil
}

func TestRetrieveBlocksInsufficientEvidenceAndPreservesLocators(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "retrieval.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	library, err := database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "RAG", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	units := make([]store.ContentUnitRecord, 0, 4)
	for index := 1; index <= 4; index++ {
		units = append(units, store.ContentUnitRecord{Heading: fmt.Sprintf("梯度下降 %d", index), Body: fmt.Sprintf("梯度下降通过损失函数的负梯度迭代更新模型参数，这是证据页 %d。", index), UnitType: "page", Locator: map[string]any{"page": index}, Quality: 1, Status: "ready"})
	}
	err = database.SaveDocument(context.Background(), store.DocumentRecord{ID: store.NewID(), LibraryID: library.ID, Title: "机器学习讲义", StoredPath: "fixture.pdf", MediaType: "application/pdf", ContentHash: "hash", Status: "ready", ParseReport: map[string]any{}, CreatedAt: time.Now().UTC()}, units)
	if err != nil {
		t.Fatal(err)
	}
	result, err := New(database, nil).Retrieve(context.Background(), library.ID, "梯度下降和参数更新", 10, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Coverage.Supported || len(result.Evidence) != 4 {
		t.Fatalf("unexpected coverage: %#v", result.Coverage)
	}
	if result.Evidence[0].Locator["page"] == nil || result.Evidence[0].ExcerptHash == "" {
		t.Fatalf("missing provenance: %#v", result.Evidence[0])
	}
	blocked, err := New(database, nil).Retrieve(context.Background(), library.ID, "量子纠缠", 10, 4)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Coverage.Supported {
		t.Fatalf("unrelated query must be blocked: %#v", blocked.Coverage)
	}
}

func TestSQLiteVectorSearchRanksCosineSimilarity(t *testing.T) {
	database, err := store.Open(filepath.Join(t.TempDir(), "vectors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	library, err := database.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Vectors", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	document := store.DocumentRecord{ID: store.NewID(), LibraryID: library.ID, Title: "Vector notes", StoredPath: "notes.md", MediaType: "text/markdown", ContentHash: "vectors", Status: "ready", ParseReport: map[string]any{}, CreatedAt: time.Now().UTC()}
	units := []store.ContentUnitRecord{
		{Heading: "Relevant", Body: "optimization", UnitType: "text", Locator: map[string]any{"paragraph": 1}, Quality: 1, Status: "ready", Embedding: []float64{1, 0}},
		{Heading: "Other", Body: "history", UnitType: "text", Locator: map[string]any{"paragraph": 2}, Quality: 1, Status: "ready", Embedding: []float64{0, 1}},
	}
	if err = database.SaveDocument(context.Background(), document, units); err != nil {
		t.Fatal(err)
	}
	hits, err := NewSQLiteVectors(database, fixedEmbedder{vector: []float64{.9, .1}}, false).Search(context.Background(), library.ID, "query", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].Score <= hits[1].Score {
		t.Fatalf("unexpected vector ranking: %#v", hits)
	}
	loaded, err := database.ContentUnitsByIDs(context.Background(), []string{hits[0].UnitID})
	if err != nil {
		t.Fatal(err)
	}
	if loaded[hits[0].UnitID].Heading != "Relevant" {
		t.Fatalf("wrong top vector hit: %#v", loaded)
	}
}

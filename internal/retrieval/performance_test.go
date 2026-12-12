package retrieval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

func TestWarmSearchPerformance100k(t *testing.T) {
	if os.Getenv("COURSE_GENERATOR_PERF") != "1" {
		t.Skip("set COURSE_GENERATOR_PERF=1 to run the 100k-unit performance gate")
	}
	database, err := store.Open(filepath.Join(t.TempDir(), "performance.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := context.Background()
	_, err = database.DB().ExecContext(ctx, `INSERT INTO libraries(id,name,origin,status) VALUES('library','Performance','local','ready'); INSERT INTO documents(id,library_id,title,stored_path,media_type,content_hash,status) VALUES('document','library','Performance source','source.md','text/markdown','hash','ready')`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := database.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	unitStatement, err := tx.PrepareContext(ctx, `INSERT INTO content_units(id,library_id,document_id,order_index,unit_type,heading,body,locator,excerpt_hash,status) VALUES(?,'library','document',?,'page','Gradient descent','Gradient descent learning rate evidence','{}',?,'ready')`)
	if err != nil {
		t.Fatal(err)
	}
	ftsStatement, err := tx.PrepareContext(ctx, `INSERT INTO content_units_fts(unit_id,library_id,heading,body) VALUES(?,'library','Gradient descent','Gradient descent learning rate evidence')`)
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 100_000; index++ {
		id := fmt.Sprintf("unit-%06d", index)
		if _, err = unitStatement.ExecContext(ctx, id, index, id); err != nil {
			t.Fatal(err)
		}
		if _, err = ftsStatement.ExecContext(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	unitStatement.Close()
	ftsStatement.Close()
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	retriever := New(database, nil)
	if _, err = retriever.Retrieve(ctx, "library", "gradient learning rate", 20, 4); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	result, err := retriever.Retrieve(ctx, "library", "gradient learning rate", 20, 4)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Evidence) != 20 {
		t.Fatalf("expected 20 results, got %d", len(result.Evidence))
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("warm 100k-unit query took %s, limit is 300ms", elapsed)
	}
}

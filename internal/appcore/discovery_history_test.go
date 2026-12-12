package appcore

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestDiscoveryResumeAfterRestartPreservesAdaptiveProgress(t *testing.T) {
	root := t.TempDir()
	options := Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")}
	core, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Resume"})
	if err != nil {
		t.Fatal(err)
	}
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO discovery_sessions(id,goal,library_id,status,selected_title_id,duration_minutes,created_at,updated_at) VALUES('s','Learn gradients',?,'diagnostic','t',75,'2026-09-01T00:00:00Z','2026-09-01T00:00:00Z')`, []any{library.ID}},
		{`INSERT INTO title_candidates(id,session_id,title,score,order_index) VALUES('t','s','Gradients',.9,0)`, nil},
		{`INSERT INTO concepts(id,library_id,name,normalized_name) VALUES('a',?,'Gradient','gradient'),('b',?,'Learning rate','learning rate')`, []any{library.ID, library.ID}},
		{`INSERT INTO discovery_concepts(session_id,concept_id,order_index) VALUES('s','a',0),('s','b',1)`, nil},
		{`INSERT INTO diagnostics(id,session_id,status,item_ids,created_at) VALUES('d','s','active','["a1","a2","a3","b1","b2","b3"]','2026-09-01T00:00:00Z')`, nil},
	}
	for _, statement := range statements {
		if _, err = core.store.DB().Exec(statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, concept := range []string{"a", "b"} {
		for n := 1; n <= 3; n++ {
			id := fmt.Sprintf("%s%d", concept, n)
			_, err = core.store.DB().Exec(`INSERT INTO assessment_items(id,library_id,item_type,stem,options,answer,concept_ids) VALUES(?,?,'single_choice',?,'["Left","Right"]','"B"',?)`, id, library.ID, id, `["`+concept+`"]`)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for id, confidence := range map[string]float64{"a1": .95, "a2": .95, "b1": .6} {
		if _, err = core.store.DB().Exec(`INSERT INTO responses(id,diagnostic_id,item_id,confidence) VALUES(?,'d',?,?)`, "r-"+id, id, confidence); err != nil {
			t.Fatal(err)
		}
	}
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	core, err = New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	// No model is configured: recovery must be a local read, not regeneration.
	progress, err := core.ResumeDiscovery(ctx, "s")
	if err != nil {
		t.Fatal(err)
	}
	if progress.Duration != 75 || progress.SelectedTitleID != "t" || len(progress.Session.Titles) != 1 || len(progress.Session.Concepts) != 2 || progress.Diagnostic == nil {
		t.Fatalf("lost discovery progress: %#v", progress)
	}
	diagnostic := progress.Diagnostic
	if !reflect.DeepEqual(diagnostic.AnsweredItemIDs, []string{"a1", "a2", "b1"}) || !reflect.DeepEqual(diagnostic.PendingItemIDs, []string{"b2", "b3"}) {
		t.Fatalf("answered or early-stopped items reappeared: %#v", diagnostic)
	}
	publicJSON, err := json.Marshal(diagnostic)
	if err != nil || strings.Contains(string(publicJSON), `"answer":`) {
		t.Fatalf("answer key leaked: %s %v", publicJSON, err)
	}
	sessions, err := core.ListDiscoveries(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].ID != "s" {
		t.Fatalf("history missing: %#v %v", sessions, err)
	}
	if _, err = core.store.DB().Exec(`UPDATE diagnostics SET status='completed' WHERE id='d'`); err != nil {
		t.Fatal(err)
	}
	completed, err := core.ResumeDiscovery(ctx, "s")
	if err != nil || completed.Diagnostic.Status != "completed" || len(completed.Diagnostic.PendingItemIDs) != 0 {
		t.Fatalf("completed diagnostic was reopened: %#v %v", completed, err)
	}
	if _, err = core.ResumeDiscovery(ctx, "missing"); err == nil {
		t.Fatal("missing session was accepted")
	}
}

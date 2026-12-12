package appcore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestLearningMapScanFailureReleasesSingleConnection(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy"), Credentials: &isolatedCredential{}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	// Keep this context alive while checking subsequent database operations.
	// Cancelling it early could release a leaked cursor and hide the regression.
	mapContext, cancelMap := context.WithCancel(context.Background())
	defer cancelMap()
	library, err := core.CreateLibrary(mapContext, domain.CreateLibraryInput{Name: "Legacy map recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.Database().ExecContext(mapContext, `INSERT INTO concepts(id,library_id,name,normalized_name) VALUES('bad-legacy-concept',?,'Bad legacy concept','bad legacy concept'),('valid-concept',?,'Valid concept','valid concept')`, library.ID, library.ID); err != nil {
		t.Fatal(err)
	}
	// SQLite's legacy table is not STRICT: a historic malformed text value can
	// occupy the REAL column and fail scanning into the Go probability field.
	if _, err := core.Database().ExecContext(mapContext, `INSERT INTO mastery_states(concept_id,probability) VALUES('bad-legacy-concept','legacy-invalid-probability')`); err != nil {
		t.Fatal(err)
	}
	if maximum := core.Database().Stats().MaxOpenConnections; maximum != 1 {
		t.Fatalf("regression requires the production single connection, got %d", maximum)
	}
	if _, err := core.GetLearningMap(mapContext); err == nil || !strings.Contains(err.Error(), "legacy-invalid-probability") {
		t.Fatalf("expected the malformed legacy value to fail scanning: %v", err)
	}
	if inUse := core.Database().Stats().InUse; inUse != 0 {
		t.Fatalf("failed map scan retained %d database connections", inUse)
	}
	recoveryContext, cancelRecovery := context.WithTimeout(context.Background(), time.Second)
	defer cancelRecovery()
	if _, err := core.Database().ExecContext(recoveryContext, `UPDATE mastery_states SET probability=.4 WHERE concept_id='bad-legacy-concept'`); err != nil {
		t.Fatalf("scan failure prevented database repair: %v", err)
	}
	if _, err := core.CreateLibrary(recoveryContext, domain.CreateLibraryInput{Name: "Writable after scan failure"}); err != nil {
		t.Fatalf("scan failure prevented later application writes: %v", err)
	}
	learningMap, err := core.GetLearningMap(recoveryContext)
	if err != nil || len(learningMap.Concepts) != 2 {
		t.Fatalf("map could not be read after repairing the legacy value: %#v %v", learningMap, err)
	}
}

package legacy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigratePythonGeneratedLegacyArchive(t *testing.T) {
	source := filepath.Join("..", "..", "testdata", "legacy", "python-92465fd")
	root := t.TempDir()
	copyFixture(t, source, root)
	beforeAgent := fileDigest(t, filepath.Join(root, "agent.db"))
	beforeCourse := fileDigest(t, filepath.Join(root, "course_platform.db"))
	dataDir := filepath.Join(root, "data")
	database := openStore(t, dataDir)
	defer database.Close()
	legacyDB := openLegacyDB(t, filepath.Join(root, "course_platform.db"))
	var tables int
	if err := legacyDB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('course_tenants','course_users','assessment_items','assessment_attempts','item_responses','course_enrollments')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	legacyDB.Close()
	if tables != 6 {
		t.Fatalf("python schema is missing learning tables: %d", tables)
	}
	result, err := Migrate(context.Background(), database, root, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Sessions != 1 || result.AssessmentItems != 1 || result.Diagnostics != 1 || result.Responses != 1 || result.EnrollmentsApplied != 1 || result.EnrollmentsSkipped != 1 {
		t.Fatalf("python archive counts: %#v", result)
	}
	var answer, response, conversation, mode, kept, skipped string
	var correct int
	var probability float64
	if err = database.DB().QueryRow(`SELECT answer FROM assessment_items WHERE id='item-python'`).Scan(&answer); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT response, correct FROM responses WHERE id='response-python'`).Scan(&response, &correct); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT conversation FROM discovery_sessions WHERE id='session-python'`).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT mode FROM learning_plans WHERE id='legacy-plan-course-python'`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT route_state FROM course_pages WHERE id='page-keep'`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT route_state FROM course_pages WHERE id='page-skip'`).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if err = database.DB().QueryRow(`SELECT probability FROM mastery_states WHERE concept_id='concept-grad'`).Scan(&probability); err != nil {
		t.Fatal(err)
	}
	if answer == "" || response == "" || correct != 1 || conversation == "" || conversation == "[]" || mode != "partial" || kept != "selected" || skipped != "skipped" || probability != 0.95 {
		t.Fatalf("python archive mapping mismatch answer=%s response=%s correct=%d conversation=%s mode=%s kept=%s skipped=%s probability=%v", answer, response, correct, conversation, mode, kept, skipped, probability)
	}
	again, err := Migrate(context.Background(), database, root, dataDir)
	if err != nil || again.Status != "already_completed" {
		t.Fatalf("repeat python migration: %#v %v", again, err)
	}
	if fileDigest(t, filepath.Join(root, "agent.db")) != beforeAgent || fileDigest(t, filepath.Join(root, "course_platform.db")) != beforeCourse {
		t.Fatal("migration changed the python-generated source databases")
	}
}

func copyFixture(t *testing.T, source, destination string) {
	t.Helper()
	err := filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(output, input)
		closeErr := output.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		t.Fatal(err)
	}
}

func fileDigest(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

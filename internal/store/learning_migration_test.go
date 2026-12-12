package store

import (
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestLearningMigrationPreservesHistoricalScores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Build a v5 database with actual rows, then reopen through the production
	// migration path. No existing user's database is used by this test.
	if err = goose.Down(s.DB(), "migrations"); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO libraries(id,name,origin,language) VALUES('lib','History','local','en')`,
		`INSERT INTO assessment_items(id,library_id,item_type,stem) VALUES('item','lib','short_answer','Explain')`,
		`INSERT INTO responses(id,item_id,response,score,correct,confidence) VALUES('answer','item','"original answer"',0.75,1,0.99)`,
	}
	for _, sql := range statements {
		if _, err = s.DB().Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var answer, status, version string
	var score, confidence float64
	var correct int
	if err = s.DB().QueryRow(`SELECT response,score,correct,confidence,grading_status,grader_version FROM responses WHERE id='answer'`).Scan(&answer, &score, &correct, &confidence, &status, &version); err != nil {
		t.Fatal(err)
	}
	if answer != `"original answer"` || score != .75 || correct != 1 || confidence != .99 || status != "legacy-unverified" || version != "legacy-unverified" {
		t.Fatalf("history changed: %s %.2f %d %.2f %s %s", answer, score, correct, confidence, status, version)
	}
}

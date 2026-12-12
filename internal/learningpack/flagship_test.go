package learningpack

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

func TestFlagshipMatchesEditablePackage(t *testing.T) {
	p, err := Read(filepath.Join("..", "..", "examples", "sql-foundations"))
	if err != nil {
		t.Fatal(err)
	}
	if p.ContentHash != Flagship().ContentHash {
		t.Fatal("editable and built-in SQL content must have identical hashes")
	}
}

func TestFlagshipRejectsCommonMistakes(t *testing.T) {
	// These statements all run successfully. They must fail on the results,
	// including mistakes that produce exactly the right rows in the example.
	mistakes := map[string][]string{
		"filter_1": {
			"SELECT name FROM people WHERE score > 70",
			"SELECT DISTINCT name FROM people WHERE score >= 70",
		},
		"filter_2": {"SELECT name FROM people WHERE team_id = 1 AND score <= 80"},
		"filter_3": {
			"SELECT name FROM people WHERE score > 60 AND score < 90",
			"SELECT name FROM people WHERE score BETWEEN 60 AND 90",
		},
		"filter_4": {
			"SELECT name FROM people WHERE team_id = 2 AND score > 50",
			"SELECT name FROM people WHERE team_id = 2 AND score IS NOT NULL",
		},
		"filter_5": {"SELECT name FROM people WHERE score <= 60 OR team_id = 3"},
		"nulls_1":  {"SELECT name FROM people WHERE COALESCE(score, 0) = 0"},
		"nulls_2":  {"SELECT name FROM people WHERE score <> 0"},
		"nulls_3":  {"SELECT name FROM people WHERE COALESCE(team_id, 0) = 0"},
		"nulls_4":  {"SELECT name FROM people WHERE score IS NULL"},
		"nulls_5":  {"SELECT name FROM people WHERE team_id IS NULL"},
		"joins_1":  {"SELECT p.name, t.label FROM people p LEFT JOIN teams t ON p.team_id = t.id"},
		"joins_2":  {"SELECT p.name, t.label FROM people p JOIN teams t ON p.team_id = t.id"},
		"joins_3":  {"SELECT name FROM people WHERE team_id IS NULL"},
		"joins_4":  {"SELECT name FROM people WHERE team_id = 2"},
		"joins_5": {
			"SELECT name, score FROM people WHERE team_id = 3",
			"SELECT p.name, p.score FROM people p JOIN teams t ON p.team_id = t.id WHERE t.label = 'Green' AND p.score IS NOT NULL",
		},
		"aggregate_1": {"SELECT COUNT(score) FROM people"},
		"aggregate_2": {"SELECT COUNT(*) FROM people"},
		"aggregate_3": {"SELECT team_id, COUNT(team_id) FROM people GROUP BY team_id"},
		"aggregate_4": {"SELECT team_id, COUNT(*) FROM people GROUP BY team_id"},
		"aggregate_5": {"SELECT team_id, SUM(COALESCE(score, 0)) FROM people GROUP BY team_id"},
		"having_1":    {"SELECT team_id, COUNT(*) FROM people GROUP BY team_id HAVING COUNT(*) > 2"},
		"having_2": {
			"SELECT team_id, COUNT(score) FROM people GROUP BY team_id HAVING COUNT(*) >= 2",
			"SELECT team_id, COUNT(score) FROM people GROUP BY team_id HAVING COUNT(score) > 2",
		},
		"having_3": {"SELECT team_id, SUM(score) FROM people GROUP BY team_id HAVING SUM(score) > 100"},
		"having_4": {"SELECT team_id, AVG(score) FROM people GROUP BY team_id HAVING AVG(score) > 60"},
		"having_5": {
			"SELECT team_id, COUNT(*) FROM people WHERE score > 50 GROUP BY team_id HAVING COUNT(*) >= 2",
			"SELECT team_id, COUNT(*) FROM people WHERE score >= 50 GROUP BY team_id HAVING COUNT(*) > 2",
		},
		"ordering_1": {"SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC"},
		"ordering_2": {"SELECT name FROM people ORDER BY id ASC LIMIT 2"},
		"ordering_3": {"SELECT name FROM people WHERE score IS NOT NULL ORDER BY score ASC LIMIT 3"},
		"ordering_4": {"SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC LIMIT 3"},
		"ordering_5": {"SELECT name FROM people WHERE team_id = 2"},
	}
	for _, q := range Flagship().Questions {
		t.Run(q.ID, func(t *testing.T) {
			if len(mistakes[q.ID]) == 0 {
				t.Fatal("missing counterexample")
			}
			for _, answer := range mistakes[q.ID] {
				grade, err := GradeSQL(context.Background(), q, answer)
				if err != nil || grade.Correct || grade.Status != "verified" || !strings.Contains(grade.Feedback, "结果与任务要求不一致") {
					t.Errorf("expected a result mismatch for %q, got %+v, %v", answer, grade, err)
				}
			}
		})
	}
}

// Reconstruct the old package in tests only. Guard against accidentally
// changing the 1.0.0 fixture as the built-in content evolves.
func flagshipV100(t *testing.T) Package {
	t.Helper()
	p := Flagship()
	p.Version = "1.0.0"
	for i := range p.Questions {
		seed := (i%5)*2 + 1
		f := exampleFixture(seed)
		rows := f.Tables[0].Rows
		rows[0][3], rows[1][3] = 60, 95
		f.Tables[0].Rows = append(rows,
			[]any{10, fmt.Sprintf("Ira_%d", seed), 2, nil},
			[]any{11, fmt.Sprintf("Jay_%d", seed), 3, 60})
		p.Questions[i].Fixtures[1] = f
	}
	p.ContentHash = p.Hash()
	if p.ContentHash != "6b8597ab3306ac0289516d199404d90ddc62484fa2b0b3c69622a41abc8ab91e" {
		t.Fatal("legacy package no longer matches its original digest")
	}
	return p
}

func TestFlagshipUpdatePreservesOriginalResults(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewService(db.DB(), GradeSQL)
	now := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	old, current := flagshipV100(t), Flagship()
	if _, err = s.Install(ctx, old); err != nil {
		t.Fatal(err)
	}
	pre, err := s.Start(ctx, old.ContentHash, "pretest")
	if err != nil {
		t.Fatal(err)
	}
	// An inclusive upper bound slipped through in 1.0.0. It must remain
	// visible on the original assessment without carrying over to 1.0.1.
	const answer = "SELECT name FROM people WHERE team_id = 1 AND score <= 80"
	before, err := s.Submit(ctx, pre.ID, "filter_2", answer, 1120)
	if err != nil || len(before.Responses) != 1 || !before.Responses[0].Correct {
		t.Fatalf("missing historical result: %+v %v", before, err)
	}
	if err := s.MarkRead(ctx, old.ContentHash, "filter"); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	for range 2 {
		if _, err := s.Install(ctx, current); err != nil {
			t.Fatal(err)
		}
	}
	installed, err := s.List(ctx)
	if err != nil || len(installed) != 2 || installed[0].Hash != current.ContentHash || installed[0].Reviewed || installed[0].Stale || installed[1].Hash != old.ContentHash || !installed[1].Stale {
		t.Fatalf("unexpected installed packages: %+v %v", installed, err)
	}
	oldProgress, err := s.Progress(ctx, old.ContentHash)
	if err != nil || !oldProgress.Stale || len(oldProgress.Assessments) != 1 || !reflect.DeepEqual(oldProgress.Assessments[0], before) || !reflect.DeepEqual(oldProgress.ReadSkillIDs, []string{"filter"}) {
		t.Fatalf("old progress changed: %+v %v", oldProgress, err)
	}
	fresh, err := s.Progress(ctx, current.ContentHash)
	if err != nil || fresh.Stale || fresh.Reviewed || len(fresh.ReadSkillIDs) != 0 || len(fresh.Assessments) != 0 {
		t.Fatalf("old progress or trust transferred: %+v %v", fresh, err)
	}
	pre, err = s.Start(ctx, current.ContentHash, "pretest")
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Submit(ctx, pre.ID, "filter_2", answer, 1120)
	if err != nil || len(after.Responses) != 1 || after.Responses[0].Correct {
		t.Fatalf("new assessment missed boundary: %+v %v", after, err)
	}
}

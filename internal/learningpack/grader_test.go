package learningpack

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFlagshipReferenceQueries(t *testing.T) {
	p := Flagship()
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(p.Questions) != 30 || len(p.Skills) != 6 {
		t.Fatal("flagship coverage changed")
	}
	for _, q := range p.Questions {
		t.Run(q.ID, func(t *testing.T) {
			g, err := GradeSQL(context.Background(), q, q.Solution)
			if err != nil || !g.Correct {
				t.Fatalf("reference failed: %+v %v", g, err)
			}
		})
	}
}

func TestSQLResultSemantics(t *testing.T) {
	f := Fixture{Tables: []Table{{Name: "items", Columns: []Column{{"id", "INTEGER"}, {"value", "TEXT"}}, Rows: [][]any{{1, "same"}, {2, "same"}, {3, nil}, {4, "last"}}}}}
	tests := []struct {
		name, expected, actual string
		ordered, correct       bool
	}{
		{"duplicates", "SELECT value FROM items", "SELECT DISTINCT value FROM items", false, false},
		{"null is not empty", "SELECT value FROM items", "SELECT coalesce(value,'') FROM items", false, false},
		{"unordered bag", "SELECT value FROM items ORDER BY id", "SELECT value FROM items ORDER BY id DESC", false, true},
		{"ordered sequence", "SELECT value FROM items ORDER BY id", "SELECT value FROM items ORDER BY id DESC", true, false},
		{"empty results", "SELECT value FROM items WHERE id<0", "SELECT value FROM items WHERE id>99", false, true},
		{"empty column width", "SELECT value FROM items WHERE id<0", "SELECT id,value FROM items WHERE id>99", false, false},
		{"column aliases immaterial", "SELECT value AS label FROM items", "SELECT value FROM items", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := Question{Solution: tc.expected, Ordered: tc.ordered, Fixtures: []Fixture{f, f}}
			g, err := GradeSQL(context.Background(), q, tc.actual)
			if err != nil || g.Correct != tc.correct {
				t.Fatalf("%+v %v", g, err)
			}
		})
	}
	// Independent golden result, not reference-query self-comparison.
	rows, err := query(context.Background(), f, "SELECT COUNT(*), COUNT(value) FROM items", true)
	if err != nil || strings.Join(rows, "|") != "columns:2|[4,3]" {
		t.Fatalf("unexpected counts: %v %v", rows, err)
	}
}

func TestSQLBoundary(t *testing.T) {
	q := Flagship().Questions[0]
	for _, answer := range []string{
		"ATTACH DATABASE 'app.db' AS app", "PRAGMA database_list", "DELETE FROM people", "CREATE TABLE leak(a)",
		"SELECT load_extension('x')", "SELECT readfile('app.db')", "SELECT sqlite_version()", "SELECT name FROM sqlite_master",
		"SELECT name FROM people; SELECT 1", "SELECT randomblob(100000000)", "WITH RECURSIVE x(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM x) SELECT * FROM x",
	} {
		t.Run(answer, func(t *testing.T) {
			g, err := GradeSQL(context.Background(), q, answer)
			if err != nil {
				t.Fatal(err)
			}
			if g.Correct || !strings.Contains(g.Feedback, "未通过") {
				t.Fatalf("unsafe query not rejected: %+v", g)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := GradeSQL(ctx, q, q.Solution); err == nil {
		t.Fatal("cancelled grading must fail")
	}
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	_, err := query(ctx, fixture(0), "SELECT count(*) FROM people a,people b,people c,people d,people e,people f,people g,people h", false)
	if err == nil {
		t.Fatal("expensive query was not interrupted")
	}
}

func TestMultipleDatasetsPreventLiteralAnswer(t *testing.T) {
	p := Flagship()
	q := p.Questions[15] // aggregate_1: counts differ between fixtures
	if q.ID != "aggregate_1" {
		t.Fatal(q.ID)
	}
	g, err := GradeSQL(context.Background(), q, "SELECT 9")
	if err != nil || g.Correct {
		t.Fatalf("single-fixture hardcode passed: %+v %v", g, err)
	}
}

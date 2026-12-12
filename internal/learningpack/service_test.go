package learningpack

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

func TestLifecycleDurabilityReviewAndVersionIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	s := NewService(db.DB(), GradeSQL)
	now := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	p := Flagship()
	summary, err := s.Install(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Reviewed {
		t.Fatal("import must not claim human review")
	}
	hash := p.ContentHash
	if _, err = s.Start(ctx, hash, "posttest"); err == nil {
		t.Fatal("posttest before practice")
	}
	pre, err := s.Start(ctx, hash, "pretest")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := s.Start(ctx, hash, "pretest")
	if pre.ID != again.ID {
		t.Fatal("start not idempotent")
	}
	complete := func(a Assessment) Assessment {
		t.Helper()
		for _, id := range a.ItemIDs {
			var q Question
			for _, v := range p.Questions {
				if v.ID == id {
					q = v
				}
			}
			a, err = s.Submit(ctx, a.ID, id, q.Solution, 100)
			if err != nil {
				t.Fatal(err)
			}
		}
		return a
	}
	pre = complete(pre)
	first := pre.Responses[0]
	again, err = s.Submit(ctx, pre.ID, first.QuestionID, "changed", 0)
	if err != nil || len(again.Responses) != 12 || again.Responses[0].Answer != first.Answer {
		t.Fatal("duplicate overwrote response", err)
	}
	progress, _ := s.Progress(ctx, hash)
	for _, skill := range progress.Skills {
		if !skill.NeedsPractice {
			t.Fatal("unreviewed package skipped skill")
		}
	}
	practice, err := s.Start(ctx, hash, "practice")
	if err != nil {
		t.Fatal(err)
	}
	if len(practice.ItemIDs) != 6 {
		t.Fatal("missing practice")
	}
	if _, err = s.Hint(ctx, practice.ID, practice.ItemIDs[0]); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TryPractice(ctx, pre.ID, pre.ItemIDs[0], "SELECT 1"); err == nil {
		t.Fatal("pretest allowed untracked trial")
	}
	if _, err = s.TryPractice(ctx, practice.ID, practice.ItemIDs[1], "SELECT name FROM people WHERE team_id IS NULL"); err != nil {
		t.Fatal(err)
	}
	if err = s.MarkRead(ctx, hash, "filter"); err != nil {
		t.Fatal(err)
	}
	practice = complete(practice)
	hintFound := false
	for _, r := range practice.Responses {
		if r.QuestionID == practice.ItemIDs[0] {
			hintFound = r.HintUsed
		}
	}
	if !hintFound {
		t.Fatal("hint lost")
	}
	prWithReading, _ := s.Progress(ctx, hash)
	if len(prWithReading.ReadSkillIDs) != 1 {
		t.Fatal("reading status lost")
	}
	post, err := s.Start(ctx, hash, "posttest")
	if err != nil {
		t.Fatal(err)
	}
	post = complete(post)
	expected := now.Add(7 * 24 * time.Hour).Format(timestampLayout)
	if post.DueAt != expected {
		t.Fatal(post.DueAt)
	}
	if _, err = s.Start(ctx, hash, "review_7d"); err == nil {
		t.Fatal("early review accepted")
	}
	db.Close()
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s = NewService(db.DB(), GradeSQL)
	now = now.Add(7 * 24 * time.Hour)
	s.Now = func() time.Time { return now }
	due, err := s.Due(ctx)
	if err != nil || len(due) != 1 {
		t.Fatal("due review not recovered", err)
	}
	review, err := s.Start(ctx, hash, "review_7d")
	if err != nil {
		t.Fatal(err)
	}
	complete(review)
	due, _ = s.Due(ctx)
	if len(due) != 0 {
		t.Fatal("completed review remains due")
	}
	next := p
	next.Version = "1.0.2"
	next.ContentHash = next.Hash()
	if _, err = s.Install(ctx, next); err != nil {
		t.Fatal(err)
	}
	fresh, _ := s.Progress(ctx, next.ContentHash)
	if len(fresh.Assessments) != 0 {
		t.Fatal("old evidence transferred")
	}
	list, _ := s.List(ctx)
	if len(list) != 2 || !list[1].Stale {
		t.Fatal("old version not marked stale", list)
	}
}

func TestReviewedPrerequisitesAndUnavailableGrader(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewService(db.DB(), GradeSQL)
	p := Flagship()
	s.Install(ctx, p)
	if err = s.Review(ctx, p.ContentHash, "test-fixture reviewer"); err != nil {
		t.Fatal(err)
	}
	a, err := s.Start(ctx, p.ContentHash, "pretest")
	if err != nil {
		t.Fatal(err)
	}
	s.Grade = func(context.Context, Question, string) (Grade, error) {
		return Grade{}, fmt.Errorf("worker unavailable")
	}
	if _, err = s.Submit(ctx, a.ID, a.ItemIDs[0], "SELECT 1", 0); err == nil {
		t.Fatal("grader failure accepted")
	}
	saved, _ := s.Assessment(ctx, a.ID)
	if len(saved.Responses) != 0 {
		t.Fatal("grader failure stored a result")
	}
	s.Grade = GradeSQL
	for _, q := range p.Questions {
		if q.Phase != "pretest" {
			continue
		}
		answer := q.Solution
		if q.SkillID == "filter" {
			answer = "SELECT 1"
		}
		if _, err = s.Submit(ctx, a.ID, q.ID, answer, 0); err != nil {
			t.Fatal(err)
		}
	}
	pr, _ := s.Progress(ctx, p.ContentHash)
	for _, r := range pr.Skills {
		if !r.NeedsPractice {
			t.Fatalf("missing prerequisite was skipped: %s", r.ID)
		}
	}
	// A positive control: reviewed, independent evidence really can shorten
	// practice, while the independent posttest still covers every skill.
	p.Version = "1.0.2"
	p.ContentHash = p.Hash()
	if _, err = s.Install(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = s.Review(ctx, p.ContentHash, "test reviewer"); err != nil {
		t.Fatal(err)
	}
	a, err = s.Start(ctx, p.ContentHash, "pretest")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range p.Questions {
		if q.Phase == "pretest" {
			if _, err = s.Submit(ctx, a.ID, q.ID, q.Solution, 10); err != nil {
				t.Fatal(err)
			}
		}
	}
	short, err := s.Start(ctx, p.ContentHash, "practice")
	if err != nil || short.Status != "completed" || len(short.ItemIDs) != 0 {
		t.Fatal("reviewed evidence did not skip practice", err)
	}
	post, err := s.Start(ctx, p.ContentHash, "posttest")
	if err != nil || len(post.ItemIDs) != 6 {
		t.Fatal("shortened practice removed posttest coverage", err)
	}
	if _, err = s.DB.Exec("UPDATE package_responses SET grader_version='previous-grader' WHERE assessment_id=?", a.ID); err != nil {
		t.Fatal(err)
	}
	stale, err := s.Progress(ctx, p.ContentHash)
	if err != nil || !stale.Stale {
		t.Fatal("changed grader did not invalidate evidence", err)
	}
	for _, skill := range stale.Skills {
		if !skill.NeedsPractice {
			t.Fatal("old grader evidence still skipped practice")
		}
	}
}

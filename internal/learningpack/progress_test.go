package learningpack

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

// The grader is deliberately deterministic here: these tests verify evidence
// aggregation, while grader_test.go covers SQL evaluation itself.
func progressFixture(t *testing.T, reviewed bool) (*Service, Package, *time.Time) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := NewService(db.DB(), func(_ context.Context, _ Question, answer string) (Grade, error) {
		return Grade{Correct: answer != "fail", Status: "verified", GraderVersion: GraderVersion, Feedback: "fixture feedback"}, nil
	})
	now := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	p := Flagship()
	if _, err = s.Install(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if reviewed {
		if err = s.Review(context.Background(), p.ContentHash, "fixture reviewer"); err != nil {
			t.Fatal(err)
		}
	}
	return s, p, &now
}

func progressComplete(t *testing.T, s *Service, p Package, phase string, answer func(Question) string) Assessment {
	t.Helper()
	a, err := s.Start(context.Background(), p.ContentHash, phase)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range a.ItemIDs {
		for _, q := range p.Questions {
			if q.ID == id {
				a, err = s.Submit(context.Background(), a.ID, id, answer(q), 10)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return a
}

func progressSkill(t *testing.T, s *Service, hash, id string) (SkillResult, Progress) {
	t.Helper()
	progress, err := s.Progress(context.Background(), hash)
	if err != nil {
		t.Fatal(err)
	}
	for _, skill := range progress.Skills {
		if skill.ID == id {
			return skill, progress
		}
	}
	t.Fatalf("missing skill %s", id)
	return SkillResult{}, progress
}

func TestProgressLaterFailureSupersedesEarlierPass(t *testing.T) {
	s, p, now := progressFixture(t, false)
	ctx := context.Background()
	progressComplete(t, s, p, "pretest", func(Question) string { return "fail" })
	progressComplete(t, s, p, "practice", func(Question) string { return "pass" })
	before, _ := progressSkill(t, s, p.ContentHash, "joins")
	if before.Status != "practice_passed" {
		t.Fatalf("expected independent practice pass, got %+v", before)
	}
	post, err := s.Start(ctx, p.ContentHash, "posttest")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range p.Questions {
		if q.Phase == "posttest" && q.SkillID == "filter" {
			if _, err = s.Hint(ctx, post.ID, q.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	progressComplete(t, s, p, "posttest", func(q Question) string {
		if q.SkillID == "joins" {
			return "fail"
		}
		return "pass"
	})
	joins, _ := progressSkill(t, s, p.ContentHash, "joins")
	if joins.Status != "needs_practice" || !joins.NeedsPractice {
		t.Fatalf("failed posttest retained earlier success: %+v", joins)
	}
	filter, _ := progressSkill(t, s, p.ContentHash, "filter")
	if filter.Status != "posttest_assisted" || !filter.NeedsPractice {
		t.Fatalf("assisted posttest was treated as an independent pass: %+v", filter)
	}
	ordering, _ := progressSkill(t, s, p.ContentHash, "ordering")
	if ordering.Status != "posttest_passed" {
		t.Fatalf("independent posttest lost: %+v", ordering)
	}
	*now = now.Add(7 * 24 * time.Hour)
	review, err := s.Start(ctx, p.ContentHash, "review_7d")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range p.Questions {
		if q.Phase == "review_7d" && q.SkillID == "nulls" {
			if _, err = s.Hint(ctx, review.ID, q.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	progressComplete(t, s, p, "review_7d", func(q Question) string {
		if q.SkillID == "ordering" {
			return "fail"
		}
		return "pass"
	})
	ordering, _ = progressSkill(t, s, p.ContentHash, "ordering")
	if ordering.Status != "needs_practice" || !ordering.NeedsPractice {
		t.Fatalf("failed delayed review retained posttest success: %+v", ordering)
	}
	filter, _ = progressSkill(t, s, p.ContentHash, "filter")
	if filter.Status != "review_passed" {
		t.Fatalf("independent review did not supersede assisted posttest: %+v", filter)
	}
	nulls, _ := progressSkill(t, s, p.ContentHash, "nulls")
	if nulls.Status != "review_assisted" || !nulls.NeedsPractice {
		t.Fatalf("assisted review was treated as an independent pass: %+v", nulls)
	}
	stored, err := s.Assessment(ctx, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, response := range stored.Responses {
		if response.QuestionID == "joins_4" && (response.Answer != "fail" || response.Correct) {
			t.Fatalf("progress changed the original answer: %+v", response)
		}
	}
}

func TestProgressRequiresAllLatestSkillQuestionsToPass(t *testing.T) {
	s, p, _ := progressFixture(t, false)
	for _, q := range p.Questions {
		if q.Phase == "posttest" && q.SkillID == "filter" {
			q.ID = "filter_post_extra"
			p.Questions = append(p.Questions, q)
			break
		}
	}
	p.Version = "1.0.99"
	p.ContentHash = p.Hash()
	ctx := context.Background()
	if _, err := s.Install(ctx, p); err != nil {
		t.Fatal(err)
	}
	progressComplete(t, s, p, "pretest", func(Question) string { return "fail" })
	progressComplete(t, s, p, "practice", func(Question) string { return "pass" })
	post, err := s.Start(ctx, p.ContentHash, "posttest")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Submit(ctx, post.ID, "filter_4", "pass", 10); err != nil {
		t.Fatal(err)
	}
	skill, _ := progressSkill(t, s, p.ContentHash, "filter")
	if skill.Status != "needs_practice" {
		t.Fatalf("partial posttest reused a practice pass: %+v", skill)
	}
	if _, err = s.Submit(ctx, post.ID, "filter_post_extra", "fail", 10); err != nil {
		t.Fatal(err)
	}
	skill, _ = progressSkill(t, s, p.ContentHash, "filter")
	if skill.Status != "needs_practice" || !skill.NeedsPractice {
		t.Fatalf("one correct answer concealed another failure in the same phase: %+v", skill)
	}
}

func TestProgressInvalidLatestEvidenceDoesNotReuseVerifiedHistory(t *testing.T) {
	for _, status := range []string{"unverified", "error", "old-grader", "failed"} {
		t.Run(status, func(t *testing.T) {
			s, p, _ := progressFixture(t, true)
			ctx := context.Background()
			progressComplete(t, s, p, "pretest", func(Question) string { return "pass" })
			practice := progressComplete(t, s, p, "practice", func(Question) string { return "pass" })
			if len(practice.ItemIDs) != 0 {
				t.Fatal("reviewed independent pretest should still shorten practice")
			}
			post := progressComplete(t, s, p, "posttest", func(Question) string { return "pass" })
			var err error
			switch status {
			case "old-grader":
				_, err = s.DB.ExecContext(ctx, "UPDATE package_responses SET grader_version='previous-grader' WHERE assessment_id=? AND question_id='joins_4'", post.ID)
			case "failed":
				_, err = s.DB.ExecContext(ctx, "UPDATE package_responses SET correct=0 WHERE assessment_id=? AND question_id='joins_4'", post.ID)
			default:
				_, err = s.DB.ExecContext(ctx, "UPDATE package_responses SET grading_status=? WHERE assessment_id=? AND question_id='joins_4'", status, post.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			skill, progress := progressSkill(t, s, p.ContentHash, "joins")
			if skill.Status != "needs_practice" || !skill.NeedsPractice {
				t.Fatalf("latest %s result kept an earlier verified status: %+v", status, skill)
			}
			if progress.Stale != (status == "old-grader") {
				t.Fatalf("stale marker changed: %v", progress.Stale)
			}
			stored, err := s.Assessment(ctx, post.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, response := range stored.Responses {
				if response.QuestionID == "joins_4" && response.Answer != "pass" {
					t.Fatalf("aggregation rewrote the historical answer: %+v", response)
				}
			}
		})
	}
}

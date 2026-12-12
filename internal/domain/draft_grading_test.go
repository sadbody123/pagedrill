package domain

import "testing"

func TestGenerationConfidenceCannotVerifyAnswers(t *testing.T) {
	for _, kind := range []string{"single_choice", "short_answer", "numeric"} {
		item := AssessmentItem{ID: "draft", ItemType: kind, Answer: "1", Confidence: 1}
		grade := GradeDraft(item, "1")
		if grade.UpdatesBKT || grade.Confidence != 0 || grade.Status != "unverified" {
			t.Fatalf("generation confidence leaked: %+v", grade)
		}
		prior, count := ApplyResponse(.2, 0, item, grade)
		if prior != .2 || count != 0 {
			t.Fatal("draft changed mastery")
		}
	}
}

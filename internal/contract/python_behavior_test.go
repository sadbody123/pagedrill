package contract

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestPythonFreezeBehaviorMatchesDeterministicGoRules(t *testing.T) {
	var sample struct {
		SourceCommit string `json:"source_commit"`
		BKT          []struct {
			Prior   float64 `json:"prior"`
			Correct bool    `json:"correct"`
			Guess   float64 `json:"guess"`
			Weight  float64 `json:"weight"`
			Python  float64 `json:"python"`
		} `json:"bkt"`
		Guess []struct {
			ItemType    string  `json:"item_type"`
			OptionCount int     `json:"option_count"`
			Python      float64 `json:"python"`
		} `json:"guess"`
		Classify []struct {
			Probability float64 `json:"probability"`
			Python      string  `json:"python"`
		} `json:"classify"`
		LearningPath struct {
			Mode     string   `json:"mode"`
			SlideIDs []string `json:"slide_ids"`
		} `json:"learning_path"`
		Grading []struct {
			ItemType string `json:"item_type"`
			Python   struct {
				Correct bool `json:"correct"`
			} `json:"python"`
		} `json:"grading"`
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "python_behavior.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &sample); err != nil {
		t.Fatal(err)
	}
	if sample.SourceCommit != "92465fd" || len(sample.BKT) != 5 || len(sample.Guess) != 6 {
		t.Fatalf("python behavior sample is incomplete: %#v", sample.SourceCommit)
	}
	for _, item := range sample.BKT {
		got := domain.UpdateBKT(item.Prior, item.Correct, item.Guess, item.Weight, domain.DefaultBKT)
		if math.Abs(got-item.Python) > 1e-6 {
			t.Fatalf("BKT diverged for %#v: go %v", item, got)
		}
	}
	for _, item := range sample.Guess {
		got := domain.GuessProbability(item.ItemType, item.OptionCount)
		if math.Abs(got-item.Python) > 1e-9 {
			t.Fatalf("guess diverged for %s: go %v python %v", item.ItemType, got, item.Python)
		}
	}
	if sample.Classify[0].Python != "mastered" {
		t.Fatal("python no longer classifies 0.96 as mastered")
	}
	if got := domain.MasteryState(sample.Classify[0].Probability, 1, false); got != "review" {
		t.Fatalf("one observation at 0.96 should stay review in Go, got %s", got)
	}
	if got := domain.MasteryState(sample.Classify[0].Probability, 2, false); got != "mastered" {
		t.Fatalf("two observations at 0.96 should be mastered in Go, got %s", got)
	}
	low := domain.Grade(domain.AssessmentItem{ItemType: "short_answer", Answer: "负梯度用于减小损失"}, "负梯度用于减小损失并且学习率控制步长", 0.90)
	if low.Correct {
		t.Fatal("Go exact-match grading accepted a longer short answer that Python scores with a rubric")
	}
	exact := domain.Grade(domain.AssessmentItem{ItemType: "short_answer", Answer: "负梯度用于减小损失"}, "负梯度用于减小损失", 0.90)
	if !exact.Correct || !exact.UpdatesBKT {
		t.Fatalf("exact short answer was not accepted: %#v", exact)
	}
	withheld, evidenceCount := domain.ApplyResponse(0.2, 1, domain.AssessmentItem{ItemType: "single_choice", Options: []string{"A", "B", "C", "D"}}, domain.GradedResponse{Correct: true, Confidence: 0.79, UpdatesBKT: false})
	if withheld != 0.2 || evidenceCount != 1 {
		t.Fatalf("low-confidence grade updated BKT: %v evidence %d", withheld, evidenceCount)
	}
	concepts := map[string]domain.Concept{
		"concept-grad": {ID: "concept-grad", Probability: 0.97, EvidenceCount: 2},
		"concept-rate": {ID: "concept-rate", Probability: 0.40, EvidenceCount: 1},
	}
	route := domain.BuildRoute([]domain.RouteUnit{
		{ID: "page-keep", ConceptIDs: []string{"concept-rate"}, Minutes: 4},
		{ID: "page-skip", ConceptIDs: []string{"concept-grad"}, Minutes: 4},
		{ID: "page-mixed", ConceptIDs: []string{"concept-grad", "concept-rate"}, Minutes: 4},
	}, concepts)
	if len(route.Selected) != 2 || route.Selected[0] != "page-keep" || route.Selected[1] != "page-mixed" || len(route.Skipped) != 1 {
		t.Fatalf("Go route did not match the Python slide selection once evidence is sufficient: %#v", route)
	}
	if sample.LearningPath.Mode != "partial" || len(sample.LearningPath.SlideIDs) != 2 {
		t.Fatalf("unexpected python path: %#v", sample.LearningPath)
	}
}

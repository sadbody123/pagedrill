package domain

import "testing"

func TestMasteryRequiresProbabilityAndEvidence(t *testing.T) {
	if got := MasteryState(0.96, 1, false); got != "review" {
		t.Fatalf("one lucky answer must not skip content: %s", got)
	}
	if got := MasteryState(0.96, 2, false); got != "mastered" {
		t.Fatalf("expected mastered, got %s", got)
	}
	if got := MasteryState(0.96, 3, true); got != "learn" {
		t.Fatalf("forced concepts must remain in the route: %s", got)
	}
}

func TestUpdateBKTMovesInExpectedDirection(t *testing.T) {
	if got := UpdateBKT(0.2, true, 0.25, 1, DefaultBKT); got <= 0.2 {
		t.Fatalf("correct response did not improve mastery: %f", got)
	}
	if got := UpdateBKT(0.8, false, 0.25, 1, DefaultBKT); got >= 0.8 {
		t.Fatalf("incorrect response did not reduce mastery: %f", got)
	}
}

func TestBuildLearningMap(t *testing.T) {
	concepts := []Concept{
		{ID: "a", Probability: 0.96, EvidenceCount: 2},
		{ID: "b", Probability: 0.70, EvidenceCount: 2},
		{ID: "c", Probability: 0.30, EvidenceCount: 1},
	}
	result := BuildLearningMap(concepts)
	if result.Mode != "partial" || result.EstimatedMins != 12 {
		t.Fatalf("unexpected map: %#v", result)
	}
}

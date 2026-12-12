package domain

import "testing"

func TestLowConfidenceGradeDoesNotUpdateMastery(t *testing.T) {
	item := AssessmentItem{ID: "q1", ItemType: "single_choice", Options: []string{"A", "B", "C", "D"}, Answer: "B"}
	graded := Grade(item, "B", 0.79)
	probability, count := ApplyResponse(0.2, 0, item, graded)
	if probability != 0.2 || count != 0 || graded.UpdatesBKT {
		t.Fatalf("low-confidence result updated mastery: %#v %f %d", graded, probability, count)
	}
	graded = Grade(item, "B", 0.95)
	probability, count = ApplyResponse(0.2, 0, item, graded)
	if probability <= 0.2 || count != 1 {
		t.Fatalf("reliable result did not update mastery: %f %d", probability, count)
	}
}

func TestDiagnosticStopsPerConceptAndGlobally(t *testing.T) {
	progress := DiagnosticProgress{Concepts: map[string]ConceptEvidence{}}
	for index := 0; index < 2; index++ {
		progress.Record([]string{"gradient"}, GradedResponse{Correct: true, UpdatesBKT: true})
	}
	if progress.ShouldAsk("gradient") {
		t.Fatal("concept should stop after two reliable observations")
	}
	if !progress.ShouldAsk("regularization") {
		t.Fatal("untested concept should remain eligible")
	}
	progress.Asked = MaxDiagnosticItems
	if progress.ShouldAsk("regularization") {
		t.Fatal("diagnostic must stop at global cap")
	}
}

func TestBuildRouteKeepsMixedAndForcedConceptPages(t *testing.T) {
	concepts := map[string]Concept{
		"known":  {ID: "known", Probability: 0.95, EvidenceCount: 2},
		"weak":   {ID: "weak", Probability: 0.4, EvidenceCount: 1},
		"forced": {ID: "forced", Probability: 0.98, EvidenceCount: 3, Forced: true},
	}
	units := []RouteUnit{{ID: "known-only", ConceptIDs: []string{"known"}, Minutes: 4}, {ID: "mixed", ConceptIDs: []string{"known", "weak"}, Minutes: 8}, {ID: "forced", ConceptIDs: []string{"forced"}, Minutes: 5}}
	route := BuildRoute(units, concepts)
	if len(route.Skipped) != 1 || route.Skipped[0] != "known-only" {
		t.Fatalf("unexpected skipped units: %#v", route)
	}
	if len(route.Selected) != 2 || route.EstimatedMinutes != 13 {
		t.Fatalf("mixed or forced page disappeared: %#v", route)
	}
}

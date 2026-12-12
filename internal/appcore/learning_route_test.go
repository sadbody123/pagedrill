package appcore

import (
	"errors"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/workflow"
)

func TestCompleteCourseConceptPagesKeepsRecoverableEvidence(t *testing.T) {
	concepts := map[string]domain.Concept{
		"known":   {ID: "known", Name: "已生成", EvidenceUnitIDs: []string{"unit-1"}},
		"missing": {ID: "missing", Name: "待补齐", Description: "阅读原文中的定义", EvidenceUnitIDs: []string{"unit-2"}},
	}
	evidence := map[string]domain.EvidenceRef{
		"unit-1": {ContentUnitID: "unit-1", Excerpt: "第一段"},
		"unit-2": {ContentUnitID: "unit-2", Excerpt: "第二段"},
	}
	output := workflow.CourseOutput{Pages: []workflow.CoursePage{{Title: "已生成", ConceptIDs: []string{"known"}, EvidenceUnitIDs: []string{"unit-1"}}}}
	completed, err := completeCourseConceptPages(output, concepts, evidence)
	if err != nil {
		t.Fatal(err)
	}
	if len(completed.Pages) != 2 || completed.Pages[1].Title != "待补齐 · 证据回看" || completed.Pages[1].EvidenceUnitIDs[0] != "unit-2" {
		t.Fatalf("missing concept did not retain a grounded reserve page: %#v", completed)
	}
	delete(evidence, "unit-2")
	_, err = completeCourseConceptPages(output, concepts, evidence)
	var appError *domain.AppError
	if !errors.As(err, &appError) || appError.Code != "INSUFFICIENT_CONCEPT_EVIDENCE" {
		t.Fatalf("missing concept evidence was not surfaced: %v", err)
	}
	evidence["unit-2"] = domain.EvidenceRef{ContentUnitID: "unit-2", Excerpt: "  "}
	_, err = completeCourseConceptPages(output, concepts, evidence)
	if !errors.As(err, &appError) || appError.Code != "INSUFFICIENT_CONCEPT_EVIDENCE" {
		t.Fatalf("empty concept evidence was not surfaced: %v", err)
	}
}

func TestCoursePageRouteStateRetainsMixedConcepts(t *testing.T) {
	concepts := map[string]domain.Concept{
		"mastered": {ID: "mastered", Probability: .95, EvidenceCount: 2},
		"learning": {ID: "learning", Probability: .3, EvidenceCount: 1},
	}
	if got := coursePageRouteState([]string{"mastered"}, concepts); got != "skipped" {
		t.Fatalf("mastered page should be skipped: %s", got)
	}
	if got := coursePageRouteState([]string{"mastered", "learning"}, concepts); got != "selected" {
		t.Fatalf("mixed concept page should remain: %s", got)
	}
	concept := concepts["mastered"]
	concept.Forced = true
	concepts["mastered"] = concept
	if got := coursePageRouteState([]string{"mastered"}, concepts); got != "selected" {
		t.Fatalf("forced concept page should be restored: %s", got)
	}
}

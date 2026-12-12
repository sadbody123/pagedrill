package domain

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	MinimumGradingConfidence = 0.80
	MaxDiagnosticItems       = 12
	MaxItemsPerConcept       = 3
	EarlyStopEvidence        = 2
)

type AssessmentItem struct {
	ID         string         `json:"id"`
	ItemType   string         `json:"item_type"`
	Stem       string         `json:"stem"`
	Options    []string       `json:"options,omitempty"`
	Answer     any            `json:"answer"`
	ConceptIDs []string       `json:"concept_ids"`
	Evidence   []EvidenceRef  `json:"evidence_refs"`
	Difficulty float64        `json:"difficulty"`
	Confidence float64        `json:"confidence"`
	Metadata   map[string]any `json:"metadata,omitempty"`
}

type GradedResponse struct {
	ItemID        string  `json:"item_id"`
	Correct       bool    `json:"correct"`
	Score         float64 `json:"score"`
	Confidence    float64 `json:"confidence"`
	UpdatesBKT    bool    `json:"updates_bkt"`
	Explanation   string  `json:"explanation"`
	Status        string  `json:"status"`
	GraderVersion string  `json:"grader_version"`
}

// GradeDraft reports mechanical agreement with an unreviewed generated key.
// Generation confidence is not evidence that the learner's answer is correct.
func GradeDraft(item AssessmentItem, response any) GradedResponse {
	g := Grade(item, response, 0)
	g.Status = "unverified"
	g.GraderVersion = "draft-match-v1"
	g.Explanation = "仅与未审核的参考答案比较，不更新掌握度或自动跳过。简答需要人工复核。"
	return g
}

type ConceptEvidence struct {
	Asked    int `json:"asked"`
	Reliable int `json:"reliable"`
	Correct  int `json:"correct"`
}

type DiagnosticProgress struct {
	Asked    int                        `json:"asked"`
	Concepts map[string]ConceptEvidence `json:"concepts"`
}

func Grade(item AssessmentItem, response any, confidence float64) GradedResponse {
	correct := false
	switch item.ItemType {
	case "single_choice", "true_false", "short_answer":
		correct = normalize(response) == normalize(item.Answer)
	case "numeric":
		expected, expectedOK := number(item.Answer)
		actual, actualOK := number(response)
		tolerance := 0.000001
		if value, ok := item.Metadata["tolerance"].(float64); ok && value >= 0 {
			tolerance = value
		}
		correct = expectedOK && actualOK && math.Abs(expected-actual) <= tolerance
	case "multiple_choice":
		correct = strings.Join(normalizeList(response), "\x00") == strings.Join(normalizeList(item.Answer), "\x00")
	}
	confidence = clamp(confidence, 0, 1)
	return GradedResponse{ItemID: item.ID, Correct: correct, Score: boolScore(correct), Confidence: confidence, UpdatesBKT: confidence >= MinimumGradingConfidence}
}

func (p DiagnosticProgress) ShouldAsk(conceptID string) bool {
	if p.Asked >= MaxDiagnosticItems {
		return false
	}
	evidence := p.Concepts[conceptID]
	return evidence.Asked < MaxItemsPerConcept && evidence.Reliable < EarlyStopEvidence
}

func (p *DiagnosticProgress) Record(conceptIDs []string, response GradedResponse) {
	if p.Concepts == nil {
		p.Concepts = map[string]ConceptEvidence{}
	}
	p.Asked++
	for _, conceptID := range conceptIDs {
		evidence := p.Concepts[conceptID]
		evidence.Asked++
		if response.UpdatesBKT {
			evidence.Reliable++
			if response.Correct {
				evidence.Correct++
			}
		}
		p.Concepts[conceptID] = evidence
	}
}

func ApplyResponse(prior float64, evidenceCount int, item AssessmentItem, response GradedResponse) (float64, int) {
	if !response.UpdatesBKT {
		return prior, evidenceCount
	}
	guess := GuessProbability(item.ItemType, len(item.Options))
	return UpdateBKT(prior, response.Correct, guess, response.Confidence, DefaultBKT), evidenceCount + 1
}

type RouteUnit struct {
	ID         string   `json:"id"`
	ConceptIDs []string `json:"concept_ids"`
	Minutes    int      `json:"minutes"`
}
type LearningRoute struct {
	Selected         []string `json:"selected_unit_ids"`
	Skipped          []string `json:"skipped_unit_ids"`
	EstimatedMinutes int      `json:"estimated_minutes"`
}

func BuildRoute(units []RouteUnit, concepts map[string]Concept) LearningRoute {
	var route LearningRoute
	for _, unit := range units {
		keep := len(unit.ConceptIDs) == 0
		for _, id := range unit.ConceptIDs {
			concept, ok := concepts[id]
			if !ok || MasteryState(concept.Probability, concept.EvidenceCount, concept.Forced) != "mastered" {
				keep = true
				break
			}
		}
		if keep {
			route.Selected = append(route.Selected, unit.ID)
			route.EstimatedMinutes += unit.Minutes
		} else {
			route.Skipped = append(route.Skipped, unit.ID)
		}
	}
	return route
}

func normalize(value any) string {
	return strings.ToLower(strings.TrimSpace(strings.Join(strings.Fields(toString(value)), " ")))
}
func normalizeList(value any) []string {
	var result []string
	switch typed := value.(type) {
	case []string:
		result = append(result, typed...)
	case []any:
		for _, item := range typed {
			result = append(result, toString(item))
		}
	default:
		result = []string{toString(value)}
	}
	for index := range result {
		result[index] = normalize(result[index])
	}
	sort.Strings(result)
	return result
}
func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}
func number(value any) (float64, bool) {
	result, err := strconv.ParseFloat(normalize(value), 64)
	return result, err == nil
}
func boolScore(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

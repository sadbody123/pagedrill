package domain

import "math"

const (
	MasteryThreshold = 0.90
	ReviewThreshold  = 0.65
	MinSkipEvidence  = 2
)

type BKTParameters struct {
	Learn float64
	Slip  float64
}

var DefaultBKT = BKTParameters{Learn: 0.15, Slip: 0.10}

func GuessProbability(itemType string, optionCount int) float64 {
	switch itemType {
	case "true_false":
		return 0.50
	case "single_choice":
		if optionCount > 1 {
			return 1 / float64(optionCount)
		}
	case "multiple_choice", "numeric", "short_answer":
		return 0.05
	}
	return 0.20
}

func UpdateBKT(prior float64, correct bool, guess, evidenceWeight float64, params BKTParameters) float64 {
	prior = clamp(prior, 0.001, 0.999)
	guess = clamp(guess, 0.001, 0.999)
	var posterior float64
	if correct {
		posterior = prior * (1 - params.Slip) / (prior*(1-params.Slip) + (1-prior)*guess)
	} else {
		posterior = prior * params.Slip / (prior*params.Slip + (1-prior)*(1-guess))
	}
	learned := posterior + (1-posterior)*params.Learn
	result := prior + (learned-prior)*clamp(evidenceWeight, 0, 1)
	return math.Round(result*1_000_000) / 1_000_000
}

func MasteryState(probability float64, evidenceCount int, forced bool) string {
	if forced {
		return "learn"
	}
	if probability >= MasteryThreshold && evidenceCount >= MinSkipEvidence {
		return "mastered"
	}
	if probability >= ReviewThreshold {
		return "review"
	}
	return "learn"
}

func BuildLearningMap(concepts []Concept) LearningMap {
	if len(concepts) == 0 {
		return LearningMap{Mode: "empty"}
	}
	mastered := 0
	estimated := 0
	for index := range concepts {
		concepts[index].State = MasteryState(concepts[index].Probability, concepts[index].EvidenceCount, concepts[index].Forced)
		switch concepts[index].State {
		case "mastered":
			mastered++
		case "review":
			estimated += 4
		default:
			estimated += 8
		}
	}
	ratio := float64(mastered) / float64(len(concepts))
	mode := "full"
	if mastered == len(concepts) {
		mode = "review"
	} else if mastered > 0 {
		mode = "partial"
	}
	return LearningMap{
		Concepts:      concepts,
		MasteredRatio: math.Round(ratio*10_000) / 10_000,
		Mode:          mode,
		EstimatedMins: estimated,
	}
}

func clamp(value, minValue, maxValue float64) float64 {
	return math.Min(maxValue, math.Max(minValue, value))
}

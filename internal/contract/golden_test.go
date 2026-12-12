package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrationGoldenContractsAreValidJSON(t *testing.T) {
	files := []string{"titles.json", "rag.json", "course.json", "assessment.json", "bkt.json", "pptx.json", "protocol.json"}
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var value map[string]any
		if err = json.Unmarshal(data, &value); err != nil || len(value) == 0 {
			t.Fatalf("invalid golden contract %s: %v", name, err)
		}
	}
}

func TestGoldenMasteryAndProtocolInvariants(t *testing.T) {
	var bkt struct {
		Parameters struct {
			Learn float64 `json:"learn"`
			Slip  float64 `json:"slip"`
		} `json:"parameters"`
		MinimumConfidence float64 `json:"minimum_grading_confidence"`
		MinimumEvidence   int     `json:"minimum_skip_evidence"`
	}
	readGolden(t, "bkt.json", &bkt)
	if bkt.Parameters.Learn != 0.15 || bkt.Parameters.Slip != 0.10 || bkt.MinimumConfidence != 0.80 || bkt.MinimumEvidence != 2 {
		t.Fatalf("mastery contract drifted: %#v", bkt)
	}
	var protocol struct {
		Desktop struct {
			Services  []string `json:"services"`
			JobEvents []string `json:"job_events"`
		} `json:"desktop"`
	}
	readGolden(t, "protocol.json", &protocol)
	if len(protocol.Desktop.Services) != 9 || len(protocol.Desktop.JobEvents) != 4 {
		t.Fatalf("desktop contract drifted: %#v", protocol.Desktop)
	}
}

func readGolden(t *testing.T, name string, target any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", name))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

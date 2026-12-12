package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelpListsDesktopAutomationCommands(t *testing.T) {
	var output bytes.Buffer
	if err := Run([]string{"--help"}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"PageDrill CLI", "doctor", "import", "catalog sync", "generate", "backup export", "backup import"} {
		if !strings.Contains(output.String(), command) {
			t.Fatalf("help omitted %q", command)
		}
	}
}

func TestDoctorReturnsJSON(t *testing.T) {
	t.Setenv("COURSE_GENERATOR_DATA_DIR", filepath.Join(t.TempDir(), "app"))
	t.Setenv("COURSE_GENERATOR_LEGACY_DIR", filepath.Join(t.TempDir(), "legacy"))
	var output bytes.Buffer
	if err := Run([]string{"doctor"}, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["ok"] != true || result["fts5"] != true {
		t.Fatalf("unexpected doctor result: %#v", result)
	}
}

func TestGenerateCourseModeRequiresBothIdentifiers(t *testing.T) {
	t.Setenv("COURSE_GENERATOR_DATA_DIR", filepath.Join(t.TempDir(), "app"))
	t.Setenv("COURSE_GENERATOR_LEGACY_DIR", filepath.Join(t.TempDir(), "legacy"))
	err := Run([]string{"generate", "--session", "session-only"}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("generate accepted a session without a diagnostic")
	}
	var output bytes.Buffer
	if writeErr := WriteError(&output, err); writeErr != nil {
		t.Fatal(writeErr)
	}
	var result struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal(output.Bytes(), &result); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if result.OK || result.Error.Code != "INVALID_COURSE_REQUEST" {
		t.Fatalf("unexpected error payload: %#v", result)
	}
}

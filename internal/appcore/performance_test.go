package appcore

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestColdStartPerformance(t *testing.T) {
	if os.Getenv("COURSE_GENERATOR_PERF") != "1" {
		t.Skip("set COURSE_GENERATOR_PERF=1 to run the startup performance gate")
	}
	root := t.TempDir()
	started := time.Now()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("cold startup took %s, limit is 3s", elapsed)
	}
}

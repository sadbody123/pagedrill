package ocr

import (
	"context"
	"testing"
)

func TestExecutableRejectsRelativePath(t *testing.T) {
	_, err := (Executable{Path: "ocr"}).Recognize(context.Background(), "lesson.pdf", []int{1})
	if err == nil || err.Error() != "ocr_executable_must_be_absolute" {
		t.Fatalf("unexpected error: %v", err)
	}
}

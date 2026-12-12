package appcore

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestListCoursesReleasesCursorBeforeLoadingPagesOnSingleConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy"), Credentials: &isolatedCredential{}})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	setupContext, cancelSetup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelSetup()
	library, err := core.CreateLibrary(setupContext, domain.CreateLibraryInput{Name: "Course list regression", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for index := 0; index < 4; index++ {
		path := filepath.Join(root, fmt.Sprintf("source-%d.md", index))
		if err := os.WriteFile(path, []byte(fmt.Sprintf("# 梯度下降\n\n梯度下降通过负梯度更新参数。学习率控制第 %d 个证据页的步长。", index)), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if imported, err := core.ImportSourcesSync(setupContext, domain.ImportSourcesInput{LibraryID: library.ID, Paths: paths}); err != nil || imported.Imported != 4 {
		t.Fatalf("fixture source import failed: %#v %v", imported, err)
	}
	if err := core.SaveSettings(setupContext, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "explicit-course-list-fixture", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	var generated []domain.CourseRecord
	for index := 0; index < 2; index++ {
		session, err := core.StartDiscovery(setupContext, domain.DiscoveryInput{Goal: "理解梯度下降和学习率", LibraryID: library.ID, Language: "zh", Duration: 45})
		if err != nil {
			t.Fatal(err)
		}
		diagnostic, err := core.StartDiagnostic(setupContext, session.ID, session.Titles[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range diagnostic.Items {
			if _, err := core.SubmitResponse(setupContext, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: item.ID, Response: "B"}); err != nil {
				t.Fatal(err)
			}
		}
		course, err := core.GenerateCourse(setupContext, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: diagnostic.ID})
		if err != nil || len(course.Pages) != 2 || course.PPTXPath == "" {
			t.Fatalf("fixture did not generate a complete course: %#v %v", course, err)
		}
		created := time.Date(2026, time.October, 20+index, 12, 0, 0, 0, time.UTC)
		course.CreatedAt = created.Format(time.RFC3339Nano)
		if _, err := core.Database().ExecContext(setupContext, `UPDATE courses SET created_at=? WHERE id=?`, course.CreatedAt, course.ID); err != nil {
			t.Fatal(err)
		}
		for _, page := range course.Pages {
			if len(page.Evidence) == 0 || page.Evidence[0].Body == "" {
				t.Fatal("generated course lacks source evidence")
			}
			// Require ListCourses to hydrate old records too, exercising the
			// nested page -> source reads after both outer cursors are closed.
			refs := append([]domain.EvidenceRef(nil), page.Evidence...)
			for index := range refs {
				refs[index].Body = ""
			}
			encoded, _ := json.Marshal(refs)
			if _, err := core.Database().ExecContext(setupContext, `UPDATE course_pages SET evidence_refs=? WHERE id=?`, string(encoded), page.ID); err != nil {
				t.Fatal(err)
			}
		}
		deck, err := zip.OpenReader(course.PPTXPath)
		if err != nil || len(deck.File) == 0 {
			t.Fatalf("generated PPTX is not readable: %v", err)
		}
		_ = deck.Close()
		generated = append(generated, course)
	}
	if maximum := core.Database().Stats().MaxOpenConnections; maximum != 1 {
		t.Fatalf("the regression must use the production single connection, got %d", maximum)
	}
	listContext, cancelList := context.WithTimeout(context.Background(), time.Second)
	defer cancelList()
	courses, err := core.ListCourses(listContext)
	if err != nil {
		t.Fatalf("listing two courses blocked on its own cursor: %v", err)
	}
	want := []domain.CourseRecord{generated[1], generated[0]}
	if !reflect.DeepEqual(courses, want) {
		t.Fatalf("list lost descending order, pages, evidence or PPTX metadata:\n got %#v\nwant %#v", courses, want)
	}
	// Cancellation must also release the connection for subsequent reads/writes.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := core.ListCourses(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled list returned an unexpected error: %v", err)
	}
	afterContext, cancelAfter := context.WithTimeout(context.Background(), time.Second)
	defer cancelAfter()
	if _, err := core.CreateLibrary(afterContext, domain.CreateLibraryInput{Name: "Still writable"}); err != nil {
		t.Fatalf("database connection was retained after ListCourses: %v", err)
	}
	var count int
	if err := core.Database().QueryRowContext(afterContext, `SELECT COUNT(*) FROM courses`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("database was not usable after listing: count=%d err=%v", count, err)
	}
}

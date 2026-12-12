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
	"strings"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestStudentJourneyFromSourcesToPersonalizedPPTX(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "机器学习", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for index := 1; index <= 4; index++ {
		path := filepath.Join(root, "lesson-"+string(rune('0'+index))+".md")
		body := "# 梯度下降\n\n梯度下降通过负梯度更新参数。学习率控制第 " + string(rune('0'+index)) + " 个证据页的步长。"
		if err = os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if result, err := core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: library.ID, Paths: paths}); err != nil || result.Imported != 4 {
		t.Fatalf("import failed: %#v %v", result, err)
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "fake", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	session, err := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: "理解梯度下降和学习率", LibraryID: library.ID, Language: "zh", Duration: 45})
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Titles) != 3 || len(session.Concepts) != 1 {
		t.Fatalf("discovery incomplete: %#v", session)
	}
	diagnostic, err := core.StartDiagnostic(ctx, session.ID, session.Titles[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostic.Items) != 2 {
		t.Fatalf("unexpected diagnostic: %#v", diagnostic)
	}
	var last domain.ResponseResult
	for _, item := range diagnostic.Items {
		result, submitErr := core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: item.ID, Response: "B", DurationMS: 800})
		if submitErr != nil {
			t.Fatal(submitErr)
		}
		if !result.Grade.Correct {
			t.Fatalf("correct answer rejected: %#v", result)
		}
		last = result
	}
	if !last.DiagnosticComplete {
		t.Fatal("diagnostic did not stop after two reliable observations")
	}
	conceptID := session.Concepts[0].ID
	var before float64
	_ = core.store.DB().QueryRow(`SELECT probability FROM mastery_states WHERE concept_id=?`, conceptID).Scan(&before)
	if _, err = core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: diagnostic.Items[0].ID, Response: "B"}); err != nil {
		t.Fatal(err)
	}
	var after float64
	_ = core.store.DB().QueryRow(`SELECT probability FROM mastery_states WHERE concept_id=?`, conceptID).Scan(&after)
	if before != after {
		t.Fatalf("duplicate response changed mastery: %f -> %f", before, after)
	}
	if _, err = core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: "missing-item", Response: "B"}); err == nil {
		t.Fatal("completed diagnostic accepted a new item")
	}
	course, err := core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: diagnostic.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(course.Pages) != 2 || course.PPTXPath == "" {
		t.Fatalf("course incomplete: %#v", course)
	}
	draft, err := core.CoursePackage(ctx, course.ID)
	if err != nil {
		t.Fatal("course draft export", err)
	}
	if len(draft.Skills) != 2 || draft.License != "private-no-redistribution" {
		t.Fatal("draft lost content or permissions")
	}
	encodedDraft, _ := json.Marshal(draft)
	if strings.Contains(string(encodedDraft), root) || strings.Contains(string(encodedDraft), "asset_path") {
		t.Fatal("machine paths leaked in portable draft")
	}
	for _, q := range draft.Questions {
		if q.Kind != "self_check" {
			t.Fatal("generated draft claims deterministic grading")
		}
	}
	if last.Grade.UpdatesBKT || last.Grade.Status != "unverified" {
		t.Fatal("draft grading promoted to verified mastery")
	}
	if course.Pages[0].Evidence[0].Body == "" || !strings.Contains(course.Pages[0].Evidence[0].Body, "负梯度") {
		t.Fatalf("course page did not keep the parsed source body: %#v", course.Pages[0].Evidence)
	}
	if _, err = os.Stat(course.PPTXPath); err != nil {
		t.Fatal(err)
	}
	practice, err := core.StartPractice(ctx, course.ID, course.Pages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(practice.Items) != 1 {
		t.Fatalf("unexpected practice: %#v", practice)
	}
	practiceResult, err := core.SubmitPractice(ctx, domain.SubmitPracticeInput{PracticeID: practice.ID, ItemID: practice.Items[0].ID, Response: "B", DurationMS: 600})
	if err != nil || !practiceResult.Grade.Correct {
		t.Fatalf("practice was not graded: %#v %v", practiceResult, err)
	}
	duplicatePractice, err := core.SubmitPractice(ctx, domain.SubmitPracticeInput{PracticeID: practice.ID, ItemID: practice.Items[0].ID, Response: "A"})
	if err != nil || !duplicatePractice.Grade.Correct {
		t.Fatalf("duplicate practice did not return the stored grade: %#v %v", duplicatePractice, err)
	}
	if _, err = core.store.DB().Exec(`UPDATE mastery_states SET probability=.95,evidence_count=2 WHERE concept_id=?`, conceptID); err != nil {
		t.Fatal(err)
	}
	revised, err := core.CompletePage(ctx, course.ID, course.Pages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !revised.RouteRevised || !revised.PPTXStale || revised.Course.PlanRevision != 2 {
		t.Fatalf("route was not revised at page boundary: %#v", revised)
	}
	if !revised.Course.Pages[0].Completed || revised.Course.Pages[1].RouteState != "skipped" {
		t.Fatalf("unexpected page route: %#v", revised.Course.Pages)
	}
	if _, err = core.CompletePage(ctx, course.ID, course.Pages[1].ID); err == nil {
		t.Fatal("skipped page was marked as completed")
	}
	if revised.Course.PPTXPath == "" || revised.Course.PPTXPath == course.PPTXPath {
		t.Fatalf("revised PPTX was not generated: %#v", revised.Course)
	}
	var stale int
	if err = core.store.DB().QueryRow(`SELECT stale FROM artifacts WHERE path=?`, course.PPTXPath).Scan(&stale); err != nil || stale != 1 {
		t.Fatalf("previous PPTX was not marked stale: %d %v", stale, err)
	}
	if _, err = os.Stat(revised.Course.PPTXPath); err != nil {
		t.Fatal(err)
	}
}

func TestForceConceptRestoresFullySkippedCourseWithoutCurrentPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "恢复路线", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 4; index++ {
		path := filepath.Join(root, fmt.Sprintf("restore-%d.md", index))
		if err = os.WriteFile(path, []byte(fmt.Sprintf("# 梯度下降\n\n负梯度与学习率的证据页 %d。", index)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{path}}); err != nil {
			t.Fatal(err)
		}
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "fake", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	session, err := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: "复习梯度下降", LibraryID: library.ID, Language: "zh", Duration: 30})
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, err := core.StartDiagnostic(ctx, session.ID, session.Titles[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range diagnostic.Items {
		if _, err = core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: item.ID, Response: "B"}); err != nil {
			t.Fatal(err)
		}
	}
	conceptID := session.Concepts[0].ID
	if _, err = core.store.DB().ExecContext(ctx, `UPDATE mastery_states SET probability=.95,evidence_count=2 WHERE concept_id=?`, conceptID); err != nil {
		t.Fatal(err)
	}
	course, err := core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: diagnostic.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(course.Pages) == 0 {
		t.Fatal("skipped concepts need grounded reserve pages for later restoration")
	}
	for _, page := range course.Pages {
		if page.RouteState != "skipped" {
			t.Fatalf("mastered concept should be skipped: %#v", page)
		}
	}
	if slides := countCourseSlides(t, course.PPTXPath); slides != 2 {
		t.Fatalf("initial all-mastered deck should contain only the cover and diagnostic summary, got %d slides", slides)
	}
	if err = core.ForceConcept(ctx, conceptID, true); err != nil {
		t.Fatal(err)
	}
	restored, err := core.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.PlanRevision != 2 || restored.PPTXPath == "" || restored.PPTXPath == course.PPTXPath {
		t.Fatalf("forced concept did not revise route and deck: %#v", restored)
	}
	for _, page := range restored.Pages {
		if page.RouteState != "selected" {
			t.Fatalf("forced concept page remains skipped: %#v", page)
		}
	}
	if _, err = os.Stat(restored.PPTXPath); err != nil {
		t.Fatal(err)
	}
	if slides := countCourseSlides(t, restored.PPTXPath); slides != len(restored.Pages)+2 {
		t.Fatalf("restored deck omitted learning pages: %d slides for %d pages", slides, len(restored.Pages))
	}
	if err = core.ForceConcept(ctx, conceptID, true); err != nil {
		t.Fatal(err)
	}
	unchanged, err := core.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.PlanRevision != 2 || unchanged.PPTXPath != restored.PPTXPath {
		t.Fatal("repeated force changed an active route")
	}
	if err = core.ForceConcept(ctx, conceptID, false); err != nil {
		t.Fatal(err)
	}
	deferred, err := core.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatal(err)
	}
	if deferred.PlanRevision != 2 || deferred.Pages[1].RouteState != "selected" {
		t.Fatal("an active learning page disappeared before its boundary")
	}
	boundary, err := core.CompletePage(ctx, course.ID, deferred.Pages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if boundary.Course.PlanRevision != 3 || !boundary.Course.Pages[0].Completed || boundary.Course.Pages[1].RouteState != "skipped" {
		t.Fatalf("deferred route change did not apply at the page boundary: %#v", boundary)
	}
}

func TestForceConceptRetriesPPTXAfterGenerationFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "重试 PPTX", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 4; index++ {
		path := filepath.Join(root, fmt.Sprintf("retry-%d.md", index))
		if err = os.WriteFile(path, []byte(fmt.Sprintf("# 梯度下降\n\n负梯度与学习率的证据页 %d。", index)), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err = core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{path}}); err != nil {
			t.Fatal(err)
		}
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "fake", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	session, err := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: "复习梯度下降", LibraryID: library.ID, Language: "zh", Duration: 30})
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, err := core.StartDiagnostic(ctx, session.ID, session.Titles[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range diagnostic.Items {
		if _, err = core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: item.ID, Response: "B"}); err != nil {
			t.Fatal(err)
		}
	}
	conceptID := session.Concepts[0].ID
	if _, err = core.store.DB().ExecContext(ctx, `UPDATE mastery_states SET probability=.95,evidence_count=2 WHERE concept_id=?`, conceptID); err != nil {
		t.Fatal(err)
	}
	course, err := core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: diagnostic.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err = core.ForceConcept(ctx, conceptID, true); err != nil {
		t.Fatal(err)
	}
	restored, err := core.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatal(err)
	}
	badImage := filepath.Join(root, "not-image.txt")
	if err = os.WriteFile(badImage, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	refs := restored.Pages[0].Evidence
	refs[0].AssetPath = badImage
	encoded, _ := json.Marshal(refs)
	if _, err = core.store.DB().ExecContext(ctx, `UPDATE course_pages SET evidence_refs=? WHERE course_id=?`, string(encoded), course.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = core.store.DB().ExecContext(ctx, `DELETE FROM artifacts WHERE course_id=?`, course.ID); err != nil {
		t.Fatal(err)
	}
	err = core.ForceConcept(ctx, conceptID, true)
	var appError *domain.AppError
	if !errors.As(err, &appError) || appError.Code != "PPTX_REGENERATION_FAILED" {
		t.Fatalf("broken evidence image did not keep PPTX regeneration retryable: %v", err)
	}
	refs[0].AssetPath = ""
	encoded, _ = json.Marshal(refs)
	if _, err = core.store.DB().ExecContext(ctx, `UPDATE course_pages SET evidence_refs=? WHERE course_id=?`, string(encoded), course.ID); err != nil {
		t.Fatal(err)
	}
	if err = core.ForceConcept(ctx, conceptID, true); err != nil {
		t.Fatal(err)
	}
	retried, err := core.GetCourse(ctx, course.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.PlanRevision != restored.PlanRevision || retried.PPTXPath == "" {
		t.Fatalf("PPTX retry changed the route or did not restore the deck: %#v", retried)
	}
	if _, err = os.Stat(retried.PPTXPath); err != nil {
		t.Fatal(err)
	}
}

func countCourseSlides(t *testing.T, path string) int {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	count := 0
	for _, file := range archive.File {
		if strings.HasPrefix(file.Name, "ppt/slides/slide") && strings.HasSuffix(file.Name, ".xml") {
			count++
		}
	}
	return count
}

func TestGenerateCourseRequiresCompletedMatchingDiagnostic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(fakeModel))
	defer server.Close()
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Boundary", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for index := 0; index < 4; index++ {
		path := filepath.Join(root, fmt.Sprintf("boundary-%d.md", index))
		if err = os.WriteFile(path, []byte(fmt.Sprintf("# 梯度下降\n\n负梯度和学习率决定参数更新。证据页 %d。", index)), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	if _, err = core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: library.ID, Paths: paths}); err != nil {
		t.Fatal(err)
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "fake", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	session, err := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: "理解梯度下降", LibraryID: library.ID, Language: "zh", Duration: 30})
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, err := core.StartDiagnostic(ctx, session.ID, session.Titles[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: diagnostic.ID}); err == nil {
		t.Fatal("incomplete diagnostic generated a course")
	}
	if _, err = core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: session.ID, DiagnosticID: "other"}); err == nil {
		t.Fatal("mismatched diagnostic generated a course")
	}
}

func TestConceptWorkflowInputIsScopedToDiscoverySession(t *testing.T) {
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Scope", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	now := "2026-08-13T00:00:00Z"
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO discovery_sessions(id,goal,library_id,status,created_at,updated_at) VALUES('s1','goal one',?,'titles_ready',?,?),('s2','goal two',?,'titles_ready',?,?)`, []any{library.ID, now, now, library.ID, now, now}},
		{`INSERT INTO concepts(id,library_id,name,normalized_name,description,evidence_refs,created_at) VALUES('c1',?,'One','one','','["u1"]',?),('c2',?,'Two','two','','["u2"]',?)`, []any{library.ID, now, library.ID, now}},
		{`INSERT INTO discovery_concepts(session_id,concept_id,order_index) VALUES('s1','c1',0),('s2','c2',0)`, nil},
	}
	for _, statement := range statements {
		if _, err = core.store.DB().ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	_, concepts, err := core.conceptWorkflowInput(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if len(concepts) != 1 || concepts["c1"].Name != "One" {
		t.Fatalf("session concepts leaked: %#v", concepts)
	}
}

func fakeModel(writer http.ResponseWriter, request *http.Request) {
	var envelope struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	_ = json.NewDecoder(request.Body).Decode(&envelope)
	var prompt struct {
		Task  string          `json:"task"`
		Input json.RawMessage `json:"input"`
	}
	for _, message := range envelope.Messages {
		if message.Role == "user" {
			_ = json.Unmarshal([]byte(message.Content), &prompt)
		}
	}
	content := "{}"
	switch prompt.Task {
	case "concept_map":
		var input struct {
			Evidence []domain.EvidenceRef `json:"evidence"`
		}
		_ = json.Unmarshal(prompt.Input, &input)
		ids := []string{}
		for _, item := range input.Evidence {
			ids = append(ids, item.ContentUnitID)
		}
		body, _ := json.Marshal(map[string]any{"concepts": []any{map[string]any{"name": "梯度下降", "description": "沿负梯度更新参数", "prerequisites": []string{}, "evidence_unit_ids": ids}}})
		content = string(body)
	case "course_titles":
		content = `{"titles":[{"title":"梯度下降：从方向到步长","score":0.92,"reason":"覆盖核心概念"},{"title":"理解学习率","score":0.87,"reason":"聚焦实践"},{"title":"优化算法入门","score":0.81,"reason":"渐进学习"}]}`
	case "adaptive_diagnostic":
		var input struct {
			Concepts struct {
				Concepts []struct {
					Name string `json:"name"`
				} `json:"concepts"`
			} `json:"concept_map"`
			Evidence     []domain.EvidenceRef `json:"evidence"`
			MaximumItems int                  `json:"maximum_items"`
		}
		_ = json.Unmarshal(prompt.Input, &input)
		evidence := []domain.EvidenceRef{}
		if len(input.Evidence) > 0 {
			evidence = []domain.EvidenceRef{input.Evidence[0]}
		}
		items := []domain.AssessmentItem{{ItemType: "single_choice", Stem: "负梯度的作用是什么？", Options: []string{"增大损失", "减小损失", "增加维度", "删除参数"}, Answer: "B", ConceptIDs: []string{"梯度下降"}, Evidence: evidence, Difficulty: .3, Confidence: 1}, {ItemType: "single_choice", Stem: "学习率控制什么？", Options: []string{"数据量", "更新步长", "标签数", "模型层数"}, Answer: "B", ConceptIDs: []string{"梯度下降"}, Evidence: evidence, Difficulty: .4, Confidence: 1}}
		if input.MaximumItems == 1 {
			items = items[:1]
		}
		body, _ := json.Marshal(map[string]any{"items": items})
		content = string(body)
	case "personalized_course":
		var input struct {
			Evidence []domain.EvidenceRef `json:"evidence"`
		}
		_ = json.Unmarshal(prompt.Input, &input)
		ids := []string{}
		for _, item := range input.Evidence {
			ids = append(ids, item.ContentUnitID)
		}
		if len(ids) > 2 {
			ids = ids[:2]
		}
		body, _ := json.Marshal(map[string]any{"pages": []any{map[string]any{"title": "负梯度方向", "bullets": []string{"沿下降方向更新"}, "concept_ids": []string{"梯度下降"}, "evidence_unit_ids": ids}, map[string]any{"title": "学习率", "bullets": []string{"控制更新步长"}, "concept_ids": []string{"梯度下降"}, "evidence_unit_ids": ids}}})
		content = string(body)
	}
	_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
}

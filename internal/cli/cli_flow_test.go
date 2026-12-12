package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/catalog"
	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestCLIJSONContracts(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "app")
	t.Setenv("COURSE_GENERATOR_DATA_DIR", dataDir)
	t.Setenv("COURSE_GENERATOR_LEGACY_DIR", filepath.Join(root, "legacy"))
	server := httptest.NewServer(http.HandlerFunc(fakeCLIModel))
	defer server.Close()
	core, err := appcore.New(appcore.Options{DataDir: dataDir, LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "CLI", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "ollama", ChatModel: "fake", OllamaURL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}

	doctor, appErr := runCLI("doctor")
	if appErr != nil || doctor["ok"] != true || doctor["fts5"] != true {
		t.Fatalf("doctor failed: %#v %v", doctor, appErr)
	}
	if _, appErr = runCLI("import", "--library", "missing", "--paths", writeLesson(t, root, "missing.md")); appErr == nil || appErr.Code != "IMPORT_FAILED" {
		t.Fatalf("missing library import: %#v", appErr)
	}
	imported, appErr := runCLI("import", "--library", library.ID, "--paths", writeLesson(t, root, "lesson.md"))
	if appErr != nil || imported["imported"] != float64(1) {
		t.Fatalf("import failed: %#v %v", imported, appErr)
	}
	for index := 2; index <= 4; index++ {
		if _, appErr = runCLI("import", "--library", library.ID, "--paths", writeLesson(t, root, "lesson-"+string(rune('0'+index))+".md")); appErr != nil {
			t.Fatal(appErr)
		}
	}
	if _, appErr = runCLI("generate", "--library", library.ID); appErr == nil || appErr.Code != "INVALID_DISCOVERY" {
		t.Fatalf("generate without a goal: %#v", appErr)
	}
	sessionPayload, appErr := runCLI("generate", "--library", library.ID, "--goal", "理解梯度下降")
	if appErr != nil {
		t.Fatal(appErr)
	}
	sessionID, _ := sessionPayload["id"].(string)
	titles, _ := sessionPayload["titles"].([]any)
	if sessionID == "" || len(titles) != 3 {
		t.Fatalf("discovery generate failed: %#v", sessionPayload)
	}
	if _, appErr = runCLI("generate", "--session", sessionID, "--diagnostic", "missing"); appErr == nil || appErr.Code != "DIAGNOSTIC_SESSION_MISMATCH" {
		t.Fatalf("course generate mismatch: %#v", appErr)
	}

	core, err = appcore.New(appcore.Options{DataDir: dataDir, LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, err := core.StartDiagnostic(ctx, sessionID, titleID(titles[0]))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range diagnostic.Items {
		if _, err = core.SubmitResponse(ctx, domain.SubmitResponseInput{DiagnosticID: diagnostic.ID, ItemID: item.ID, Response: "B"}); err != nil {
			t.Fatal(err)
		}
	}
	diagnosticID := diagnostic.ID
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	course, appErr := runCLI("generate", "--session", sessionID, "--diagnostic", diagnosticID)
	if appErr != nil || course["pptx_path"] == "" {
		t.Fatalf("course generate failed: %#v %v", course, appErr)
	}

	public, _, keyErr := ed25519.GenerateKey(rand.Reader)
	if keyErr != nil {
		t.Fatal(keyErr)
	}
	if _, appErr = runCLI("catalog", "sync", "--url", "https://example.com/catalog.json", "--public-key", "not-a-key"); appErr == nil || appErr.Code != "CATALOG_PUBLIC_KEY_INVALID" {
		t.Fatalf("invalid catalog key: %#v", appErr)
	}
	if _, appErr = runCLI("catalog", "sync", "--url", "http://example.com/catalog.json", "--public-key", base64.StdEncoding.EncodeToString(public)); appErr == nil || appErr.Code != "CATALOG_SYNC_FAILED" {
		t.Fatalf("plain HTTP catalog: %#v", appErr)
	}
	synced := syncCatalogThroughCLI(t, dataDir)
	if synced["imported"] != float64(1) {
		t.Fatalf("catalog sync did not import: %#v", synced)
	}

	backupPath := filepath.Join(root, "backup.cgbak")
	exported, appErr := runCLI("backup", "export", "--file", backupPath)
	if appErr != nil || exported["ok"] != true {
		t.Fatalf("backup export failed: %#v %v", exported, appErr)
	}
	if _, appErr = runCLI("backup", "import", "--file", filepath.Join(root, "missing.cgbak")); appErr == nil || appErr.Code != "CLI_FAILED" {
		t.Fatalf("missing backup import: %#v", appErr)
	}
	restored, appErr := runCLI("backup", "import", "--file", backupPath)
	if appErr != nil || restored["restart_required"] != true {
		t.Fatalf("backup import failed: %#v %v", restored, appErr)
	}
}

func TestPackagedCLI(t *testing.T) {
	binary := os.Getenv("COURSE_GENERATOR_BIN")
	if binary == "" {
		t.Skip("COURSE_GENERATOR_BIN is not set")
	}
	if !filepath.IsAbs(binary) {
		binary = filepath.Join(moduleRoot(t), binary)
	}
	root := t.TempDir()
	dataDir := filepath.Join(root, "app")
	env := append(os.Environ(), "COURSE_GENERATOR_DATA_DIR="+dataDir, "COURSE_GENERATOR_LEGACY_DIR="+filepath.Join(root, "legacy"))
	started := time.Now()
	stdout := runBinary(t, binary, env, "doctor")
	elapsed := time.Since(started)
	t.Logf("packaged doctor cold start: %s", elapsed)
	if elapsed > 3*time.Second {
		t.Fatalf("packaged doctor exceeded the 3 second startup budget: %s", elapsed)
	}
	if stdout["ok"] != true || stdout["fts5"] != true {
		t.Fatalf("packaged doctor failed: %#v", stdout)
	}
	lesson := writeLesson(t, root, "lesson.md")
	failure := runBinaryError(t, binary, env, "import", "--library", "missing", "--paths", lesson)
	if failure.Code != "IMPORT_FAILED" {
		t.Fatalf("packaged import failure: %#v", failure)
	}
	core, err := appcore.New(appcore.Options{DataDir: dataDir, LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	library, err := core.CreateLibrary(context.Background(), domain.CreateLibraryInput{Name: "Packaged", Language: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	core.Close()
	imported := runBinary(t, binary, env, "import", "--library", library.ID, "--paths", lesson)
	if imported["imported"] != float64(1) {
		t.Fatalf("packaged import failed: %#v", imported)
	}
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	catalogErr := runBinaryError(t, binary, env, "catalog", "sync", "--url", "http://example.com/catalog.json", "--public-key", base64.StdEncoding.EncodeToString(public))
	if catalogErr.Code != "CATALOG_SYNC_FAILED" {
		t.Fatalf("packaged catalog failure: %#v", catalogErr)
	}
	backupPath := filepath.Join(root, "backup.cgbak")
	exported := runBinary(t, binary, env, "backup", "export", "--file", backupPath)
	if exported["ok"] != true {
		t.Fatalf("packaged backup export failed: %#v", exported)
	}
	generateErr := runBinaryError(t, binary, env, "generate", "--session", "missing", "--diagnostic", "missing")
	if generateErr.Code == "" {
		t.Fatal("packaged generate did not return an error code")
	}
}

func syncCatalogThroughCLI(t *testing.T, dataDir string) map[string]any {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("# 开放课程\n\n梯度下降通过负梯度更新参数。")
	digest := sha256.Sum256(content)
	var encoded []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/lesson.md" {
			writer.Write(content)
			return
		}
		writer.Write(encoded)
	}))
	t.Cleanup(server.Close)
	manifest := catalog.Manifest{ID: "cli-open", Name: "CLI Open", Version: "1", UpdatedAt: time.Unix(0, 0).UTC(), Courses: []catalog.Course{{ID: "ml", Title: "机器学习", Language: "zh", License: "CC-BY-4.0", Attribution: "示例大学", Resources: []catalog.Resource{{URL: server.URL + "/lesson.md", Filename: "lesson.md", Size: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}}}}}
	payload, _ := json.Marshal(manifest)
	encoded, _ = json.Marshal(catalog.Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	previous := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previous })
	result, appErr := runCLI("catalog", "sync", "--url", server.URL+"/catalog.json", "--public-key", base64.StdEncoding.EncodeToString(public))
	if appErr != nil {
		t.Fatal(appErr)
	}
	if _, err = os.Stat(dataDir); err != nil {
		t.Fatal(err)
	}
	return result
}

func runCLI(args ...string) (map[string]any, *domain.AppError) {
	var stdout, stderr bytes.Buffer
	err := Run(args, &stdout, &stderr)
	if err != nil {
		_ = WriteError(&stderr, err)
		var payload struct {
			OK    bool            `json:"ok"`
			Error domain.AppError `json:"error"`
		}
		if decodeErr := json.Unmarshal(stderr.Bytes(), &payload); decodeErr != nil {
			return nil, &domain.AppError{Code: "CLI_FAILED", Message: err.Error()}
		}
		return nil, &payload.Error
	}
	var payload map[string]any
	if decodeErr := json.Unmarshal(stdout.Bytes(), &payload); decodeErr != nil {
		return nil, &domain.AppError{Code: "CLI_FAILED", Message: decodeErr.Error()}
	}
	return payload, nil
}

func writeLesson(t *testing.T, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	body := "# 梯度下降\n\n梯度下降通过负梯度更新参数。学习率控制" + name + "的步长。"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func titleID(value any) string {
	item, _ := value.(map[string]any)
	id, _ := item["id"].(string)
	return id
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("module root not found")
		}
		dir = parent
	}
}

func runBinary(t *testing.T, binary string, env []string, args ...string) map[string]any {
	t.Helper()
	command := exec.Command(binary, args...)
	command.Env = env
	output, err := command.Output()
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	var payload map[string]any
	if err = json.Unmarshal(output, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

func runBinaryError(t *testing.T, binary string, env []string, args ...string) domain.AppError {
	t.Helper()
	command := exec.Command(binary, args...)
	command.Env = env
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("%v succeeded: %s", args, output)
	}
	var payload struct {
		Error domain.AppError `json:"error"`
	}
	if json.Unmarshal(output, &payload) != nil || payload.Error.Code == "" {
		t.Fatalf("%v did not return an error contract: %s", args, output)
	}
	return payload.Error
}

func fakeCLIModel(writer http.ResponseWriter, request *http.Request) {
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
		var diagnosticInput struct {
			Evidence []domain.EvidenceRef `json:"evidence"`
		}
		_ = json.Unmarshal(prompt.Input, &diagnosticInput)
		evidence := []domain.EvidenceRef{}
		if len(diagnosticInput.Evidence) > 0 {
			evidence = []domain.EvidenceRef{diagnosticInput.Evidence[0]}
		}
		body, _ := json.Marshal(map[string]any{"items": []domain.AssessmentItem{{ItemType: "single_choice", Stem: "负梯度的作用是什么？", Options: []string{"增大损失", "减小损失", "增加维度", "删除参数"}, Answer: "B", ConceptIDs: []string{"梯度下降"}, Evidence: evidence, Difficulty: .3, Confidence: 1}}})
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
		body, _ := json.Marshal(map[string]any{"pages": []any{map[string]any{"title": "负梯度方向", "bullets": []string{"沿下降方向更新"}, "concept_ids": []string{"梯度下降"}, "evidence_unit_ids": ids}}})
		content = string(body)
	}
	_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
}

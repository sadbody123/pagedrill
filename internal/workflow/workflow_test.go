package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/compose"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/model"
)

type memoryCheckpointStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memoryCheckpointStore) Get(_ context.Context, id string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.data[id]
	return append([]byte(nil), value...), ok, nil
}

func (s *memoryCheckpointStore) Set(_ context.Context, id string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[id] = append([]byte(nil), value...)
	return nil
}

func TestConceptAndTitleWorkflowsValidateEvidence(t *testing.T) {
	responses := []string{`{"concepts":[{"name":"梯度","description":"变化方向","prerequisites":[],"evidence_unit_ids":["u1"]}]}`, `{"titles":[{"title":"理解梯度","score":0.9,"reason":"证据充分"},{"title":"梯度入门","score":0.8,"reason":"循序渐进"},{"title":"梯度实践","score":0.7,"reason":"面向应用"}]}`}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		content := responses[0]
		responses = responses[1:]
		json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
	}))
	defer server.Close()
	runner := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "fake", HTTP: server.Client()})
	concepts, err := runner.Concepts(context.Background(), ConceptInput{Goal: "梯度", Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}})
	if err != nil {
		t.Fatal(err)
	}
	titles, err := runner.Titles(context.Background(), TitleInput{Goal: "梯度", Duration: 45, Concepts: concepts})
	if err != nil {
		t.Fatal(err)
	}
	if len(titles.Titles) != 3 || titles.Titles[0].Title != "理解梯度" {
		t.Fatalf("unexpected output: %#v", titles)
	}
}

func TestEinoWorkflowHonorsCancellation(t *testing.T) {
	runner := New(model.Client{Provider: "ollama", BaseURL: "http://127.0.0.1:1", Model: "fake"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := runner.Concepts(ctx, ConceptInput{Goal: "gradient", Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancelled Eino graph, got %v", err)
	}
}

type workflowGenerationTransport func(*http.Request) (*http.Response, error)

func (transport workflowGenerationTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestEinoWorkflowPreservesConfiguredGenerationBudget(t *testing.T) {
	client := model.Client{Provider: "ollama", BaseURL: "http://model.test", Model: "fixture", GenerationTimeout: 120 * time.Second}
	client.HTTP = &http.Client{Transport: workflowGenerationTransport(func(request *http.Request) (*http.Response, error) {
		deadline, ok := request.Context().Deadline()
		if remaining := time.Until(deadline); !ok || remaining < 115*time.Second || remaining > 120*time.Second {
			t.Fatalf("Eino replaced the configured budget with a competing deadline: %v %v", remaining, ok)
		}
		body := `{"message":{"content":"{\"concepts\":[{\"name\":\"Gradient\",\"description\":\"Direction\",\"prerequisites\":[],\"evidence_unit_ids\":[\"u1\"]}]}"}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	output, err := New(client).Concepts(context.Background(), ConceptInput{Goal: "Gradient", Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}})
	if err != nil || len(output.Concepts) != 1 {
		t.Fatalf("configured model generation failed: %#v %v", output, err)
	}
}

func TestEinoDiagnosticPreservesPerRequestItemLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		items := []domain.AssessmentItem{{ItemType: "true_false", Stem: "One", Answer: true}, {ItemType: "true_false", Stem: "Two", Answer: true}}
		body, _ := json.Marshal(map[string]any{"items": items})
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": string(body)}})
	}))
	defer server.Close()
	runner := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "fake", HTTP: server.Client()})
	concepts := ConceptOutput{Concepts: []struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Prerequisites   []string `json:"prerequisites"`
		EvidenceUnitIDs []string `json:"evidence_unit_ids"`
	}{{Name: "Gradient", EvidenceUnitIDs: []string{"u1"}}}}
	_, err := runner.Diagnostic(context.Background(), DiagnosticInput{Concepts: concepts, Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}, MaximumItems: 1})
	if err == nil {
		t.Fatal("diagnostic graph ignored the one-item practice limit")
	}
}

func TestEinoWorkflowResumesFromPersistedCheckpoint(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": `{"titles":[{"title":"A","score":0.9,"reason":"one"},{"title":"B","score":0.8,"reason":"two"},{"title":"C","score":0.7,"reason":"three"}]}`}})
	}))
	defer server.Close()
	checkpoints := &memoryCheckpointStore{data: map[string][]byte{}}
	runner := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "fake", HTTP: server.Client()}, checkpoints)
	input := TitleInput{Goal: "gradient", Duration: 30, Concepts: ConceptOutput{Concepts: []struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Prerequisites   []string `json:"prerequisites"`
		EvidenceUnitIDs []string `json:"evidence_unit_ids"`
	}{{Name: "Gradient", EvidenceUnitIDs: []string{"u1"}}}}}
	ctx := WithCheckpointID(context.Background(), "job-resume")
	options := checkpointOptions(ctx, "course_titles")
	if _, err := runner.titles.checkpoint.Invoke(ctx, input, options...); err == nil {
		t.Fatal("checkpoint graph did not stop after the model node")
	} else if _, interrupted := compose.ExtractInterruptInfo(err); !interrupted {
		t.Fatalf("expected checkpoint interrupt, got %v", err)
	}
	restarted := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "fake", HTTP: server.Client()}, checkpoints)
	var resumeInput TitleInput
	second, err := restarted.titles.checkpoint.Invoke(ctx, resumeInput, options...)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("checkpoint replay called model %d times", calls.Load())
	}
	if second.Titles[0].Title != "A" {
		t.Fatalf("checkpoint changed output: %#v", second)
	}
}

func TestDiagnosticRequestProvidesDTOFieldsTypedAnswersAndLimit(t *testing.T) {
	var supplied model.Request
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || len(body.Messages) != 2 {
			t.Error("missing model prompt")
			return
		}
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &supplied); err != nil {
			t.Error(err)
			return
		}
		content := `{"items":[{"item_type":"true_false","stem":"Gradient changes direction?","answer":false,"concept_ids":["Gradient"],"evidence_refs":[{"content_unit_id":"u1"}],"difficulty":0.4,"confidence":0.5}]}`
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
	}))
	defer server.Close()
	runner := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "test-model", HTTP: server.Client()})
	concepts := ConceptOutput{Concepts: []struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Prerequisites   []string `json:"prerequisites"`
		EvidenceUnitIDs []string `json:"evidence_unit_ids"`
	}{{Name: "Gradient", EvidenceUnitIDs: []string{"u1"}}}}
	output, err := runner.Diagnostic(context.Background(), DiagnosticInput{Concepts: concepts, Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}, MaximumItems: 1})
	if err != nil || len(output.Items) != 1 || output.Items[0].Answer != false {
		t.Fatalf("valid false answer lost: %#v %v", output, err)
	}
	schema := supplied.Schema.(map[string]any)
	items := schema["properties"].(map[string]any)["items"].(map[string]any)
	if items["maxItems"] != float64(1) {
		t.Fatalf("per-request practice limit missing: %#v", items)
	}
	item := items["items"].(map[string]any)
	properties := item["properties"].(map[string]any)
	for _, name := range []string{"item_type", "stem", "options", "answer", "concept_ids", "evidence_refs", "difficulty", "confidence"} {
		if _, ok := properties[name]; !ok {
			t.Errorf("model did not receive real DTO field %s", name)
		}
	}
	refs := properties["evidence_refs"].(map[string]any)["items"].(map[string]any)
	if refs["required"].([]any)[0] != "content_unit_id" || refs["properties"].(map[string]any)["content_unit_id"].(map[string]any)["type"] != "string" {
		t.Fatalf("source reference contract missing: %#v", refs)
	}
	answerTypes := map[string]string{}
	for _, condition := range item["allOf"].([]any) {
		entry := condition.(map[string]any)
		kind := entry["if"].(map[string]any)["properties"].(map[string]any)["item_type"].(map[string]any)["const"].(string)
		answerTypes[kind] = entry["then"].(map[string]any)["properties"].(map[string]any)["answer"].(map[string]any)["type"].(string)
	}
	if answerTypes["true_false"] != "boolean" || answerTypes["numeric"] != "number" || answerTypes["multiple_choice"] != "array" || answerTypes["single_choice"] != "string" {
		t.Fatalf("typed answer rules missing from schema: %#v", answerTypes)
	}
}

func TestDiagnosticOutputRejectsAnswersTheUICannotSubmit(t *testing.T) {
	for _, example := range []struct {
		name  string
		item  domain.AssessmentItem
		valid bool
	}{
		{"false is valid", domain.AssessmentItem{ItemType: "true_false", Answer: false}, true},
		{"text is not a boolean", domain.AssessmentItem{ItemType: "true_false", Answer: "false"}, false},
		{"zero is valid", domain.AssessmentItem{ItemType: "numeric", Answer: float64(0)}, true},
		{"numeric explanation is not a number", domain.AssessmentItem{ItemType: "numeric", Answer: "x = 5"}, false},
		{"single letter", domain.AssessmentItem{ItemType: "single_choice", Options: []string{"one", "two"}, Answer: "B"}, true},
		{"option text mismatches UI letters", domain.AssessmentItem{ItemType: "single_choice", Options: []string{"one", "two"}, Answer: "two"}, false},
		{"out of range choice", domain.AssessmentItem{ItemType: "single_choice", Options: []string{"one", "two"}, Answer: "C"}, false},
		{"multiple letters", domain.AssessmentItem{ItemType: "multiple_choice", Options: []string{"one", "two", "three"}, Answer: []any{"A", "C"}}, true},
		{"numeric choice indices", domain.AssessmentItem{ItemType: "multiple_choice", Options: []string{"one", "two"}, Answer: []any{float64(0)}}, false},
		{"duplicate choices", domain.AssessmentItem{ItemType: "multiple_choice", Options: []string{"one", "two"}, Answer: []any{"A", "a"}}, false},
		{"empty explanation", domain.AssessmentItem{ItemType: "short_answer", Answer: " "}, false},
		{"explanation", domain.AssessmentItem{ItemType: "short_answer", Answer: "a supported explanation"}, true},
	} {
		t.Run(example.name, func(t *testing.T) {
			_, err := validateDiagnosticOutput(context.Background(), DiagnosticOutput{Items: []domain.AssessmentItem{example.item}})
			if (err == nil) != example.valid {
				t.Fatalf("answer contract: valid=%v err=%v", example.valid, err)
			}
		})
	}
}

func diagnosticFixtureInput(names []string, maximum int) DiagnosticInput {
	input := DiagnosticInput{MaximumItems: maximum, Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}}
	for _, name := range names {
		input.Concepts.Concepts = append(input.Concepts.Concepts, struct {
			Name            string   `json:"name"`
			Description     string   `json:"description"`
			Prerequisites   []string `json:"prerequisites"`
			EvidenceUnitIDs []string `json:"evidence_unit_ids"`
		}{Name: name, EvidenceUnitIDs: []string{"u1"}})
	}
	return input
}

func diagnosticFixtureOutput(names ...string) DiagnosticOutput {
	output := DiagnosticOutput{}
	for _, name := range names {
		output.Items = append(output.Items, domain.AssessmentItem{ItemType: "true_false", Stem: "Question about " + name, Answer: false, ConceptIDs: []string{name}, Evidence: []domain.EvidenceRef{{ContentUnitID: "u1"}}, Difficulty: .5, Confidence: .7})
	}
	return output
}

func diagnosticFixtureResponse(output DiagnosticOutput) *http.Response {
	content, _ := json.Marshal(output)
	body, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(content)}})
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}
}

func TestDiagnosticRepairsMissingConceptsOnceWithCompleteReplacement(t *testing.T) {
	// The public concept names reproduce the twelve-concept shape that exposed
	// the omission during real-model acceptance; the server is an explicit fixture.
	names := []string{"练习数据表 people 与 teams", "SQL WHERE 过滤", "WHERE 组合条件示例", "SQL NULL 的含义", "IS NULL / IS NOT NULL 判断", "WHERE 排除 UNKNOWN", "COUNT(*) 与 COUNT(列) 的区别", "WHERE 与 COUNT 结合", "GROUP BY 与 COUNT", "LEFT JOIN 保留左表所有行", "LEFT JOIN 后查找无匹配行", "ON 与 WHERE 中右表筛选的区别"}
	var calls atomic.Int32
	requests := make(chan model.Request, 2)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var envelope struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(request.Body).Decode(&envelope); err != nil || len(envelope.Messages) != 2 {
			t.Error("invalid fixture request envelope")
			return
		}
		var supplied model.Request
		if err := json.Unmarshal([]byte(envelope.Messages[1].Content), &supplied); err != nil {
			t.Error(err)
			return
		}
		requests <- supplied
		output := diagnosticFixtureOutput(names...)
		if calls.Add(1) == 1 {
			output = diagnosticFixtureOutput(names[:len(names)-1]...)
		}
		content, _ := json.Marshal(output)
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": string(content)}})
	}))
	defer server.Close()
	runner := New(model.Client{Provider: "ollama", BaseURL: server.URL, Model: "explicit-coverage-fixture", HTTP: server.Client()})
	output, err := runner.Diagnostic(context.Background(), diagnosticFixtureInput(names, 12))
	if err != nil || calls.Load() != 2 || len(output.Items) != 12 {
		t.Fatalf("coverage repair failed: calls=%d items=%d err=%v", calls.Load(), len(output.Items), err)
	}
	first, repair := <-requests, <-requests
	items := first.Schema.(map[string]any)["properties"].(map[string]any)["items"].(map[string]any)
	coverage := items["allOf"].([]any)
	if len(coverage) != len(names) {
		t.Fatalf("schema omitted per-concept coverage: %#v", items)
	}
	for index, constraint := range coverage {
		entry := constraint.(map[string]any)
		name := entry["contains"].(map[string]any)["properties"].(map[string]any)["concept_ids"].(map[string]any)["contains"].(map[string]any)["const"]
		if name != names[index] || entry["minContains"] != float64(1) || entry["maxContains"] != float64(3) {
			t.Fatalf("wrong coverage constraint: %#v", entry)
		}
	}
	feedback := repair.Input.(map[string]any)
	missing := feedback["missing_concept_names"].([]any)
	previous := feedback["previous_output"].(map[string]any)["items"].([]any)
	if len(missing) != 1 || missing[0] != names[len(names)-1] || len(previous) != 11 || feedback["original_input"] == nil || !strings.Contains(repair.Instructions, "COMPLETE replacement") {
		t.Fatalf("repair lacked precise feedback or the complete original context: %#v", feedback)
	}
	if missing, problems := diagnosticCoverageProblems(diagnosticFixtureInput(names, 12), output); len(missing) != 0 || len(problems) != 0 {
		t.Fatalf("repair did not produce a complete replacement: %v %v", missing, problems)
	}
}

func TestDiagnosticNeverAcceptsPersistentCoverageFailures(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		output DiagnosticOutput
	}{
		{"missing", diagnosticFixtureOutput("Gradient")},
		{"unknown", diagnosticFixtureOutput("Gradient", "Invented concept")},
		{"unbalanced", diagnosticFixtureOutput("Gradient", "Gradient", "Gradient", "Gradient", "Learning rate")},
		{"duplicate reference", DiagnosticOutput{Items: []domain.AssessmentItem{{ItemType: "true_false", Stem: "Repeated", Answer: false, ConceptIDs: []string{"Gradient", "Gradient", "Learning rate"}}}}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			calls := 0
			client := model.Client{Provider: "ollama", BaseURL: "http://model.test", Model: "explicit-coverage-fixture"}
			client.HTTP = &http.Client{Transport: workflowGenerationTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return diagnosticFixtureResponse(scenario.output), nil
			})}
			output, err := New(client).Diagnostic(context.Background(), diagnosticFixtureInput([]string{"Gradient", "Learning rate"}, 12))
			if err == nil || calls != 2 || len(output.Items) != 0 || !strings.Contains(err.Error(), "invalid_diagnostic_concept_coverage_after_repair") {
				t.Fatalf("invalid output escaped or repair exceeded its limit: calls=%d items=%d err=%v", calls, len(output.Items), err)
			}
		})
	}
}

func TestSinglePracticeMayCoverALegalConceptSubset(t *testing.T) {
	calls := 0
	client := model.Client{Provider: "ollama", BaseURL: "http://model.test", Model: "explicit-practice-fixture"}
	client.HTTP = &http.Client{Transport: workflowGenerationTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		var envelope struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(request.Body).Decode(&envelope)
		var supplied model.Request
		_ = json.Unmarshal([]byte(envelope.Messages[1].Content), &supplied)
		items := supplied.Schema.(map[string]any)["properties"].(map[string]any)["items"].(map[string]any)
		if _, requiredCoverage := items["allOf"]; requiredCoverage {
			t.Fatal("one practice item was required to cover every page concept")
		}
		return diagnosticFixtureResponse(diagnosticFixtureOutput("Gradient")), nil
	})}
	output, err := New(client).Diagnostic(context.Background(), diagnosticFixtureInput([]string{"Gradient", "Learning rate"}, 1))
	if err != nil || calls != 1 || len(output.Items) != 1 {
		t.Fatalf("legal practice subset was rejected: calls=%d items=%d err=%v", calls, len(output.Items), err)
	}
}

func TestDiagnosticSemanticRepairSharesTheOriginalDeadline(t *testing.T) {
	var deadlines []time.Time
	client := model.Client{Provider: "ollama", BaseURL: "http://model.test", Model: "explicit-budget-fixture", GenerationTimeout: 250 * time.Millisecond}
	client.HTTP = &http.Client{Transport: workflowGenerationTransport(func(request *http.Request) (*http.Response, error) {
		deadline, ok := request.Context().Deadline()
		if !ok {
			t.Fatal("missing bounded diagnostic budget")
		}
		deadlines = append(deadlines, deadline)
		if len(deadlines) == 1 {
			select {
			case <-time.After(80 * time.Millisecond):
				return diagnosticFixtureResponse(diagnosticFixtureOutput("Gradient")), nil
			case <-request.Context().Done():
				return nil, request.Context().Err()
			}
		}
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	output, err := New(client).Diagnostic(context.Background(), diagnosticFixtureInput([]string{"Gradient", "Learning rate"}, 12))
	if !errors.Is(err, context.DeadlineExceeded) || len(deadlines) != 2 || !deadlines[0].Equal(deadlines[1]) || len(output.Items) != 0 {
		t.Fatalf("repair renewed the original budget: deadlines=%v items=%d err=%v", deadlines, len(output.Items), err)
	}
}

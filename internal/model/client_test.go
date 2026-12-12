package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type result struct {
	Titles []string `json:"titles"`
}

func TestMalformedAttemptCannotPopulateLaterEmptyOutput(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		attempts++
		content := `{}`
		if attempts == 1 {
			content = `{"titles":["must not survive"],"unexpected":true}`
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
	}))
	defer server.Close()
	var output result
	err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "test-model", HTTP: server.Client()}).GenerateJSON(context.Background(), Request{Task: "titles"}, &output)
	if err == nil || attempts != 3 || len(output.Titles) != 0 {
		t.Fatalf("a partial failed decode contaminated a retry: attempts=%d result=%#v err=%v", attempts, output, err)
	}
}

func TestSuccessfulRetryDoesNotMergePartialFields(t *testing.T) {
	type response struct {
		Old string `json:"old,omitempty"`
		New string `json:"new"`
	}
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		attempts++
		content := `{"old":"discard me","unexpected":true}`
		if attempts == 2 {
			content = `{"new":"accepted"}`
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
	}))
	defer server.Close()
	var output response
	err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "test-model", HTTP: server.Client()}).GenerateJSON(context.Background(), Request{Task: "fresh-output"}, &output)
	if err != nil || attempts != 2 || output.Old != "" || output.New != "accepted" {
		t.Fatalf("retry merged a failed candidate: attempts=%d result=%#v err=%v", attempts, output, err)
	}
}

func TestSchemaForMatchesJSONFieldNamesAndTypes(t *testing.T) {
	schema := SchemaFor[result]()
	properties := schema["properties"].(map[string]any)
	titles := properties["titles"].(map[string]any)
	if schema["type"] != "object" || schema["additionalProperties"] != false || titles["type"] != "array" || titles["items"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected reflected schema: %#v", schema)
	}
	if required := schema["required"].([]string); len(required) != 1 || required[0] != "titles" {
		t.Fatalf("JSON field name was lost: %#v", required)
	}
}

func TestRetryLogsDoNotIncludeResponseDerivedFields(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": `{"private-material-snippet":"private-value"}`}})
	}))
	defer server.Close()
	var output result
	err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "test-model", HTTP: server.Client()}).GenerateJSON(context.Background(), Request{Task: "privacy-check"}, &output)
	if err == nil || !strings.Contains(logs.String(), "invalid_structured_output") {
		t.Fatalf("expected a structured decode failure with safe diagnostics: %v", err)
	}
	if strings.Contains(logs.String(), "private-material-snippet") || strings.Contains(logs.String(), "private-value") {
		t.Fatal("retry logs included model response content")
	}
}

func TestOllamaStructuredOutputRetries(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		attempts++
		content := `{"unexpected":true}`
		if attempts == 2 {
			content = `{"titles":["Evidence first"]}`
		}
		json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": content}})
	}))
	defer server.Close()
	var output result
	err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "fake", HTTP: server.Client()}).GenerateJSON(context.Background(), Request{Task: "titles", Input: "RAG"}, &output)
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || len(output.Titles) != 1 {
		t.Fatalf("retry or output mismatch: %d %#v", attempts, output)
	}
}
func TestModelRejectsEmptyAndHonorsCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": `{"titles":[]}`}})
	}))
	defer server.Close()
	var output result
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "fake"}).GenerateJSON(ctx, Request{}, &output); err != context.Canceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestEmbeddingAdaptersPreserveInputOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/embeddings" {
			t.Fatalf("unexpected endpoint: %s", request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Fatal("missing embedding authorization")
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": []any{
			map[string]any{"index": 1, "embedding": []float64{0, 1}},
			map[string]any{"index": 0, "embedding": []float64{1, 0}},
		}})
	}))
	defer server.Close()
	vectors, err := (Client{Provider: "openai-compatible", BaseURL: server.URL, Model: "embed", APIKey: "secret", HTTP: server.Client()}).Embed(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if vectors[0][0] != 1 || vectors[1][1] != 1 {
		t.Fatalf("embedding order changed: %#v", vectors)
	}
}

func TestEmbeddingRejectsDimensionMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_ = json.NewEncoder(writer).Encode(map[string]any{"embeddings": []any{[]float64{1, 0}, []float64{1}}})
	}))
	defer server.Close()
	_, err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "embed", HTTP: server.Client()}).Embed(context.Background(), []string{"a", "b"})
	if err == nil {
		t.Fatal("dimension mismatch was accepted")
	}
}

type generationTransport func(*http.Request) (*http.Response, error)

func (transport generationTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func structuredResponse(provider string) *http.Response {
	body := `{"choices":[{"message":{"content":"{\"titles\":[\"accepted\"]}"}}]}`
	if provider == "ollama" {
		body = `{"message":{"content":"{\"titles\":[\"accepted\"]}"}}`
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestOptionalReasoningEffortAndDefaultGenerationBudget(t *testing.T) {
	for _, scenario := range []struct{ provider, effort string }{
		{"openai-compatible", ""}, {"openai-compatible", "low"}, {"openai-compatible", "medium"}, {"openai-compatible", "high"}, {"openai-compatible", "max"}, {"ollama", "low"},
	} {
		t.Run(scenario.provider+"/"+scenario.effort, func(t *testing.T) {
			client := Client{Provider: scenario.provider, BaseURL: "http://model.test", Model: "fixture", ReasoningEffort: scenario.effort}
			client.HTTP = &http.Client{Transport: generationTransport(func(request *http.Request) (*http.Response, error) {
				deadline, ok := request.Context().Deadline()
				if remaining := time.Until(deadline); !ok || remaining < 175*time.Second || remaining > DefaultGenerationTimeout {
					t.Fatalf("default generation budget is not 180 seconds: %v %v", remaining, ok)
				}
				var body map[string]any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				effort, sent := body["reasoning_effort"]
				wantSent := scenario.provider == "openai-compatible" && scenario.effort != ""
				if sent != wantSent || sent && effort != scenario.effort {
					t.Fatalf("unexpected effort parameter: %#v", body)
				}
				for _, unsupported := range []string{"thinking", "enable_thinking", "max_tokens"} {
					if _, exists := body[unsupported]; exists {
						t.Fatalf("injected unrequested provider option %s", unsupported)
					}
				}
				return structuredResponse(scenario.provider), nil
			})}
			var output result
			if err := client.GenerateJSON(context.Background(), Request{Task: "optional-effort"}, &output); err != nil || len(output.Titles) != 1 {
				t.Fatalf("generation failed: %#v %v", output, err)
			}
		})
	}
}

func TestGenerationRetriesShareOneDeadline(t *testing.T) {
	var deadlines []time.Time
	client := Client{Provider: "ollama", BaseURL: "http://model.test", Model: "fixture", GenerationTimeout: time.Second}
	client.HTTP = &http.Client{Transport: generationTransport(func(request *http.Request) (*http.Response, error) {
		deadline, ok := request.Context().Deadline()
		if !ok {
			t.Fatal("missing bounded generation deadline")
		}
		deadlines = append(deadlines, deadline)
		if len(deadlines) == 1 {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	var output result
	err := client.GenerateJSON(context.Background(), Request{Task: "shared-deadline"}, &output)
	if !errors.Is(err, context.DeadlineExceeded) || len(deadlines) != 2 || !deadlines[0].Equal(deadlines[1]) || len(output.Titles) != 0 {
		t.Fatalf("retries renewed or ignored the budget: deadlines=%v output=%#v err=%v", deadlines, output, err)
	}
}

func TestGenerationBudgetIncludesResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		<-request.Context().Done()
	}))
	defer server.Close()
	var output result
	err := (Client{Provider: "ollama", BaseURL: server.URL, Model: "fixture", GenerationTimeout: 50 * time.Millisecond}).GenerateJSON(context.Background(), Request{Task: "body-timeout"}, &output)
	if !errors.Is(err, context.DeadlineExceeded) || len(output.Titles) != 0 {
		t.Fatalf("waiting for the response body escaped the generation budget: %v", err)
	}
}

func TestGenerationParentDeadlineAndCancellationTakePrecedence(t *testing.T) {
	for _, cancelDuringRequest := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelDuringRequest), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			parentDeadline, _ := ctx.Deadline()
			client := Client{Provider: "ollama", BaseURL: "http://model.test", Model: "fixture", GenerationTimeout: time.Second}
			calls := 0
			client.HTTP = &http.Client{Transport: generationTransport(func(request *http.Request) (*http.Response, error) {
				calls++
				if deadline, ok := request.Context().Deadline(); !ok || !deadline.Equal(parentDeadline) {
					t.Fatal("the model replaced a shorter upstream deadline")
				}
				if cancelDuringRequest {
					cancel()
				}
				<-request.Context().Done()
				return nil, request.Context().Err()
			})}
			var output result
			err := client.GenerateJSON(ctx, Request{Task: "parent-context"}, &output)
			want := context.DeadlineExceeded
			if cancelDuringRequest {
				want = context.Canceled
			}
			if !errors.Is(err, want) || calls != 1 {
				t.Fatalf("parent cancellation was not respected: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestUnsupportedProviderEffortDoesNotSilentlyRetryWithoutIt(t *testing.T) {
	calls := 0
	client := Client{Provider: "openai-compatible", BaseURL: "http://model.test", Model: "fixture", ReasoningEffort: "low"}
	client.HTTP = &http.Client{Transport: generationTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body["reasoning_effort"] != "low" {
			t.Fatalf("explicit effort was dropped: %#v %v", body, err)
		}
		return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader("provider rejects effort")), Header: make(http.Header)}, nil
	})}
	var output result
	if err := client.GenerateJSON(context.Background(), Request{Task: "rejected-effort"}, &output); err == nil || calls != 1 {
		t.Fatalf("provider rejection triggered a hidden fallback: calls=%d err=%v", calls, err)
	}
}

func TestGenerationOptionsValidation(t *testing.T) {
	for _, seconds := range []int{0, 30, 180, 600} {
		got, err := GenerationTimeoutFromSeconds(seconds)
		want := time.Duration(seconds) * time.Second
		if seconds == 0 {
			want = DefaultGenerationTimeout
		}
		if err != nil || got != want {
			t.Fatalf("valid timeout rejected: %d %v %v", seconds, got, err)
		}
	}
	for _, seconds := range []int{-1, 1, 29, 601} {
		if _, err := GenerationTimeoutFromSeconds(seconds); err == nil {
			t.Fatalf("invalid timeout accepted: %d", seconds)
		}
	}
	for _, effort := range []string{"", "low", "medium", "high", "max"} {
		if err := ValidateReasoningEffort(effort); err != nil {
			t.Fatalf("valid effort rejected: %q", effort)
		}
	}
	for _, effort := range []string{"LOW", "none", " low ", "arbitrary"} {
		if err := ValidateReasoningEffort(effort); err == nil {
			t.Fatalf("invalid effort accepted: %q", effort)
		}
	}
}

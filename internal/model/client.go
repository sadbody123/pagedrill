package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"
)

type Client struct {
	Provider          string
	BaseURL           string
	Model             string
	APIKey            string
	ReasoningEffort   string
	GenerationTimeout time.Duration
	HTTP              *http.Client
}

const DefaultGenerationTimeout = 180 * time.Second

const maxGenerationTimeout = 600 * time.Second

func ValidateReasoningEffort(effort string) error {
	switch effort {
	case "", "low", "medium", "high", "max":
		return nil
	default:
		return errors.New("invalid_reasoning_effort")
	}
}

// GenerationTimeoutFromSeconds validates the persisted user-facing option.
// Client accepts shorter internal durations so callers can test cancellation
// without waiting for the minimum user setting of thirty seconds.
func GenerationTimeoutFromSeconds(seconds int) (time.Duration, error) {
	if seconds == 0 {
		return DefaultGenerationTimeout, nil
	}
	if seconds < 30 || seconds > 600 {
		return 0, errors.New("invalid_generation_timeout")
	}
	return time.Duration(seconds) * time.Second, nil
}

type Request struct {
	Task         string `json:"task"`
	Instructions string `json:"instructions"`
	Schema       any    `json:"schema"`
	Input        any    `json:"input"`
}

// SchemaFor derives the model-facing JSON contract from the same Go type that
// strict decoding uses, so generated output does not rely on a parallel DTO.
func SchemaFor[T any]() map[string]any {
	return schemaForType(reflect.TypeFor[T]())
}

func schemaForType(kind reflect.Type) map[string]any {
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	switch kind.Kind() {
	case reflect.Struct:
		properties := map[string]any{}
		required := []string{}
		for i := 0; i < kind.NumField(); i++ {
			field := kind.Field(i)
			if field.PkgPath != "" {
				continue
			}
			tag := strings.Split(field.Tag.Get("json"), ",")
			name := tag[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = field.Name
			}
			properties[name] = schemaForType(field.Type)
			optional := false
			for _, option := range tag[1:] {
				optional = optional || option == "omitempty" || option == "omitzero"
			}
			if !optional {
				required = append(required, name)
			}
		}
		return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	case reflect.Slice, reflect.Array:
		return map[string]any{"type": "array", "items": schemaForType(kind.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "additionalProperties": schemaForType(kind.Elem())}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	default:
		return map[string]any{}
	}
}

func (c Client) GenerateJSON(ctx context.Context, request Request, output any) error {
	if c.Model == "" {
		return errors.New("model_not_configured")
	}
	if err := ValidateReasoningEffort(c.ReasoningEffort); err != nil {
		return err
	}
	timeout := c.GenerationTimeout
	if timeout == 0 {
		timeout = DefaultGenerationTimeout
	}
	if timeout < 0 || timeout > maxGenerationTimeout {
		return errors.New("invalid_generation_timeout")
	}
	// One budget covers connection, response body and every retry. A shorter
	// parent deadline or explicit cancellation always takes precedence.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	target := reflect.ValueOf(output)
	if target.Kind() != reflect.Pointer || target.IsNil() {
		return errors.New("invalid_structured_output_target")
	}
	if request.Schema == nil {
		request.Schema = schemaForType(target.Elem().Type())
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{}
	}
	prompt, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var endpoint string
	var body any
	switch c.Provider {
	case "ollama":
		endpoint = strings.TrimRight(c.BaseURL, "/") + "/api/chat"
		body = map[string]any{"model": c.Model, "stream": false, "format": "json", "messages": []map[string]string{{"role": "system", "content": "Return only valid JSON matching the supplied schema."}, {"role": "user", "content": string(prompt)}}}
	case "openai-compatible":
		endpoint = strings.TrimRight(c.BaseURL, "/") + "/chat/completions"
		parameters := map[string]any{"model": c.Model, "temperature": 0.2, "response_format": map[string]string{"type": "json_object"}, "messages": []map[string]string{{"role": "system", "content": "Return only valid JSON matching the supplied schema."}, {"role": "user", "content": string(prompt)}}}
		if c.ReasoningEffort != "" {
			parameters["reasoning_effort"] = c.ReasoningEffort
		}
		body = parameters
	default:
		return errors.New("unsupported_model_provider")
	}
	if parsed, parseErr := url.Parse(endpoint); parseErr != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("invalid_model_base_url")
	}
	encoded, _ := json.Marshal(body)
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		httpRequest, requestBuildErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
		if requestBuildErr != nil {
			return requestBuildErr
		}
		httpRequest.Header.Set("Content-Type", "application/json")
		if c.APIKey != "" {
			httpRequest.Header.Set("Authorization", "Bearer "+c.APIKey)
		}
		response, requestErr := client.Do(httpRequest)
		if requestErr != nil {
			last = requestErr
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
		response.Body.Close()
		if err = ctx.Err(); err != nil {
			return err
		}
		if readErr != nil {
			last = readErr
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		if len(data) > 8<<20 {
			last = errors.New("model_response_too_large")
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			last = fmt.Errorf("model_http_status_%d", response.StatusCode)
			if response.StatusCode < 500 && response.StatusCode != 429 {
				return last
			}
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		content, extractErr := extract(c.Provider, data)
		if extractErr != nil {
			last = extractErr
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		// Strict decoding can partially populate a struct before finding an
		// unknown field. Never let a later attempt reuse those partial values.
		candidate := reflect.New(target.Elem().Type())
		if decodeErr := decodeStrict(content, candidate.Interface()); decodeErr != nil {
			last = decodeErr
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		if isEmpty(candidate.Interface()) {
			last = errors.New("model_returned_empty_result")
			logRetry(request.Task, attempt, last)
			if err = waitForRetry(ctx, attempt); err != nil {
				return err
			}
			continue
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		target.Elem().Set(candidate.Elem())
		return nil
	}
	return fmt.Errorf("model_failed_after_retries: %w", last)
}

func logRetry(task string, attempt int, err error) {
	reason := "request_failed"
	for _, category := range []string{"model_http_status_", "model_response_too_large", "invalid_ollama_response", "invalid_openai_response", "invalid_structured_output", "model_returned_empty_result"} {
		if strings.HasPrefix(err.Error(), category) {
			reason = category
			break
		}
	}
	// Provider errors may contain response-derived keys or request URLs. Keep
	// retry logs useful without writing model content or credentials into logs.
	slog.Warn("model generation attempt failed", "task", task, "attempt", attempt+1, "reason", reason)
}

func waitForRetry(ctx context.Context, attempt int) error {
	if attempt >= 2 {
		return nil
	}
	timer := time.NewTimer(time.Duration(attempt+1) * 250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (c Client) Embed(ctx context.Context, inputs []string) ([][]float64, error) {
	if c.Model == "" || len(inputs) == 0 {
		return nil, errors.New("embedding_model_not_configured")
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	endpoint := strings.TrimRight(c.BaseURL, "/")
	var body any
	switch c.Provider {
	case "ollama":
		endpoint += "/api/embed"
		body = map[string]any{"model": c.Model, "input": inputs}
	case "openai-compatible":
		endpoint += "/embeddings"
		body = map[string]any{"model": c.Model, "input": inputs}
	default:
		return nil, errors.New("unsupported_model_provider")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("invalid_model_base_url")
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (32<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 32<<20 {
		return nil, errors.New("embedding_response_too_large")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("embedding_http_status_%d", response.StatusCode)
	}
	if c.Provider == "ollama" {
		var result struct {
			Embeddings [][]float64 `json:"embeddings"`
		}
		if err = json.Unmarshal(data, &result); err != nil || !validEmbeddings(result.Embeddings, len(inputs)) {
			return nil, errors.New("invalid_ollama_embedding_response")
		}
		return result.Embeddings, nil
	}
	var result struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err = json.Unmarshal(data, &result); err != nil || len(result.Data) != len(inputs) {
		return nil, errors.New("invalid_openai_embedding_response")
	}
	vectors := make([][]float64, len(inputs))
	for _, item := range result.Data {
		if item.Index < 0 || item.Index >= len(vectors) || len(item.Embedding) == 0 || vectors[item.Index] != nil {
			return nil, errors.New("invalid_openai_embedding_response")
		}
		vectors[item.Index] = item.Embedding
	}
	if !validEmbeddings(vectors, len(inputs)) {
		return nil, errors.New("invalid_openai_embedding_response")
	}
	return vectors, nil
}

func validEmbeddings(vectors [][]float64, expected int) bool {
	if len(vectors) != expected || expected == 0 {
		return false
	}
	dimensions := len(vectors[0])
	if dimensions == 0 {
		return false
	}
	for _, vector := range vectors {
		if len(vector) != dimensions {
			return false
		}
		for _, value := range vector {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return false
			}
		}
	}
	return true
}

func extract(provider string, data []byte) ([]byte, error) {
	if provider == "ollama" {
		var response struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(data, &response) != nil || response.Message.Content == "" {
			return nil, errors.New("invalid_ollama_response")
		}
		return []byte(response.Message.Content), nil
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &response) != nil || len(response.Choices) == 0 || response.Choices[0].Message.Content == "" {
		return nil, errors.New("invalid_openai_response")
	}
	return []byte(response.Choices[0].Message.Content), nil
}
func decodeStrict(data []byte, output any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil {
		return fmt.Errorf("invalid_structured_output: %w", err)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return errors.New("invalid_structured_output_trailing_data")
	}
	return nil
}
func isEmpty(output any) bool {
	value := reflect.ValueOf(output)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return true
	}
	value = value.Elem()
	return value.IsZero()
}

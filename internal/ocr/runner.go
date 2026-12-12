package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
)

const MaxResponseBytes = 8 << 20

type Request struct {
	Protocol string `json:"protocol"`
	Path     string `json:"path"`
	Pages    []int  `json:"pages"`
}

type Page struct {
	Page       int     `json:"page"`
	Text       string  `json:"text"`
	Heading    string  `json:"heading,omitempty"`
	Confidence float64 `json:"confidence"`
}

type Response struct {
	Pages []Page `json:"pages"`
}

type Runner interface {
	Recognize(context.Context, string, []int) ([]Page, error)
}

type Executable struct{ Path string }

func (e Executable) Recognize(ctx context.Context, document string, pages []int) ([]Page, error) {
	if !filepath.IsAbs(e.Path) {
		return nil, errors.New("ocr_executable_must_be_absolute")
	}
	info, err := os.Lstat(e.Path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("ocr_executable_is_not_a_regular_file")
	}
	payload, err := json.Marshal(Request{Protocol: "course-generator-ocr/v1", Path: document, Pages: pages})
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, e.Path, "--course-generator-ocr-v1")
	command.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = command.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(stdout, MaxResponseBytes+1))
	waitErr := command.Wait()
	if readErr != nil {
		return nil, readErr
	}
	if len(data) > MaxResponseBytes {
		return nil, errors.New("ocr_response_too_large")
	}
	if waitErr != nil {
		return nil, fmt.Errorf("ocr_plugin_failed: %s", truncate(stderr.String(), 500))
	}
	var response Response
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&response); err != nil {
		return nil, fmt.Errorf("invalid_ocr_response: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("invalid_ocr_response_trailing_data")
	}
	wanted := map[int]bool{}
	for _, page := range pages {
		wanted[page] = true
	}
	seen := map[int]bool{}
	for _, page := range response.Pages {
		if !wanted[page.Page] || seen[page.Page] || page.Text == "" || page.Confidence < 0 || page.Confidence > 1 {
			return nil, errors.New("invalid_ocr_page_result")
		}
		seen[page.Page] = true
	}
	sort.Slice(response.Pages, func(i, j int) bool { return response.Pages[i].Page < response.Pages[j].Page })
	return response.Pages, nil
}

func truncate(value string, maximum int) string {
	if len(value) > maximum {
		return value[:maximum]
	}
	return value
}

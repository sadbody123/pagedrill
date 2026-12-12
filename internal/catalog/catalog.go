package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MaxManifestBytes = 4 << 20
const MaxResourceBytes = 500 << 20

type Manifest struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Courses   []Course  `json:"courses"`
}
type Course struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Language    string     `json:"language"`
	License     string     `json:"license"`
	Attribution string     `json:"attribution"`
	Resources   []Resource `json:"resources"`
}
type Resource struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}
type Envelope struct {
	Manifest  Manifest `json:"manifest"`
	Signature string   `json:"signature"`
}
type SyncResult struct {
	Manifest Manifest `json:"manifest"`
	Files    []string `json:"files"`
}

type Client struct {
	HTTP      *http.Client
	PublicKey ed25519.PublicKey
}

func (c Client) Sync(ctx context.Context, manifestURL, destination string) (SyncResult, error) {
	if err := requireHTTPS(manifestURL); err != nil {
		return SyncResult{}, err
	}
	client := secureHTTPClient(httpClientFromContext(ctx, c.HTTP))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return SyncResult{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return SyncResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return SyncResult{}, fmt.Errorf("catalog_http_status_%d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxManifestBytes+1))
	if err != nil {
		return SyncResult{}, err
	}
	if len(data) > MaxManifestBytes {
		return SyncResult{}, errors.New("catalog_manifest_too_large")
	}
	var envelope Envelope
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&envelope); err != nil {
		return SyncResult{}, fmt.Errorf("invalid_catalog_manifest: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return SyncResult{}, errors.New("invalid_catalog_manifest_trailing_data")
	}
	if err = Verify(envelope, c.PublicKey); err != nil {
		return SyncResult{}, err
	}
	if !safeID(envelope.Manifest.ID) {
		return SyncResult{}, errors.New("catalog_manifest_id_invalid")
	}
	result := SyncResult{Manifest: envelope.Manifest}
	courseIDs := map[string]bool{}
	resourceCount := 0
	var totalBytes int64
	for _, course := range envelope.Manifest.Courses {
		if !safeID(course.ID) {
			return SyncResult{}, errors.New("catalog_course_id_invalid")
		}
		if !OpenLicense(course.License) {
			return SyncResult{}, fmt.Errorf("catalog_license_not_open: %s", course.License)
		}
		if strings.TrimSpace(course.Attribution) == "" {
			return SyncResult{}, errors.New("catalog_attribution_required")
		}
		if strings.TrimSpace(course.Title) == "" || courseIDs[course.ID] {
			return SyncResult{}, errors.New("catalog_course_invalid_or_duplicate")
		}
		courseIDs[course.ID] = true
		filenames := map[string]bool{}
		for _, resource := range course.Resources {
			if err := validateResource(resource); err != nil {
				return SyncResult{}, err
			}
			if filenames[resource.Filename] {
				return SyncResult{}, errors.New("catalog_resource_filename_duplicate")
			}
			filenames[resource.Filename] = true
			resourceCount++
			if resourceCount > 10000 || resource.Size > (20<<30)-totalBytes {
				return SyncResult{}, errors.New("catalog_resources_too_large")
			}
			totalBytes += resource.Size
		}
	}
	for _, course := range envelope.Manifest.Courses {
		for _, resource := range course.Resources {
			path, downloadErr := download(ctx, client, resource, filepath.Join(destination, envelope.Manifest.ID, course.ID))
			if downloadErr != nil {
				return SyncResult{}, downloadErr
			}
			result.Files = append(result.Files, path)
		}
	}
	return result, nil
}

func safeID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 || value == "." || value == ".." || filepath.Base(value) != value {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func validateResource(resource Resource) error {
	if err := requireHTTPS(resource.URL); err != nil {
		return err
	}
	if resource.Size <= 0 || resource.Size > MaxResourceBytes {
		return errors.New("catalog_resource_size_invalid")
	}
	if len(resource.SHA256) != 64 {
		return errors.New("catalog_resource_hash_invalid")
	}
	if _, err := hex.DecodeString(resource.SHA256); err != nil {
		return errors.New("catalog_resource_hash_invalid")
	}
	name := filepath.Base(resource.Filename)
	if name == "." || name == "" || name != resource.Filename || strings.ContainsAny(resource.Filename, `/\\`) || !supportedResource(resource.Filename) {
		return errors.New("catalog_resource_filename_invalid")
	}
	return nil
}

func supportedResource(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf", ".pptx", ".docx", ".md", ".markdown", ".txt":
		return true
	default:
		return false
	}
}

type httpClientKey struct{}

func WithHTTPClient(ctx context.Context, client *http.Client) context.Context {
	return context.WithValue(ctx, httpClientKey{}, client)
}

func httpClientFromContext(ctx context.Context, fallback *http.Client) *http.Client {
	if ctx != nil {
		if client, ok := ctx.Value(httpClientKey{}).(*http.Client); ok && client != nil {
			return client
		}
	}
	return fallback
}

func secureHTTPClient(source *http.Client) *http.Client {
	client := &http.Client{Timeout: 30 * time.Second}
	if source != nil {
		clone := *source
		client = &clone
		if client.Timeout == 0 {
			client.Timeout = 30 * time.Second
		}
	}
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if err := requireHTTPS(request.URL.String()); err != nil {
			return err
		}
		if previous != nil {
			return previous(request, via)
		}
		if len(via) >= 10 {
			return errors.New("catalog_too_many_redirects")
		}
		return nil
	}
	return client
}

func Verify(envelope Envelope, key ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize {
		return errors.New("catalog_public_key_missing")
	}
	payload, err := json.Marshal(envelope.Manifest)
	if err != nil {
		return err
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil {
		return errors.New("catalog_signature_invalid")
	}
	if !ed25519.Verify(key, payload, signature) {
		return errors.New("catalog_signature_invalid")
	}
	return nil
}

func OpenLicense(value string) bool {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "CC0-1.0", "CC-BY-4.0", "CC-BY-SA-4.0", "MIT", "BSD-2-CLAUSE", "BSD-3-CLAUSE", "APACHE-2.0":
		return true
	default:
		return false
	}
}

func download(ctx context.Context, client *http.Client, resource Resource, destination string) (string, error) {
	if err := validateResource(resource); err != nil {
		return "", err
	}
	name := filepath.Base(resource.Filename)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, resource.URL, nil)
	if err != nil {
		return "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("catalog_resource_http_status_%d", response.StatusCode)
	}
	if err = os.MkdirAll(destination, 0o700); err != nil {
		return "", err
	}
	temporary, err := os.CreateTemp(destination, ".download-*")
	if err != nil {
		return "", err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(temporary, hash), io.LimitReader(response.Body, resource.Size+1))
	closeErr := temporary.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if written != resource.Size {
		return "", errors.New("catalog_resource_size_mismatch")
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), resource.SHA256) {
		return "", errors.New("catalog_resource_hash_mismatch")
	}
	final := filepath.Join(destination, name)
	if info, statErr := os.Stat(final); statErr == nil && info.Size() == resource.Size {
		digest, hashErr := fileHash(final)
		if hashErr == nil && strings.EqualFold(digest, resource.SHA256) {
			return final, nil
		}
		if removeErr := os.Remove(final); removeErr != nil {
			return "", removeErr
		}
	}
	if err = os.Rename(temporaryName, final); err != nil {
		return "", err
	}
	return final, nil
}

func fileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func requireHTTPS(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return errors.New("catalog_https_required")
	}
	return nil
}

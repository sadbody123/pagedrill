package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestSignedCatalogDownloadsVerifiedOpenResource(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("# Open course\n\nEvidence grounded learning.")
	digest := sha256.Sum256(content)
	var encoded []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/lesson.md" {
			writer.Write(content)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.Write(encoded)
	}))
	defer server.Close()
	manifest := Manifest{ID: "open-courses", Name: "Open Courses", Version: "1", UpdatedAt: time.Unix(0, 0).UTC(), Courses: []Course{{ID: "ml", Title: "Machine Learning", Language: "en", License: "CC-BY-4.0", Attribution: "Example University", Resources: []Resource{{URL: server.URL + "/lesson.md", Filename: "lesson.md", Size: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}}}}}
	payload, _ := json.Marshal(manifest)
	encoded, _ = json.Marshal(Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	destination := t.TempDir()
	client := Client{HTTP: server.Client(), PublicKey: public}
	result, err := client.Sync(context.Background(), server.URL+"/catalog.json", destination)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 1 || filepath.Base(result.Files[0]) != "lesson.md" {
		t.Fatalf("unexpected result: %#v", result)
	}
	second, err := client.Sync(context.Background(), server.URL+"/catalog.json", destination)
	if err != nil || len(second.Files) != 1 || second.Files[0] != result.Files[0] {
		t.Fatalf("catalog sync is not idempotent: %#v %v", second, err)
	}

	manifest.Courses[0].License = "All rights reserved"
	payload, _ = json.Marshal(manifest)
	encoded, _ = json.Marshal(Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	_, err = (Client{HTTP: server.Client(), PublicKey: public}).Sync(context.Background(), server.URL+"/catalog.json", t.TempDir())
	if err == nil || fmt.Sprint(err) != "catalog_license_not_open: All rights reserved" {
		t.Fatalf("closed license accepted: %v", err)
	}
}

func TestCatalogRejectsPathLikeIdentifiers(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	manifest := Manifest{ID: "../outside", Name: "Unsafe", Version: "1"}
	payload, _ := json.Marshal(manifest)
	envelope, _ := json.Marshal(Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) { _, _ = writer.Write(envelope) }))
	defer server.Close()
	_, err := (Client{HTTP: server.Client(), PublicKey: public}).Sync(context.Background(), server.URL, t.TempDir())
	if err == nil || err.Error() != "catalog_manifest_id_invalid" {
		t.Fatalf("unsafe catalog id accepted: %v", err)
	}
}

func TestCatalogRejectsTamperedManifest(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	manifest := Manifest{ID: "x", Name: "x"}
	payload, _ := json.Marshal(manifest)
	envelope := Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))}
	envelope.Manifest.Name = "tampered"
	if Verify(envelope, public) == nil {
		t.Fatal("tampered manifest accepted")
	}
}

func TestCatalogRejectsPlainHTTPAndRetriesAfterCancel(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("# Open course\n\nEvidence grounded learning.")
	digest := sha256.Sum256(content)
	var encoded []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/lesson.md" {
			writer.Write(content)
			return
		}
		writer.Write(encoded)
	}))
	defer server.Close()
	manifest := Manifest{ID: "open-courses", Name: "Open Courses", Version: "1", UpdatedAt: time.Unix(0, 0).UTC(), Courses: []Course{{ID: "ml", Title: "Machine Learning", Language: "en", License: "CC-BY-4.0", Attribution: "Example University", Resources: []Resource{{URL: server.URL + "/lesson.md", Filename: "lesson.md", Size: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}}}}}
	payload, _ := json.Marshal(manifest)
	encoded, _ = json.Marshal(Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	client := Client{HTTP: server.Client(), PublicKey: public}
	if _, err = client.Sync(context.Background(), "http://example.com/catalog.json", t.TempDir()); err == nil || err.Error() != "catalog_https_required" {
		t.Fatalf("plain HTTP catalog accepted: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = client.Sync(cancelled, server.URL+"/catalog.json", t.TempDir()); err == nil {
		t.Fatal("cancelled catalog sync continued")
	}
	result, err := client.Sync(context.Background(), server.URL+"/catalog.json", t.TempDir())
	if err != nil || len(result.Files) != 1 {
		t.Fatalf("retry after cancel failed: %#v %v", result, err)
	}
	manifest.Courses[0].Resources[0].Size++
	payload, _ = json.Marshal(manifest)
	encoded, _ = json.Marshal(Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	if _, err = client.Sync(context.Background(), server.URL+"/catalog.json", t.TempDir()); err == nil || err.Error() != "catalog_resource_size_mismatch" {
		t.Fatalf("size mismatch accepted: %v", err)
	}
}

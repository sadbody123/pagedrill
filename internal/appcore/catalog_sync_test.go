package appcore

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/sadbody123/pagedrill/internal/catalog"
	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestSyncCatalogImportsSignedOpenResource(t *testing.T) {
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
	defer server.Close()
	manifest := catalog.Manifest{ID: "open-courses", Name: "Open Courses", Version: "1", UpdatedAt: time.Unix(0, 0).UTC(), Courses: []catalog.Course{{ID: "ml", Title: "机器学习", Language: "zh", License: "CC-BY-4.0", Attribution: "示例大学", Resources: []catalog.Resource{{URL: server.URL + "/lesson.md", Filename: "lesson.md", Size: int64(len(content)), SHA256: hex.EncodeToString(digest[:])}}}}}
	payload, _ := json.Marshal(manifest)
	encoded, _ = json.Marshal(catalog.Envelope{Manifest: manifest, Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(private, payload))})
	root := t.TempDir()
	core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := catalog.WithHTTPClient(context.Background(), server.Client())
	result, appErr := core.SyncCatalogNow(ctx, domain.CatalogSyncInput{ManifestURL: server.URL + "/catalog.json", PublicKey: base64.StdEncoding.EncodeToString(public)}, nil)
	if appErr != nil {
		t.Fatal(appErr)
	}
	if result.Courses != 1 || result.Imported != 1 || result.ManifestID != "open-courses" {
		t.Fatalf("catalog import did not complete: %#v", result)
	}
	var units int
	var license string
	if err = core.Database().QueryRow(`SELECT COUNT(*) FROM content_units`).Scan(&units); err != nil || units == 0 {
		t.Fatalf("catalog resource was not indexed: %d %v", units, err)
	}
	if err = core.Database().QueryRow(`SELECT license_note FROM documents`).Scan(&license); err != nil || license == "" {
		t.Fatalf("catalog attribution was not stored: %q %v", license, err)
	}
}

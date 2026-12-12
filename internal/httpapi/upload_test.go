package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

type uploadFixture struct{ name, body string }

func uploadHTTP(t *testing.T, s *Server, files ...uploadFixture) (int, []byte) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, file := range files {
		part, err := form.CreateFormFile("files", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(part, file.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return uploadHTTPRequest(t, s, "/api/upload", &body, form.FormDataContentType())
}

// Unlike a direct core call, these regressions exercise the real HTTP handler,
// multipart parser, opaque upload IDs and RPC filesystem boundary over loopback.
func uploadHTTPRequest(t *testing.T, s *Server, path string, body io.Reader, contentType string) (int, []byte) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, "http://"+s.Host+path, body)
	if err != nil {
		t.Fatal(err)
	}
	request.AddCookie(&http.Cookie{Name: "cg_session", Value: s.Token})
	request.Header.Set("X-CSRF-Token", s.Token)
	request.Header.Set("Content-Type", contentType)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data
}

func liveUploadServer(t *testing.T) *Server {
	t.Helper()
	s := testServer(t)
	httpServer := httptest.NewServer(s)
	s.Host = strings.TrimPrefix(httpServer.URL, "http://")
	t.Cleanup(httpServer.Close)
	return s
}

func requireNoTemporaryUploads(t *testing.T, s *Server) {
	t.Helper()
	s.mu.Lock()
	remaining := len(s.uploads)
	s.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("opaque upload IDs retained: %d", remaining)
	}
	entries, err := os.ReadDir(filepath.Join(s.Core.DataDir(), "web-uploads"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary upload files or directories retained: %d", len(entries))
	}
}

func TestHTTPUploadsPreservePortableNamesAndDoNotOverwrite(t *testing.T) {
	s := liveUploadServer(t)
	library := rpcTest[domain.Library](t, s, "CreateLibrary", domain.CreateLibraryInput{Name: "Upload names", Language: "zh"})
	files := []uploadFixture{
		{`C:\fakepath\SQL 笔记.md`, "# 第一份\n\nWHERE 过滤记录。\n"},
		{"../../outside/SQL 笔记.md", "# 第二份\n\nNULL 表示未知。\n"},
	}
	status, data := uploadHTTP(t, s, files...)
	if status != http.StatusOK {
		t.Fatalf("upload failed: %d %s", status, data)
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] == ids[1] {
		t.Fatal("same-name uploads must have independent opaque IDs")
	}
	for index, id := range ids {
		s.mu.Lock()
		file := s.uploads[id]
		s.mu.Unlock()
		if filepath.Base(file) != "SQL 笔记.md" || filepath.Base(filepath.Dir(file)) != id {
			t.Fatalf("original name or opaque directory lost: %s", file)
		}
		rel, err := filepath.Rel(filepath.Join(s.Core.DataDir(), "web-uploads"), file)
		if err != nil || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			t.Fatal("upload escaped the temporary root")
		}
		content, err := os.ReadFile(file)
		if err != nil || string(content) != files[index].body {
			t.Fatal("same-name upload overwritten", err)
		}
	}
	// Valid IDs preceding an arbitrary server path must not be partially claimed.
	invalid, _ := json.Marshal(map[string]any{"args": []any{domain.ImportSourcesInput{LibraryID: library.ID, Paths: []string{ids[0], `C:\private.txt`}}}})
	status, _ = uploadHTTPRequest(t, s, "/api/rpc/ImportSources", bytes.NewReader(invalid), "application/json")
	if status == http.StatusOK {
		t.Fatal("an arbitrary server path was accepted")
	}
	s.mu.Lock()
	remaining := len(s.uploads)
	s.mu.Unlock()
	if remaining != 2 {
		t.Fatal("a rejected ID list consumed valid uploads")
	}
	input, _ := json.Marshal(map[string]any{"args": []any{domain.ImportSourcesInput{LibraryID: library.ID, Paths: ids}}})
	status, data = uploadHTTPRequest(t, s, "/api/rpc/ImportSources", bytes.NewReader(input), "application/json")
	if status != http.StatusOK {
		t.Fatalf("import failed: %d %s", status, data)
	}
	rows, err := s.Core.Database().Query(`SELECT title,stored_path FROM documents WHERE library_id=?`, library.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var title, stored string
		if err := rows.Scan(&title, &stored); err != nil {
			t.Fatal(err)
		}
		if title != "SQL 笔记" || filepath.Base(stored) != "SQL 笔记.md" {
			t.Fatalf("source title no longer matches the uploaded document: %q, %s", title, stored)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected two independent documents, got %d", count)
	}
	requireNoTemporaryUploads(t, s)
	status, _ = uploadHTTPRequest(t, s, "/api/rpc/ImportSources", bytes.NewReader(input), "application/json")
	if status == http.StatusOK {
		t.Fatal("consumed upload IDs remained reusable")
	}
}

func TestHTTPUploadRollbackAndFailedImportRemoveTemporaryDirectories(t *testing.T) {
	s := liveUploadServer(t)
	status, _ := uploadHTTP(t, s, uploadFixture{"valid.md", "# SQL\n\nA valid document."}, uploadFixture{"unsupported.exe", "unsupported"})
	if status == http.StatusOK {
		t.Fatal("unsupported file accepted")
	}
	requireNoTemporaryUploads(t, s)
	library := rpcTest[domain.Library](t, s, "CreateLibrary", domain.CreateLibraryInput{Name: "Failed parser", Language: "en"})
	status, data := uploadHTTP(t, s, uploadFixture{"broken.pdf", "not a PDF"})
	if status != http.StatusOK {
		t.Fatalf("upload unexpectedly failed: %d %s", status, data)
	}
	var ids []string
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(map[string]any{"args": []any{domain.ImportSourcesInput{LibraryID: library.ID, Paths: ids}}})
	status, _ = uploadHTTPRequest(t, s, "/api/rpc/ImportSources", bytes.NewReader(input), "application/json")
	if status == http.StatusOK {
		t.Fatal("invalid PDF imported")
	}
	requireNoTemporaryUploads(t, s)
}

func TestUploadFilenameRejectsPathComponentsAndNormalizesHostRestrictions(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"../safe.md", "safe.md"}, {`C:\private\safe.md`, "safe.md"},
		{`\\host\share\safe.md`, "safe.md"}, {"SQL 笔记.md", "SQL 笔记.md"},
		{"CON.md", "_CON.md"}, {"lpt1.txt", "_lpt1.txt"},
		{"bad:name?.md ", "bad_name_.md"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			name, err := uploadFilename(tc.input)
			if err != nil || name != tc.want {
				t.Fatalf("got %q %v; want %q", name, err, tc.want)
			}
		})
	}
	for _, name := range []string{"", ".", "..", "../", strings.Repeat("a", 241) + ".md"} {
		if _, err := uploadFilename(name); err == nil {
			t.Fatalf("invalid name %q accepted", name)
		}
	}
}

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/learningpack"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	core, err := appcore.New(appcore.Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	s, err := New(core, "127.0.0.1:17373", fstest.MapFS{"index.html": {Data: []byte("real frontend")}})
	if err != nil {
		t.Fatal(err)
	}
	s.Packs.Grade = learningpack.GradeSQL
	return s
}
func call(s *Server, method, path string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+s.Host+path, bytes.NewReader(body))
	r.AddCookie(&http.Cookie{Name: "cg_session", Value: s.Token})
	r.Header.Set("X-CSRF-Token", s.Token)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func rpcTest[T any](t *testing.T, s *Server, name string, args ...any) T {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"args": args})
	r := call(s, "POST", "/api/rpc/"+name, b)
	if r.Code != 200 {
		t.Fatalf("%s: %d %s", name, r.Code, r.Body.String())
	}
	var result T
	if err := json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func TestOfflineAssetsHaveExplicitMediaTypes(t *testing.T) {
	s := testServer(t)
	s.Assets = fstest.MapFS{
		"pagedrill.svg":     {Data: []byte("<svg/>")},
		"assets/mono.woff2": {Data: []byte("wOF2")},
	}
	for path, expected := range map[string]string{
		"/pagedrill.svg":     "image/svg+xml",
		"/assets/mono.woff2": "font/woff2",
	} {
		r := call(s, http.MethodGet, path, nil)
		if r.Code != http.StatusOK || r.Header().Get("Content-Type") != expected || r.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("unexpected response for %s: %d %v", path, r.Code, r.Header())
		}
	}
}

func TestStartupPreservesLocalPackageWithSameIDAndVersion(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	core, err := appcore.New(appcore.Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	local := learningpack.Flagship()
	local.Title = "Local study project"
	local.ContentHash = local.Hash()
	packs := core.Packages()
	if _, err = packs.Install(ctx, local); err != nil {
		t.Fatal(err)
	}
	if err = packs.MarkRead(ctx, local.ContentHash, "filter"); err != nil {
		t.Fatal(err)
	}
	s, err := New(core, "127.0.0.1:17373", fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	installed := rpcTest[[]learningpack.Summary](t, s, "ListPackages")
	if len(installed) != 1 || installed[0].Hash != local.ContentHash || installed[0].Title != local.Title || installed[0].Reviewed {
		t.Fatalf("unexpected replacement or trust change: %+v", installed)
	}
	progress := rpcTest[learningpack.Progress](t, s, "PackageProgress", local.ContentHash)
	if len(progress.ReadSkillIDs) != 1 || progress.ReadSkillIDs[0] != "filter" {
		t.Fatal("lost the existing package's reading record")
	}
	if _, err = packs.Install(ctx, learningpack.Flagship()); !errors.Is(err, learningpack.ErrVersionConflict) {
		t.Fatalf("explicit import did not report version conflict: %v", err)
	}
	if _, err = core.Database().ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		t.Fatal(err)
	}
	if _, err = New(core, "127.0.0.1:17373", fstest.MapFS{}); err == nil || errors.Is(err, learningpack.ErrVersionConflict) {
		t.Fatalf("database write failure misidentified as a version conflict: %v", err)
	}
}

func TestSessionOriginAndFilesystemBoundary(t *testing.T) {
	s := testServer(t)
	for _, tc := range []struct {
		name, host, origin, token, cookie string
		status                            int
	}{
		{"missing session", s.Host, "", s.Token, "", 401}, {"missing token", s.Host, "", "", s.Token, 403},
		{"cross origin", s.Host, "https://evil.example", s.Token, s.Token, 403}, {"rebound host", "evil.example", "", s.Token, s.Token, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://"+tc.host+"/api/rpc/ListPackages", strings.NewReader(`{"args":[]}`))
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-CSRF-Token", tc.token)
			r.AddCookie(&http.Cookie{Name: "cg_session", Value: tc.cookie})
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatal(w.Code)
			}
		})
	}
	r := httptest.NewRequest("GET", "http://"+s.Host+"/api/session", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("missing session protection")
	}
	for _, name := range []string{"DocumentPath", "RestoreBackup", "Quit", "GradeSQL"} {
		if w := call(s, "POST", "/api/rpc/"+name, []byte(`{"args":[]}`)); w.Code != 404 {
			t.Fatal("unsafe method exposed", name)
		}
	}
	b, _ := json.Marshal(map[string]any{"args": []any{domain.ImportSourcesInput{LibraryID: "unused", Paths: []string{`C:\private.txt`}}}})
	if w := call(s, "POST", "/api/rpc/ImportSources", b); w.Code == 200 {
		t.Fatal("server path accepted")
	}
}

func TestHTTPPackageJourneyUploadAndPortableExport(t *testing.T) {
	s := testServer(t)
	ctx := context.Background()
	list := rpcTest[[]learningpack.Summary](t, s, "ListPackages")
	if len(list) != 1 {
		t.Fatal(list)
	}
	hash := list[0].Hash
	p := rpcTest[learningpack.Package](t, s, "GetPackage", hash)
	if p.Questions[0].Solution != "" || len(p.Questions[0].Fixtures) > 0 {
		t.Fatal("answers exposed")
	}
	a := rpcTest[learningpack.Assessment](t, s, "StartAssessment", hash, "pretest")
	a = rpcTest[learningpack.Assessment](t, s, "SubmitAssessment", a.ID, a.ItemIDs[0], "SELECT name FROM people WHERE score >= 70", int64(1200))
	if len(a.Responses) != 1 || !a.Responses[0].Correct {
		t.Fatal(a.Responses)
	}
	a = rpcTest[learningpack.Assessment](t, s, "SubmitAssessment", a.ID, a.ItemIDs[0], "SELECT 0", int64(99))
	if len(a.Responses) != 1 || !a.Responses[0].Correct {
		t.Fatal("duplicate not stable")
	}
	zip := call(s, "GET", "/api/packages/export/"+hash, nil)
	if zip.Code != 200 {
		t.Fatal(zip.Body.String())
	}
	decoded, err := learningpack.Decode(zip.Body.Bytes())
	if err != nil || decoded.ContentHash != hash {
		t.Fatal(err)
	}
	other := testServer(t)
	r := call(other, "POST", "/api/packages/import", zip.Body.Bytes())
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	progress, err := other.Packs.Progress(ctx, hash)
	if err != nil || len(progress.Assessments) != 0 {
		t.Fatal("private answers traveled with content", err)
	}
	records := call(s, "GET", "/api/progress/export/"+hash, nil)
	if !strings.Contains(records.Body.String(), "SELECT name FROM people") {
		t.Fatal("record export missing answer")
	}
	library := rpcTest[domain.Library](t, s, "CreateLibrary", domain.CreateLibraryInput{Name: "My material", Language: "en"})
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	f, _ := form.CreateFormFile("files", "notes.md")
	io.WriteString(f, "# SQL\n\nWHERE filters rows before grouping. NULL is missing data.\n")
	form.Close()
	req := httptest.NewRequest("POST", "http://"+s.Host+"/api/upload", &body)
	req.AddCookie(&http.Cookie{Name: "cg_session", Value: s.Token})
	req.Header.Set("X-CSRF-Token", s.Token)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var ids []string
	json.Unmarshal(w.Body.Bytes(), &ids)
	rpcTest[domain.JobRef](t, s, "ImportSources", domain.ImportSourcesInput{LibraryID: library.ID, Paths: ids})
	state := rpcTest[domain.BootstrapState](t, s, "Bootstrap")
	if len(state.Libraries) != 1 || state.Libraries[0].DocumentCount != 1 {
		t.Fatal(state.Libraries)
	}
}

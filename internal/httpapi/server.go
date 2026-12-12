// Package httpapi is the loopback transport for the shared Go application core.
package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/learningpack"
)

type Server struct {
	Core    *appcore.Core
	Packs   *learningpack.Service
	Token   string
	Host    string
	Assets  fs.FS
	mu      sync.Mutex
	subs    map[chan []byte]bool
	uploads map[string]string
}

func New(core *appcore.Core, host string, assets fs.FS) (*Server, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	s := &Server{Core: core, Packs: core.Packages(), Token: hex.EncodeToString(b), Host: host, Assets: assets, subs: map[chan []byte]bool{}, uploads: map[string]string{}}
	if _, err := s.Packs.Install(context.Background(), learningpack.Flagship()); err != nil {
		if !errors.Is(err, learningpack.ErrVersionConflict) {
			return nil, err
		}
		// Only startup may keep a locally edited package in this slot.
		// Explicit imports must still report the conflict to the learner.
		slog.Warn("Skipped bundled SQL package: a different local package already uses this ID and version")
	}
	core.SetEventSink(s.emit)
	return s, nil
}

// Methods is an explicit allowlist. Filesystem paths, process exit, backup
// restoration and arbitrary SQL are never exposed as general RPC methods.
func (s *Server) Methods() map[string]any {
	c := s.Core
	p := s.Packs
	return map[string]any{
		"Bootstrap": c.Bootstrap, "CreateLibrary": c.CreateLibrary, "SetLibraryCloudProcessing": c.SetLibraryCloudProcessing, "ListDiscoveries": c.ListDiscoveries, "ResumeDiscovery": c.ResumeDiscovery,
		"QueueDiscovery": c.QueueDiscovery, "QueueDiagnostic": c.QueueDiagnostic, "QueueCourse": c.QueueCourse, "QueuePractice": c.QueuePractice, "SubmitResponse": c.SubmitResponse, "SubmitPractice": c.SubmitPractice,
		"GetCourse": c.GetCourse, "ListCourses": c.ListCourses, "CompletePage": c.CompletePage, "ForceConcept": c.ForceConcept, "GetSettings": c.GetSettings, "SaveSettings": c.SaveSettings, "SaveAPIKey": c.SaveAPIKey, "HasAPIKey": c.HasAPIKey, "CheckForUpdates": c.CheckForUpdates, "CancelJob": c.CancelJob, "RetryJob": c.RetryJob, "SyncCatalog": c.SyncCatalog,
		"ListPackages": p.List, "GetPackage": func(ctx context.Context, hash string) (learningpack.Package, error) {
			v, _, e := p.Get(ctx, hash)
			return v.Public(), e
		}, "PackageProgress": p.Progress, "StartAssessment": p.Start, "GetAssessment": p.Assessment, "SubmitAssessment": p.Submit, "AssessmentHint": p.Hint, "DueReviews": p.Due,
		"ImportSources": s.importSources, "MarkLessonRead": p.MarkRead, "TryPractice": p.TryPractice,
	}
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	if r.Host != s.Host {
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.Host {
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" {
		http.Error(w, "cross-site request", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/api/session" && r.Method == "GET" {
		http.SetCookie(w, &http.Cookie{Name: "cg_session", Value: s.Token, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
		write(w, map[string]string{"token": s.Token})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		cookie, err := r.Cookie("cg_session")
		if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(s.Token)) != 1 {
			http.Error(w, "session required", 401)
			return
		}
		if r.Method != "GET" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.Token)) != 1 {
			http.Error(w, "session token required", 403)
			return
		}
		s.api(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "method not allowed", 405)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	if strings.Contains(name, "..") || strings.Contains(name, "\\") {
		http.NotFound(w, r)
		return
	}
	if _, err := fs.Stat(s.Assets, name); err != nil {
		name = "index.html"
	}
	data, err := fs.ReadFile(s.Assets, name)
	if err != nil {
		http.Error(w, "Frontend missing. Run npm run frontend:build before building the server.", 503)
		return
	}
	switch filepath.Ext(name) {
	case ".js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	}
	w.Write(data)
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	if path == "events" && r.Method == "GET" {
		s.events(w, r)
		return
	}
	if strings.HasPrefix(path, "rpc/") && r.Method == "POST" {
		s.rpc(w, r, strings.TrimPrefix(path, "rpc/"))
		return
	}
	if path == "upload" && r.Method == "POST" {
		s.upload(w, r)
		return
	}
	if path == "packages/import" && r.Method == "POST" {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, learningpack.MaxArchiveSize))
		if err != nil {
			fail(w, err)
			return
		}
		p, err := learningpack.Decode(data)
		if err != nil {
			fail(w, err)
			return
		}
		v, err := s.Packs.Install(r.Context(), p)
		if err != nil {
			fail(w, err)
			return
		}
		write(w, v)
		return
	}
	if strings.HasPrefix(path, "packages/export/") && r.Method == "GET" {
		p, _, err := s.Packs.Get(r.Context(), strings.TrimPrefix(path, "packages/export/"))
		if err != nil {
			fail(w, err)
			return
		}
		s.exportPack(w, p)
		return
	}
	if strings.HasPrefix(path, "courses/export/") && r.Method == "GET" {
		p, err := s.Core.CoursePackage(r.Context(), strings.TrimPrefix(path, "courses/export/"))
		if err != nil {
			fail(w, err)
			return
		}
		s.exportPack(w, p)
		return
	}
	if strings.HasPrefix(path, "progress/export/") && r.Method == "GET" {
		p, err := s.Packs.Progress(r.Context(), strings.TrimPrefix(path, "progress/export/"))
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="learning-records.json"`)
		write(w, p)
		return
	}
	if strings.HasPrefix(path, "jobs/") && r.Method == "GET" {
		s.job(w, r, strings.TrimPrefix(path, "jobs/"))
		return
	}
	if strings.HasPrefix(path, "documents/") && r.Method == "GET" {
		p, err := s.Core.DocumentPath(r.Context(), strings.TrimPrefix(path, "documents/"))
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(filepath.Base(p), `"`, "")+`"`)
		http.ServeFile(w, r, p)
		return
	}
	if strings.HasPrefix(path, "pptx/") && r.Method == "GET" {
		p, err := s.Core.CoursePPTXPath(r.Context(), strings.TrimPrefix(path, "pptx/"))
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="course.pptx"`)
		http.ServeFile(w, r, p)
		return
	}
	http.NotFound(w, r)
}
func (s *Server) exportPack(w http.ResponseWriter, p learningpack.Package) {
	data, err := learningpack.Encode(p)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+p.ID+"-"+p.Version+`.zip"`)
	w.Write(data)
}
func (s *Server) rpc(w http.ResponseWriter, r *http.Request, name string) {
	fn, ok := s.Methods()[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	var input struct {
		Args []json.RawMessage `json:"args"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		fail(w, err)
		return
	}
	if d.Decode(new(any)) != io.EOF {
		fail(w, fmt.Errorf("trailing request data"))
		return
	}
	f := reflect.ValueOf(fn)
	t := f.Type()
	values := []reflect.Value{}
	offset := 0
	if t.NumIn() > 0 && t.In(0) == reflect.TypeFor[context.Context]() {
		values = append(values, reflect.ValueOf(r.Context()))
		offset = 1
	}
	if len(input.Args) != t.NumIn()-offset {
		fail(w, fmt.Errorf("invalid argument count"))
		return
	}
	for i, arg := range input.Args {
		v := reflect.New(t.In(i + offset))
		decoder := json.NewDecoder(bytes.NewReader(arg))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(v.Interface()); err != nil {
			fail(w, err)
			return
		}
		values = append(values, v.Elem())
	}
	results := f.Call(values)
	var value any
	for _, result := range results {
		if result.Type().Implements(reflect.TypeFor[error]()) {
			if !result.IsNil() {
				fail(w, result.Interface().(error))
				return
			}
		} else {
			value = result.Interface()
		}
	}
	write(w, value)
}
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		fail(w, err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File["files"]
	if len(files) == 0 || len(files) > 50 {
		fail(w, fmt.Errorf("select 1–50 files"))
		return
	}
	dir := filepath.Join(s.Core.DataDir(), "web-uploads")
	if err := os.MkdirAll(dir, 0700); err != nil {
		fail(w, err)
		return
	}
	ids := []string{}
	committed := false
	defer func() {
		if committed {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range ids {
			removeUpload(s.uploads[id])
			delete(s.uploads, id)
		}
	}()
	for _, header := range files {
		name, err := uploadFilename(header.Filename)
		if err != nil {
			fail(w, err)
			return
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".pdf", ".pptx", ".docx", ".md", ".markdown", ".txt":
		default:
			fail(w, fmt.Errorf("unsupported file type"))
			return
		}
		in, err := header.Open()
		if err != nil {
			fail(w, err)
			return
		}
		// The random directory is the opaque upload ID. Keeping the original
		// basename inside it preserves useful document titles without allowing
		// user-controlled paths or collisions between identically named files.
		uploadDir, err := os.MkdirTemp(dir, "upload-")
		if err != nil {
			in.Close()
			fail(w, err)
			return
		}
		out, err := os.OpenFile(filepath.Join(uploadDir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			in.Close()
			os.Remove(uploadDir)
			fail(w, err)
			return
		}
		_, err = io.Copy(out, in)
		in.Close()
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			removeUpload(out.Name())
			fail(w, fmt.Errorf("upload failed"))
			return
		}
		id := filepath.Base(uploadDir)
		s.mu.Lock()
		s.uploads[id] = out.Name()
		s.mu.Unlock()
		ids = append(ids, id)
	}
	committed = true
	write(w, ids)
}

// uploadFilename flattens both browser path conventions, then normalizes the
// Windows-invalid component characters so the same upload is portable on all
// supported hosts. No client directory is ever joined to the server path.
func uploadFilename(raw string) (string, error) {
	name := path.Base(strings.ReplaceAll(raw, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, ". ")
	if name == "" || name == "." || name == ".." || len(name) > 240 {
		return "", fmt.Errorf("invalid upload filename")
	}
	stem := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	if stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL" ||
		(len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9') {
		name = "_" + name
	}
	return name, nil
}

// All paths passed here are server-created upload files. Remove only the known
// file and its empty per-upload directory; never recursively delete a path.
func removeUpload(file string) {
	if file == "" {
		return
	}
	_ = os.Remove(file)
	_ = os.Remove(filepath.Dir(file))
}

func (s *Server) importSources(ctx context.Context, input domain.ImportSourcesInput) (domain.JobRef, error) {
	s.mu.Lock()
	paths := []string{}
	for _, id := range input.Paths {
		p, ok := s.uploads[id]
		if !ok {
			s.mu.Unlock()
			return domain.JobRef{}, fmt.Errorf("upload the files first; local server paths are not accepted")
		}
		paths = append(paths, p)
	}
	// Claim all IDs only after validating the whole list. Another import must
	// not consume a file while this request is parsing it.
	for _, id := range input.Paths {
		delete(s.uploads, id)
	}
	s.mu.Unlock()
	defer func() {
		for _, path := range paths {
			removeUpload(path)
		}
	}()
	input.Paths = paths
	result, err := s.Core.ImportSourcesSync(ctx, input)
	if err != nil {
		return domain.JobRef{}, err
	}
	if result.Failed > 0 {
		return domain.JobRef{}, fmt.Errorf("已导入 %d 份，%d 份失败：%s", result.Imported, result.Failed, strings.Join(result.Warnings, "; "))
	}
	return domain.JobRef{ID: input.LibraryID, Status: "completed"}, nil
}
func (s *Server) job(w http.ResponseWriter, r *http.Request, id string) {
	var status, result, rawError string
	err := s.Core.Database().QueryRowContext(r.Context(), "SELECT status,COALESCE(result,'null'),COALESCE(error,'null') FROM jobs WHERE id=?", id).Scan(&status, &result, &rawError)
	if err != nil {
		fail(w, err)
		return
	}
	write(w, map[string]any{"id": id, "status": status, "result": json.RawMessage(result), "error": json.RawMessage(rawError)})
}
func (s *Server) emit(name string, value any) {
	b, _ := json.Marshal(value)
	event := []byte("event: " + name + "\ndata: " + string(b) + "\n\n")
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- event:
		default:
		}
	}
}
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	fmt.Fprint(w, ": connected\n\n")
	f.Flush()
	ch := make(chan []byte, 32)
	s.mu.Lock()
	s.subs[ch] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.subs, ch); s.mu.Unlock() }()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			if _, err := w.Write(b); err != nil {
				return
			}
			f.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			f.Flush()
		}
	}
}
func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, err error) {
	var app *domain.AppError
	if !errors.As(err, &app) {
		app = domain.NewError("REQUEST_FAILED", err.Error(), true, "检查输入并重试")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	json.NewEncoder(w).Encode(app)
}

func Listen(ctx context.Context, core *appcore.Core, assets fs.FS, address string, out io.Writer) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("serve binds only to a loopback IP address")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	s, err := New(core, listener.Addr().String(), assets)
	if err != nil {
		return err
	}
	server := &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	core.Start(ctx)
	defer core.Stop()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, path := range s.uploads {
			removeUpload(path)
		}
	}()
	fmt.Fprintf(out, "Open http://%s\n", listener.Addr().String())
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			server.Shutdown(stop)
		case <-done:
		}
	}()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

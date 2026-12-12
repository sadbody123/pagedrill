package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func TestDiscoveryOnlyPersistsConceptEvidenceSuppliedToModel(t *testing.T) {
	for _, scenario := range []string{"retrieved", "invented", "blank", "mixed", "same_library_unretrieved", "other_library"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			core, err := New(Options{DataDir: filepath.Join(root, "app"), LegacyDir: filepath.Join(root, "legacy")})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			library, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Discovery sources", Language: "en"})
			if err != nil {
				t.Fatal(err)
			}
			importSource := func(libraryID, name, body string) {
				t.Helper()
				path := filepath.Join(root, name+".md")
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				result, err := core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: libraryID, Paths: []string{path}})
				if err != nil || result.Imported != 1 {
					t.Fatalf("source import: %#v %v", result, err)
				}
			}
			for index := 0; index < 4; index++ {
				importSource(library.ID, fmt.Sprintf("gradient-%d", index), fmt.Sprintf("# Gradient descent\n\nGradient descent decreases loss with the learning rate in example %d.", index))
			}
			importSource(library.ID, "unrelated", "# Cooking\n\nBoil pasta in salted water.")
			otherLibrary, err := core.CreateLibrary(ctx, domain.CreateLibraryInput{Name: "Other sources", Language: "en"})
			if err != nil {
				t.Fatal(err)
			}
			importSource(otherLibrary.ID, "other-library", "# Gradient descent\n\nGradient descent from an unrelated private source.")
			var unrelatedID, otherID string
			if err = core.store.DB().QueryRowContext(ctx, `SELECT id FROM content_units WHERE library_id=? AND heading='Cooking'`, library.ID).Scan(&unrelatedID); err != nil {
				t.Fatal(err)
			}
			if err = core.store.DB().QueryRowContext(ctx, `SELECT id FROM content_units WHERE library_id=?`, otherLibrary.ID).Scan(&otherID); err != nil {
				t.Fatal(err)
			}
			// A failed generation must not overwrite an existing concept either.
			if _, err = core.store.DB().ExecContext(ctx, `INSERT INTO concepts(id,library_id,name,normalized_name,description,evidence_refs) VALUES('prior-concept',?,'Gradient descent','gradient descent','Original description','[]')`, library.ID); err != nil {
				t.Fatal(err)
			}
			var titleCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				var envelope struct {
					Messages []struct {
						Role    string `json:"role"`
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(request.Body).Decode(&envelope); err != nil {
					t.Errorf("decode model request: %v", err)
					writer.WriteHeader(http.StatusBadRequest)
					return
				}
				var prompt struct {
					Task  string `json:"task"`
					Input struct {
						Evidence []domain.EvidenceRef `json:"evidence"`
					} `json:"input"`
				}
				for _, message := range envelope.Messages {
					if message.Role == "user" {
						if err := json.Unmarshal([]byte(message.Content), &prompt); err != nil {
							t.Errorf("decode model prompt: %v", err)
						}
					}
				}
				var output any
				switch prompt.Task {
				case "concept_map":
					if len(prompt.Input.Evidence) != 4 {
						t.Errorf("expected only four retrieved sources, got %d", len(prompt.Input.Evidence))
						writer.WriteHeader(http.StatusBadRequest)
						return
					}
					ids := []string{prompt.Input.Evidence[0].ContentUnitID}
					for _, evidence := range prompt.Input.Evidence {
						if evidence.ContentUnitID == unrelatedID || evidence.ContentUnitID == otherID {
							t.Error("test setup unexpectedly retrieved an excluded source")
						}
					}
					switch scenario {
					case "invented":
						ids = []string{"invented-source"}
					case "blank":
						ids = []string{""}
					case "mixed":
						ids = append(ids, "invented-source")
					case "same_library_unretrieved":
						ids = []string{unrelatedID}
					case "other_library":
						ids = []string{otherID}
					}
					output = map[string]any{"concepts": []any{map[string]any{"name": "Gradient descent", "description": "New description", "prerequisites": []string{}, "evidence_unit_ids": ids}}}
				case "course_titles":
					titleCalls.Add(1)
					output = map[string]any{"titles": []any{
						map[string]any{"title": "Direction", "score": .9, "reason": "Grounded direction"},
						map[string]any{"title": "Learning rate", "score": .8, "reason": "Grounded steps"},
						map[string]any{"title": "Optimization", "score": .7, "reason": "Grounded practice"},
					}}
				default:
					t.Errorf("unexpected model task: %s", prompt.Task)
					writer.WriteHeader(http.StatusBadRequest)
					return
				}
				body, _ := json.Marshal(output)
				_ = json.NewEncoder(writer).Encode(map[string]any{"message": map[string]string{"content": string(body)}})
			}))
			defer server.Close()
			if err = core.SaveSettings(ctx, domain.Settings{Language: "en", ModelProvider: "ollama", ChatModel: "explicit-evidence-fixture", OllamaURL: server.URL}); err != nil {
				t.Fatal(err)
			}
			session, err := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: "gradient", LibraryID: library.ID, Language: "en", Duration: 30})
			if scenario == "retrieved" {
				if err != nil || len(session.Concepts) != 1 || len(session.Titles) != 3 || titleCalls.Load() != 1 {
					t.Fatalf("valid retrieved citation rejected: %#v %v", session, err)
				}
				var savedRefs string
				if err = core.store.DB().QueryRowContext(ctx, `SELECT evidence_refs FROM concepts WHERE id='prior-concept'`).Scan(&savedRefs); err != nil {
					t.Fatal(err)
				}
				var ids []string
				if err = json.Unmarshal([]byte(savedRefs), &ids); err != nil || len(ids) != 1 || ids[0] != session.Concepts[0].EvidenceUnitIDs[0] {
					t.Fatalf("valid source did not persist unchanged: %s %v", savedRefs, err)
				}
				return
			}
			var appErr *domain.AppError
			if !errors.As(err, &appErr) || appErr.Code != "INVALID_CONCEPT_EVIDENCE" || !appErr.Recoverable || session.ID != "" {
				t.Fatalf("unsupported citation did not return an actionable error: %#v %v", session, err)
			}
			if titleCalls.Load() != 0 {
				t.Fatal("invalid evidence was passed into title generation")
			}
			var sessions, links, titles, concepts int
			var description, refs string
			for table, target := range map[string]*int{"discovery_sessions": &sessions, "discovery_concepts": &links, "title_candidates": &titles, "concepts": &concepts} {
				if err = core.store.DB().QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(target); err != nil {
					t.Fatal(err)
				}
			}
			if err = core.store.DB().QueryRowContext(ctx, `SELECT description,evidence_refs FROM concepts WHERE id='prior-concept'`).Scan(&description, &refs); err != nil {
				t.Fatal(err)
			}
			if sessions != 0 || links != 0 || titles != 0 || concepts != 1 || description != "Original description" || refs != "[]" {
				t.Fatalf("rejected generation changed saved data: sessions=%d links=%d titles=%d concepts=%d description=%q refs=%s", sessions, links, titles, concepts, description, refs)
			}
		})
	}
}

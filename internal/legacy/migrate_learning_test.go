package legacy

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadbody123/pagedrill/internal/store"
	_ "modernc.org/sqlite"
)

func TestMigrateEmptyLegacyRoot(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	database := openStore(t, dataDir)
	defer database.Close()
	result, err := Migrate(context.Background(), database, filepath.Join(root, "legacy"), dataDir)
	if err != nil || result.Status != "not_found" {
		t.Fatalf("empty legacy root: %#v %v", result, err)
	}
	again, err := Migrate(context.Background(), database, filepath.Join(root, "legacy"), dataDir)
	if err != nil || again.Status != "not_found" {
		t.Fatalf("repeat empty migration: %#v %v", again, err)
	}
}

func TestMigrateLearningRecordsPreservesAnswersAndSkipsUserOnlyEnrollment(t *testing.T) {
	root := t.TempDir()
	lesson := []byte("梯度下降通过负梯度更新参数。\n")
	deck := []byte("legacy-pptx")
	writeLegacyFile(t, filepath.Join(root, "course_sources", "lesson.md"), lesson)
	writeLegacyFile(t, filepath.Join(root, "course_artifacts", "deck.pptx"), deck)
	database := openLegacyDB(t, filepath.Join(root, "course_platform.db"))
	execStatements(t, database, legacyCourseSchema(
		hexHash(lesson),
		hexHash(deck),
		`'["A","B"]'`,
		`'"B"'`,
		`'{"mode":"partial","slide_ids":["page-1"]}'`,
		`'2026-02-01T00:00:00Z'`,
		`'completed'`,
	))
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	before := hexHash(mustRead(t, filepath.Join(root, "course_platform.db")))
	dataDir := filepath.Join(root, "data")
	storeDB := openStore(t, dataDir)
	defer storeDB.Close()
	result, err := Migrate(context.Background(), storeDB, root, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if result.AssessmentItems != 1 || result.Diagnostics != 1 || result.Responses != 1 || result.EnrollmentsSkipped != 1 || result.EnrollmentsApplied != 1 {
		t.Fatalf("unexpected learning counts: %#v", result)
	}
	assertCounts(t, storeDB.DB(), map[string]int{
		`SELECT COUNT(*) FROM assessment_items`:          1,
		`SELECT COUNT(*) FROM diagnostics`:               1,
		`SELECT COUNT(*) FROM responses WHERE correct=1`: 1,
		`SELECT COUNT(*) FROM course_pages WHERE id='page-1' AND route_state='selected' AND completed_at='2026-02-01T00:00:00Z'`: 1,
		`SELECT COUNT(*) FROM course_pages WHERE id='page-2' AND route_state='skipped' AND completed_at IS NULL`:                 1,
		`SELECT COUNT(*) FROM learning_plans WHERE id='legacy-plan-course-1' AND mode='partial'`:                                 1,
	})
	var stem, answer string
	if err = storeDB.DB().QueryRow(`SELECT stem,answer FROM assessment_items WHERE id='item-1'`).Scan(&stem, &answer); err != nil {
		t.Fatal(err)
	}
	if stem != "负梯度的作用是什么？" || answer != `"B"` {
		t.Fatalf("assessment item was not preserved: %s %s", stem, answer)
	}
	var response string
	if err = storeDB.DB().QueryRow(`SELECT response FROM responses WHERE id='response-1'`).Scan(&response); err != nil {
		t.Fatal(err)
	}
	if response != `{"value":"B"}` {
		t.Fatalf("response payload changed: %s", response)
	}
	again, err := Migrate(context.Background(), storeDB, root, dataDir)
	if err != nil || again.Status != "already_completed" {
		t.Fatalf("repeat migration: %#v %v", again, err)
	}
	var items int
	if err = storeDB.DB().QueryRow(`SELECT COUNT(*) FROM assessment_items`).Scan(&items); err != nil || items != 1 {
		t.Fatalf("repeat migration duplicated items: %d %v", items, err)
	}
	if after := hexHash(mustRead(t, filepath.Join(root, "course_platform.db"))); after != before {
		t.Fatal("migration changed the original course database")
	}
}

func TestMigrateDuplicateAssessmentItemStaysSingle(t *testing.T) {
	root := t.TempDir()
	lesson := []byte("duplicate source")
	deck := []byte("duplicate deck")
	writeLegacyFile(t, filepath.Join(root, "course_sources", "lesson.md"), lesson)
	writeLegacyFile(t, filepath.Join(root, "course_artifacts", "deck.pptx"), deck)
	legacyDB := openLegacyDB(t, filepath.Join(root, "course_platform.db"))
	execStatements(t, legacyDB, legacyCourseSchema(hexHash(lesson), hexHash(deck), `'["A","B"]'`, `'"B"'`, `'{}'`, `''`, `'diagnostic'`))
	legacyDB.Close()
	dataDir := filepath.Join(root, "data")
	storeDB := openStore(t, dataDir)
	defer storeDB.Close()
	if _, err := storeDB.DB().Exec(`INSERT INTO libraries(id,name,description,origin,language,status,created_at,updated_at) VALUES('library-1','Legacy','','local','zh','ready','2026-01-01','2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := storeDB.DB().Exec(`INSERT INTO assessment_items(id,library_id,item_type,stem,options,answer) VALUES('item-1','library-1','single_choice','已有题目','["A","B"]','"A"')`); err != nil {
		t.Fatal(err)
	}
	result, err := Migrate(context.Background(), storeDB, root, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if result.AssessmentItems != 1 {
		t.Fatalf("duplicate item was not counted once: %#v", result)
	}
	var stem string
	var count int
	if err = storeDB.DB().QueryRow(`SELECT COUNT(*),MIN(stem) FROM assessment_items WHERE id='item-1'`).Scan(&count, &stem); err != nil {
		t.Fatal(err)
	}
	if count != 1 || stem != "已有题目" {
		t.Fatalf("duplicate item was overwritten: count=%d stem=%s", count, stem)
	}
}

func TestMigrateInvalidAssessmentJSONRollsBackAndKeepsSourceHash(t *testing.T) {
	root := t.TempDir()
	lesson := []byte("valid lesson")
	deck := []byte("valid deck")
	writeLegacyFile(t, filepath.Join(root, "course_sources", "lesson.md"), lesson)
	writeLegacyFile(t, filepath.Join(root, "course_artifacts", "deck.pptx"), deck)
	legacyDB := openLegacyDB(t, filepath.Join(root, "course_platform.db"))
	execStatements(t, legacyDB, legacyCourseSchema(hexHash(lesson), hexHash(deck), `'not-json'`, `'"B"'`, `'{}'`, `''`, `'diagnostic'`))
	legacyDB.Close()
	before := hexHash(mustRead(t, filepath.Join(root, "course_platform.db")))
	dataDir := filepath.Join(root, "data")
	storeDB := openStore(t, dataDir)
	defer storeDB.Close()
	_, err := Migrate(context.Background(), storeDB, root, dataDir)
	if err == nil || !strings.Contains(err.Error(), "legacy_migration_invalid_json: assessment_items") {
		t.Fatalf("invalid JSON was accepted: %v", err)
	}
	var documents int
	if err = storeDB.DB().QueryRow(`SELECT COUNT(*) FROM documents`).Scan(&documents); err != nil || documents != 0 {
		t.Fatalf("invalid JSON committed documents: %d %v", documents, err)
	}
	if after := hexHash(mustRead(t, filepath.Join(root, "course_platform.db"))); after != before {
		t.Fatal("failed migration changed the original database")
	}
}

func TestMigratePartialFileFailureRollsBackLearningRecords(t *testing.T) {
	root := t.TempDir()
	lesson := []byte("present lesson")
	deck := []byte("present deck")
	writeLegacyFile(t, filepath.Join(root, "course_sources", "lesson.md"), lesson)
	writeLegacyFile(t, filepath.Join(root, "course_artifacts", "deck.pptx"), deck)
	legacyDB := openLegacyDB(t, filepath.Join(root, "course_platform.db"))
	statements := legacyCourseSchema(hexHash(lesson), hexHash(deck), `'["A","B"]'`, `'"B"'`, `'{}'`, `''`, `'diagnostic'`)
	statements = append(statements, `INSERT INTO source_documents VALUES('source-2','library-1','Missing','CC-BY-4.0')`)
	statements = append(statements, `INSERT INTO document_versions VALUES('document-2','source-2','course_sources/missing.md','text/markdown','`+emptyHash()+`','ready','{}','2026-01-01')`)
	execStatements(t, legacyDB, statements)
	legacyDB.Close()
	before := hexHash(mustRead(t, filepath.Join(root, "course_platform.db")))
	dataDir := filepath.Join(root, "data")
	storeDB := openStore(t, dataDir)
	defer storeDB.Close()
	if _, err := Migrate(context.Background(), storeDB, root, dataDir); err == nil {
		t.Fatal("partial file failure succeeded")
	}
	assertCounts(t, storeDB.DB(), map[string]int{
		`SELECT COUNT(*) FROM documents`:        0,
		`SELECT COUNT(*) FROM assessment_items`: 0,
		`SELECT COUNT(*) FROM responses`:        0,
	})
	if after := hexHash(mustRead(t, filepath.Join(root, "course_platform.db"))); after != before {
		t.Fatal("partial failure changed the original database")
	}
}

func legacyCourseSchema(lessonHash, deckHash, options, answer, learningPath, completedAt, progressStatus string) []string {
	return []string{
		`CREATE TABLE source_collections(id TEXT,name TEXT,description TEXT,language TEXT,status TEXT,created_at TEXT,updated_at TEXT)`,
		`CREATE TABLE source_documents(id TEXT,collection_id TEXT,title TEXT,license_note TEXT)`,
		`CREATE TABLE document_versions(id TEXT,document_id TEXT,storage_uri TEXT,media_type TEXT,content_hash TEXT,status TEXT,parse_report TEXT,created_at TEXT)`,
		`CREATE TABLE content_units(id TEXT,collection_id TEXT,document_version_id TEXT,order_index INTEGER,unit_type TEXT,heading TEXT,text TEXT,locator TEXT,asset_uri TEXT,created_at TEXT)`,
		`CREATE TABLE course_concepts(id TEXT,collection_id TEXT,name TEXT,normalized_name TEXT,description TEXT,evidence_refs TEXT,created_at TEXT)`,
		`CREATE TABLE concept_edges(id TEXT,from_concept_id TEXT,to_concept_id TEXT,relation TEXT,confidence REAL,evidence_refs TEXT)`,
		`CREATE TABLE mastery_states(concept_id TEXT,probability REAL,evidence_count INTEGER,model_version TEXT,updated_at TEXT)`,
		`CREATE TABLE course_versions(id TEXT,title TEXT,collection_id TEXT,language TEXT,duration_minutes INTEGER,status TEXT,blueprint TEXT,created_at TEXT)`,
		`CREATE TABLE course_slides(id TEXT,course_version_id TEXT,order_index INTEGER,title TEXT,layout TEXT,elements TEXT,concept_ids TEXT,evidence_refs TEXT,speaker_notes TEXT)`,
		`CREATE TABLE course_artifacts(id TEXT,course_version_id TEXT,artifact_type TEXT,storage_uri TEXT,content_hash TEXT,created_at TEXT)`,
		`CREATE TABLE assessment_items(id TEXT,course_version_id TEXT,item_type TEXT,stem TEXT,options TEXT,answer TEXT,rationale TEXT,rubric TEXT,concept_ids TEXT,evidence_refs TEXT,target_difficulty REAL)`,
		`CREATE TABLE course_enrollments(id TEXT,user_id TEXT,course_version_id TEXT,status TEXT,learning_path TEXT,completed_at TEXT)`,
		`CREATE TABLE assessment_attempts(id TEXT,enrollment_id TEXT,status TEXT,item_ids TEXT,created_at TEXT,completed_at TEXT)`,
		`CREATE TABLE item_responses(id TEXT,attempt_id TEXT,item_id TEXT,response TEXT,score REAL,correct INTEGER,confidence REAL,duration_ms INTEGER,created_at TEXT)`,
		`INSERT INTO source_collections VALUES('library-1','Legacy','','zh','ready','2026-01-01','2026-01-01')`,
		`INSERT INTO source_documents VALUES('source-1','library-1','梯度讲义','CC-BY-4.0')`,
		`INSERT INTO document_versions VALUES('document-1','source-1','course_sources/lesson.md','text/markdown','` + lessonHash + `','ready','{}','2026-01-01')`,
		`INSERT INTO content_units VALUES('unit-1','library-1','document-1',0,'page','梯度','负梯度更新参数','{"page":3}',NULL,'2026-01-01')`,
		`INSERT INTO course_versions VALUES('course-1','梯度下降','library-1','zh',45,'ready','{}','2026-01-01')`,
		`INSERT INTO course_slides VALUES('page-1','course-1',0,'方向','content','["沿负梯度"]','["concept-1"]','[]','')`,
		`INSERT INTO course_slides VALUES('page-2','course-1',1,'步长','content','["学习率"]','["concept-1"]','[]','')`,
		`INSERT INTO course_artifacts VALUES('artifact-1','course-1','pptx','course_artifacts/deck.pptx','` + deckHash + `','2026-01-01')`,
		`INSERT INTO assessment_items VALUES('item-1','course-1','single_choice','负梯度的作用是什么？',` + options + `,` + answer + `,'使损失下降','{}','["concept-1"]','[]',0.4)`,
		`INSERT INTO course_enrollments VALUES('enroll-user','user-1','course-1','diagnostic','{}',NULL)`,
		`INSERT INTO course_enrollments VALUES('enroll-progress','user-2','course-1',` + progressStatus + `,` + learningPath + `,` + completedAt + `)`,
		`INSERT INTO assessment_attempts VALUES('attempt-1','enroll-progress','completed','["item-1"]','2026-02-01','2026-02-01T00:00:00Z')`,
		`INSERT INTO item_responses VALUES('response-1','attempt-1','item-1','{"value":"B"}',1,1,1,800,'2026-02-01')`,
	}
}

func openStore(t *testing.T, dataDir string) *store.Store {
	t.Helper()
	database, err := store.Open(filepath.Join(dataDir, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	return database
}

func openLegacyDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	return database
}

func execStatements(t *testing.T, database *sql.DB, statements []string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := database.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func writeLegacyFile(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hexHash(body []byte) string {
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:])
}

func assertCounts(t *testing.T, database *sql.DB, queries map[string]int) {
	t.Helper()
	for query, want := range queries {
		var got int
		if err := database.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d, want %d (%v)", query, got, want, err)
		}
	}
}

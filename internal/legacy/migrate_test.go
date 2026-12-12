package legacy

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/sadbody123/pagedrill/internal/store"
	_ "modernc.org/sqlite"
)

func TestMigrateAgentPreservesConversationAndIsRepeatable(t *testing.T) {
	root := t.TempDir()
	legacyDB, err := sql.Open("sqlite", filepath.Join(root, "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE sessions(id TEXT PRIMARY KEY,user_input TEXT,language TEXT,final_output TEXT,created_at REAL,updated_at REAL)`,
		`CREATE TABLE conversation_turns(id INTEGER PRIMARY KEY,session_id TEXT,role TEXT,content TEXT,node TEXT,created_at REAL)`,
		`CREATE TABLE session_titles(id INTEGER PRIMARY KEY,session_id TEXT,title TEXT,score REAL,reason TEXT,selected INTEGER,order_idx INTEGER)`,
		`INSERT INTO sessions VALUES('session-1','学习梯度下降','zh','{}',1700000000,1700000001)`,
		`INSERT INTO conversation_turns(session_id,role,content,node,created_at) VALUES('session-1','user','我想理解学习率','input',1700000000)`,
		`INSERT INTO session_titles(session_id,title,score,reason,selected,order_idx) VALUES('session-1','梯度下降入门',.9,'覆盖核心概念',1,0)`,
	}
	for _, statement := range statements {
		if _, err = legacyDB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	legacyDB.Close()
	dataDir := filepath.Join(root, "data")
	database, err := store.Open(filepath.Join(dataDir, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	result, migrateErr := Migrate(context.Background(), database, root, dataDir)
	if migrateErr != nil || result.Sessions != 1 {
		t.Fatalf("first run: %#v %v", result, migrateErr)
	}
	result, migrateErr = Migrate(context.Background(), database, root, dataDir)
	if migrateErr != nil || result.Status != "already_completed" {
		t.Fatalf("repeat run: %#v %v", result, migrateErr)
	}
	var conversation string
	if err = database.DB().QueryRow(`SELECT conversation FROM discovery_sessions WHERE id='session-1'`).Scan(&conversation); err != nil {
		t.Fatal(err)
	}
	if conversation == "[]" {
		t.Fatal("conversation history was discarded")
	}
	var sessions, titles int
	_ = database.DB().QueryRow(`SELECT COUNT(*) FROM discovery_sessions WHERE id='session-1'`).Scan(&sessions)
	_ = database.DB().QueryRow(`SELECT COUNT(*) FROM title_candidates WHERE session_id='session-1'`).Scan(&titles)
	if sessions != 1 || titles != 1 {
		t.Fatalf("duplicate migration: sessions=%d titles=%d", sessions, titles)
	}
}

func TestMigrateCourseMissingFileRollsBackDatabaseAndInstalledFiles(t *testing.T) {
	root := t.TempDir()
	legacyDB, err := sql.Open("sqlite", filepath.Join(root, "course_platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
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
		`INSERT INTO source_collections VALUES('library-1','Legacy','', 'en','ready','2026-01-01','2026-01-01')`,
		`INSERT INTO source_documents VALUES('source-1','library-1','Missing','CC-BY-4.0')`,
		`INSERT INTO document_versions VALUES('document-1','source-1','course_sources/missing.md','text/markdown','` + emptyHash() + `','ready','{}','2026-01-01')`,
	}
	for _, statement := range statements {
		if _, err = legacyDB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err = legacyDB.Close(); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	database, err := store.Open(filepath.Join(dataDir, "course-generator.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err = Migrate(context.Background(), database, root, dataDir); err == nil {
		t.Fatal("migration with a missing referenced file succeeded")
	}
	var documents int
	if err = database.DB().QueryRow(`SELECT COUNT(*) FROM documents`).Scan(&documents); err != nil {
		t.Fatal(err)
	}
	if documents != 0 {
		t.Fatalf("failed migration changed the database: %d documents", documents)
	}
	entries, err := os.ReadDir(filepath.Join(dataDir, "sources", "legacy"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed migration left installed files: %#v", entries)
	}
}

func emptyHash() string {
	digest := sha256.Sum256(nil)
	return hex.EncodeToString(digest[:])
}

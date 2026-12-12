package legacy

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

type Result struct {
	Status             string `json:"status"`
	BackupDirectory    string `json:"backup_directory,omitempty"`
	Sessions           int64  `json:"sessions"`
	Documents          int64  `json:"documents"`
	Units              int64  `json:"content_units"`
	Concepts           int64  `json:"concepts"`
	Courses            int64  `json:"courses"`
	AssessmentItems    int64  `json:"assessment_items"`
	Diagnostics        int64  `json:"diagnostics"`
	Responses          int64  `json:"responses"`
	EnrollmentsSkipped int64  `json:"enrollments_skipped"`
	EnrollmentsApplied int64  `json:"enrollments_applied"`
}

func Migrate(ctx context.Context, database *store.Store, legacyRoot, dataDir string) (Result, error) {
	if status, err := database.Meta(ctx, "legacy_migration"); err != nil {
		return Result{}, err
	} else if status == "completed" {
		return Result{Status: "already_completed"}, nil
	}
	agentPath := filepath.Join(legacyRoot, "agent.db")
	platformPath := filepath.Join(legacyRoot, "course_platform.db")
	agentExists := exists(agentPath)
	platformExists := exists(platformPath)
	if !agentExists && !platformExists {
		_ = database.SetMeta(ctx, "legacy_migration", "not_found")
		return Result{Status: "not_found"}, nil
	}
	migrationID := time.Now().UTC().Format("20060102T150405Z") + "-" + store.NewID()
	backupDir := filepath.Join(dataDir, "legacy-backup", migrationID)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return Result{}, err
	}
	for _, path := range []string{agentPath, platformPath} {
		if exists(path) {
			if err := copyFile(path, filepath.Join(backupDir, filepath.Base(path))); err != nil {
				return Result{}, fmt.Errorf("backup legacy database: %w", err)
			}
		}
	}
	stageDir := filepath.Join(dataDir, ".legacy-migration-stage-"+migrationID)
	defer os.RemoveAll(stageDir)
	for _, folder := range []string{"course_sources", "course_artifacts"} {
		source := filepath.Join(legacyRoot, folder)
		if !directory(source) {
			continue
		}
		if err := copyTree(source, filepath.Join(backupDir, "files", folder)); err != nil {
			return Result{}, fmt.Errorf("backup legacy files: %w", err)
		}
		targetName := "sources"
		if folder == "course_artifacts" {
			targetName = "artifacts"
		}
		if err := copyTree(source, filepath.Join(stageDir, targetName)); err != nil {
			return Result{}, fmt.Errorf("stage legacy files: %w", err)
		}
	}
	tx, err := database.DB().BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	result := Result{Status: "migrating", BackupDirectory: backupDir}
	if agentExists {
		if err = attach(tx, "legacy_agent", agentPath); err != nil {
			return Result{}, err
		}
		if err = migrateAgent(ctx, tx, &result); err != nil {
			return Result{}, err
		}
	}
	if platformExists {
		if err = attach(tx, "legacy_course", platformPath); err != nil {
			return Result{}, err
		}
		if err = migrateCourse(ctx, tx, &result); err != nil {
			return Result{}, err
		}
		if err = rewritePaths(ctx, tx, dataDir, migrationID); err != nil {
			return Result{}, err
		}
	}
	if err = validate(ctx, tx, result); err != nil {
		return Result{}, err
	}
	moved, err := installStagedFiles(stageDir, dataDir, migrationID)
	if err != nil {
		return Result{}, err
	}
	committed := false
	defer func() {
		if !committed {
			for _, path := range moved {
				_ = os.RemoveAll(path)
			}
		}
	}()
	if err = validateMigratedFiles(ctx, tx); err != nil {
		return Result{}, err
	}
	result.Status = "completed"
	if _, err = tx.ExecContext(ctx, `INSERT INTO app_meta(key,value,updated_at) VALUES('legacy_migration','completed',?) ON CONFLICT(key) DO UPDATE SET value='completed',updated_at=excluded.updated_at`, time.Now().UTC()); err != nil {
		return Result{}, err
	}
	if err = tx.Commit(); err != nil {
		return Result{}, err
	}
	committed = true
	return result, nil
}

func migrateAgent(ctx context.Context, tx *sql.Tx, result *Result) error {
	statements := []string{
		`INSERT OR IGNORE INTO libraries(id,name,description,origin,language,status,created_at,updated_at) VALUES('legacy-title-sessions','历史标题会话','由旧版标题 Agent 自动迁移','local','zh','ready',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
		`INSERT OR IGNORE INTO discovery_sessions(id,goal,library_id,language,duration_minutes,status,conversation,created_at,updated_at) SELECT id,user_input,'legacy-title-sessions',language,45,CASE WHEN final_output IS NOT NULL THEN 'titles_ready' ELSE 'migrated' END,COALESCE((SELECT json_group_array(json_object('role',role,'content',content,'node',node,'created_at',created_at)) FROM legacy_agent.conversation_turns t WHERE t.session_id=s.id),'[]'),datetime(created_at,'unixepoch'),datetime(updated_at,'unixepoch') FROM legacy_agent.sessions s`,
		`INSERT OR IGNORE INTO title_candidates(id,session_id,title,score,reason,selected,order_index) SELECT 'legacy-title-'||id,session_id,title,score,COALESCE(reason,''),selected,order_idx FROM legacy_agent.session_titles`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate title sessions: %w", err)
		}
	}
	return tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM legacy_agent.sessions`).Scan(&result.Sessions)
}

func migrateCourse(ctx context.Context, tx *sql.Tx, result *Result) error {
	statements := []string{
		`INSERT OR IGNORE INTO libraries(id,name,description,origin,language,status,created_at,updated_at) SELECT id,name,description,'local',language,status,created_at,updated_at FROM legacy_course.source_collections`,
		`INSERT OR IGNORE INTO documents(id,library_id,title,original_path,stored_path,media_type,content_hash,license_note,status,parse_report,created_at) SELECT v.id,d.collection_id,d.title,v.storage_uri,v.storage_uri,v.media_type,v.content_hash,d.license_note,v.status,v.parse_report,v.created_at FROM legacy_course.document_versions v JOIN legacy_course.source_documents d ON d.id=v.document_id`,
		`INSERT OR IGNORE INTO content_units(id,library_id,document_id,order_index,unit_type,heading,body,locator,asset_path,excerpt_hash,embedding,quality,status,created_at) SELECT u.id,u.collection_id,u.document_version_id,u.order_index,u.unit_type,u.heading,u.text,u.locator,u.asset_uri,'pending',NULL,1,'ready',u.created_at FROM legacy_course.content_units u`,
		`INSERT OR IGNORE INTO content_units_fts(unit_id,library_id,heading,body) SELECT u.id,u.collection_id,u.heading,u.text FROM legacy_course.content_units u WHERE trim(u.text)<>''`,
		`INSERT OR IGNORE INTO concepts(id,library_id,name,normalized_name,description,evidence_refs,created_at) SELECT id,collection_id,name,normalized_name,description,evidence_refs,created_at FROM legacy_course.course_concepts`,
		`INSERT OR IGNORE INTO concept_edges(id,from_concept_id,to_concept_id,relation,confidence,evidence_refs) SELECT id,from_concept_id,to_concept_id,relation,confidence,evidence_refs FROM legacy_course.concept_edges`,
		`INSERT INTO mastery_states(concept_id,probability,evidence_count,forced,model_version,updated_at) SELECT m.concept_id,MAX(m.probability),MAX(m.evidence_count),0,MAX(m.model_version),MAX(m.updated_at) FROM legacy_course.mastery_states m JOIN concepts c ON c.id=m.concept_id GROUP BY m.concept_id ON CONFLICT(concept_id) DO UPDATE SET probability=MAX(probability,excluded.probability),evidence_count=MAX(evidence_count,excluded.evidence_count),updated_at=MAX(updated_at,excluded.updated_at)`,
		`INSERT OR IGNORE INTO discovery_sessions(id,goal,library_id,language,duration_minutes,status,created_at,updated_at) SELECT 'legacy-course-session-'||id,title,collection_id,language,duration_minutes,'course_ready',created_at,created_at FROM legacy_course.course_versions`,
		`INSERT OR IGNORE INTO learning_plans(id,session_id,revision,mode,concept_states,selected_unit_ids,skipped_unit_ids,estimated_minutes,created_at) SELECT 'legacy-plan-'||id,'legacy-course-session-'||id,1,'full','{}','[]','[]',duration_minutes,created_at FROM legacy_course.course_versions`,
		`INSERT OR IGNORE INTO courses(id,session_id,plan_id,title,language,status,blueprint,created_at,updated_at) SELECT id,'legacy-course-session-'||id,'legacy-plan-'||id,title,language,status,blueprint,created_at,created_at FROM legacy_course.course_versions`,
		`INSERT OR IGNORE INTO course_pages(id,course_id,order_index,title,layout,elements,concept_ids,evidence_refs,notes) SELECT id,course_version_id,order_index,title,layout,elements,concept_ids,evidence_refs,speaker_notes FROM legacy_course.course_slides`,
		`INSERT OR IGNORE INTO artifacts(id,course_id,artifact_type,path,content_hash,plan_revision,stale,metadata,created_at) SELECT id,course_version_id,artifact_type,storage_uri,content_hash,1,0,'{}',created_at FROM legacy_course.course_artifacts`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate course data: %w", err)
		}
	}
	if err := migrateLearningRecords(ctx, tx, result); err != nil {
		return err
	}
	if err := repairExcerptHashes(ctx, tx); err != nil {
		return err
	}
	queries := []struct {
		query  string
		target *int64
	}{{`SELECT COUNT(*) FROM legacy_course.document_versions`, &result.Documents}, {`SELECT COUNT(*) FROM legacy_course.content_units`, &result.Units}, {`SELECT COUNT(*) FROM legacy_course.course_concepts`, &result.Concepts}, {`SELECT COUNT(*) FROM legacy_course.course_versions`, &result.Courses}}
	for _, item := range queries {
		if err := tx.QueryRowContext(ctx, item.query).Scan(item.target); err != nil {
			return err
		}
	}
	return nil
}

func repairExcerptHashes(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,body FROM content_units WHERE excerpt_hash='pending'`)
	if err != nil {
		return err
	}
	type item struct{ id, body string }
	var items []item
	for rows.Next() {
		var value item
		if err = rows.Scan(&value.id, &value.body); err != nil {
			rows.Close()
			return err
		}
		items = append(items, value)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, value := range items {
		digest := sha256.Sum256([]byte(value.body))
		if _, err = tx.ExecContext(ctx, `UPDATE content_units SET excerpt_hash=? WHERE id=?`, hex.EncodeToString(digest[:]), value.id); err != nil {
			return err
		}
	}
	return nil
}

func migrateLearningRecords(ctx context.Context, tx *sql.Tx, result *Result) error {
	present, err := attachedTable(ctx, tx, "legacy_course", "assessment_items")
	if err != nil || !present {
		return err
	}
	if err = rejectLegacyJSON(ctx, tx, `SELECT COUNT(*) FROM legacy_course.assessment_items WHERE (options IS NOT NULL AND trim(options)<>'' AND json_valid(options)=0) OR (answer IS NOT NULL AND trim(answer)<>'' AND json_valid(answer)=0) OR (rubric IS NOT NULL AND trim(rubric)<>'' AND json_valid(rubric)=0) OR (concept_ids IS NOT NULL AND trim(concept_ids)<>'' AND json_valid(concept_ids)=0) OR (evidence_refs IS NOT NULL AND trim(evidence_refs)<>'' AND json_valid(evidence_refs)=0)`, "assessment_items"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO assessment_items(id,library_id,item_type,stem,options,answer,rationale,rubric,concept_ids,evidence_refs,difficulty,confidence) SELECT i.id,v.collection_id,i.item_type,i.stem,COALESCE(NULLIF(trim(i.options),''),'[]'),COALESCE(NULLIF(trim(i.answer),''),'{}'),COALESCE(i.rationale,''),COALESCE(NULLIF(trim(i.rubric),''),'{}'),COALESCE(NULLIF(trim(i.concept_ids),''),'[]'),COALESCE(NULLIF(trim(i.evidence_refs),''),'[]'),COALESCE(i.target_difficulty,0.5),1 FROM legacy_course.assessment_items i JOIN legacy_course.course_versions v ON v.id=i.course_version_id`); err != nil {
		return fmt.Errorf("migrate assessment items: %w", err)
	}
	if err = requireMappedCount(ctx, tx, `SELECT COUNT(*) FROM legacy_course.assessment_items`, `SELECT COUNT(*) FROM assessment_items WHERE id IN (SELECT id FROM legacy_course.assessment_items)`, "assessment_items", &result.AssessmentItems); err != nil {
		return err
	}
	attempts, err := attachedTable(ctx, tx, "legacy_course", "assessment_attempts")
	if err != nil {
		return err
	}
	if attempts {
		if err = rejectLegacyJSON(ctx, tx, `SELECT COUNT(*) FROM legacy_course.assessment_attempts WHERE item_ids IS NOT NULL AND trim(item_ids)<>'' AND json_valid(item_ids)=0`, "assessment_attempts"); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO diagnostics(id,session_id,status,item_ids,created_at,completed_at) SELECT a.id,'legacy-course-session-'||e.course_version_id,CASE WHEN (a.completed_at IS NOT NULL AND trim(a.completed_at)<>'') OR lower(COALESCE(a.status,''))='completed' THEN 'completed' ELSE 'active' END,COALESCE(NULLIF(trim(a.item_ids),''),'[]'),COALESCE(a.created_at,CURRENT_TIMESTAMP),NULLIF(trim(a.completed_at),'') FROM legacy_course.assessment_attempts a JOIN legacy_course.course_enrollments e ON e.id=a.enrollment_id JOIN courses c ON c.id=e.course_version_id`); err != nil {
			return fmt.Errorf("migrate assessment attempts: %w", err)
		}
		if err = requireMappedCount(ctx, tx, `SELECT COUNT(*) FROM legacy_course.assessment_attempts`, `SELECT COUNT(*) FROM diagnostics WHERE id IN (SELECT id FROM legacy_course.assessment_attempts)`, "diagnostics", &result.Diagnostics); err != nil {
			return err
		}
	}
	responses, err := attachedTable(ctx, tx, "legacy_course", "item_responses")
	if err != nil {
		return err
	}
	if responses {
		if err = rejectLegacyJSON(ctx, tx, `SELECT COUNT(*) FROM legacy_course.item_responses WHERE response IS NOT NULL AND trim(response)<>'' AND json_valid(response)=0`, "item_responses"); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO responses(id,diagnostic_id,item_id,response,score,correct,confidence,duration_ms,created_at) SELECT r.id,r.attempt_id,r.item_id,COALESCE(NULLIF(trim(r.response),''),'{}'),COALESCE(r.score,0),CASE WHEN r.correct=1 OR lower(CAST(r.correct AS TEXT)) IN ('1','true') THEN 1 ELSE 0 END,COALESCE(r.confidence,1),COALESCE(r.duration_ms,0),COALESCE(r.created_at,CURRENT_TIMESTAMP) FROM legacy_course.item_responses r JOIN diagnostics d ON d.id=r.attempt_id JOIN assessment_items i ON i.id=r.item_id`); err != nil {
			return fmt.Errorf("migrate item responses: %w", err)
		}
		if err = requireMappedCount(ctx, tx, `SELECT COUNT(*) FROM legacy_course.item_responses`, `SELECT COUNT(*) FROM responses WHERE id IN (SELECT id FROM legacy_course.item_responses)`, "responses", &result.Responses); err != nil {
			return err
		}
	}
	return applyEnrollmentProgress(ctx, tx, result)
}

func applyEnrollmentProgress(ctx context.Context, tx *sql.Tx, result *Result) error {
	present, err := attachedTable(ctx, tx, "legacy_course", "course_enrollments")
	if err != nil || !present {
		return err
	}
	if err = rejectLegacyJSON(ctx, tx, `SELECT COUNT(*) FROM legacy_course.course_enrollments WHERE learning_path IS NOT NULL AND trim(learning_path)<>'' AND json_valid(learning_path)=0`, "course_enrollments"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT course_version_id,COALESCE(status,''),COALESCE(learning_path,''),COALESCE(completed_at,'') FROM legacy_course.course_enrollments`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type enrollment struct {
		courseID, status, path, completed string
	}
	var items []enrollment
	for rows.Next() {
		var item enrollment
		if err = rows.Scan(&item.courseID, &item.status, &item.path, &item.completed); err != nil {
			return err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, item := range items {
		if !enrollmentHasProgress(item.status, item.path, item.completed) {
			result.EnrollmentsSkipped++
			continue
		}
		result.EnrollmentsApplied++
		var payload map[string]json.RawMessage
		if strings.TrimSpace(item.path) != "" {
			if err = json.Unmarshal([]byte(item.path), &payload); err != nil {
				return fmt.Errorf("legacy_migration_invalid_json: course_enrollments")
			}
		}
		if raw, ok := payload["mode"]; ok {
			var mode string
			if err = json.Unmarshal(raw, &mode); err != nil {
				return fmt.Errorf("legacy_migration_invalid_json: enrollment_mode")
			}
			switch mode {
			case "full", "partial", "review":
				if _, err = tx.ExecContext(ctx, `UPDATE learning_plans SET mode=? WHERE id=?`, mode, "legacy-plan-"+item.courseID); err != nil {
					return err
				}
			}
		}
		if raw, ok := payload["slide_ids"]; ok {
			var slideIDs []string
			if err = json.Unmarshal(raw, &slideIDs); err != nil {
				return fmt.Errorf("legacy_migration_invalid_json: enrollment_slide_ids")
			}
			if _, err = tx.ExecContext(ctx, `UPDATE course_pages SET route_state='skipped' WHERE course_id=?`, item.courseID); err != nil {
				return err
			}
			for _, slideID := range slideIDs {
				if _, err = tx.ExecContext(ctx, `UPDATE course_pages SET route_state='selected' WHERE course_id=? AND id=?`, item.courseID, slideID); err != nil {
					return err
				}
			}
		}
		if strings.TrimSpace(item.completed) != "" || strings.EqualFold(strings.TrimSpace(item.status), "completed") {
			completedAt := strings.TrimSpace(item.completed)
			if completedAt == "" {
				completedAt = time.Now().UTC().Format(time.RFC3339)
			}
			if _, err = tx.ExecContext(ctx, `UPDATE course_pages SET completed_at=? WHERE course_id=? AND route_state='selected' AND (completed_at IS NULL OR completed_at='')`, completedAt, item.courseID); err != nil {
				return err
			}
		}
	}
	return nil
}

func enrollmentHasProgress(status, path, completed string) bool {
	if strings.TrimSpace(completed) != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "learning", "done":
		return true
	}
	trimmed := strings.TrimSpace(path)
	return trimmed != "" && trimmed != "{}" && trimmed != "null"
}

func attachedTable(ctx context.Context, tx *sql.Tx, schema, name string) (bool, error) {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+schema+`.sqlite_master WHERE type='table' AND name=?`, name).Scan(&count)
	return count > 0, err
}

func rejectLegacyJSON(ctx context.Context, tx *sql.Tx, query, label string) error {
	var count int
	if err := tx.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("legacy_migration_invalid_json: %s", label)
	}
	return nil
}

func requireMappedCount(ctx context.Context, tx *sql.Tx, sourceQuery, mappedQuery, label string, target *int64) error {
	var source, mapped int64
	if err := tx.QueryRowContext(ctx, sourceQuery).Scan(&source); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, mappedQuery).Scan(&mapped); err != nil {
		return err
	}
	if mapped != source {
		return fmt.Errorf("legacy_migration_count_mismatch: %s %d != %d", label, mapped, source)
	}
	*target = source
	return nil
}

func validate(ctx context.Context, tx *sql.Tx, result Result) error {
	checks := []struct {
		query   string
		minimum int64
		label   string
	}{{`SELECT COUNT(*) FROM discovery_sessions`, result.Sessions + result.Courses, "sessions"}, {`SELECT COUNT(*) FROM documents`, result.Documents, "documents"}, {`SELECT COUNT(*) FROM content_units`, result.Units, "content_units"}, {`SELECT COUNT(*) FROM concepts`, result.Concepts, "concepts"}, {`SELECT COUNT(*) FROM courses`, result.Courses, "courses"}}
	for _, check := range checks {
		var count int64
		if err := tx.QueryRowContext(ctx, check.query).Scan(&count); err != nil {
			return err
		}
		if count < check.minimum {
			return fmt.Errorf("legacy_migration_validation_failed: %s %d < %d", check.label, count, check.minimum)
		}
	}
	var foreignKeys int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&foreignKeys); err != nil {
		return err
	}
	if foreignKeys != 0 {
		return fmt.Errorf("legacy_migration_foreign_key_failures: %d", foreignKeys)
	}
	jsonChecks := []struct {
		query string
		label string
	}{
		{`SELECT COUNT(*) FROM discovery_sessions WHERE NOT json_valid(conversation)`, "conversation"},
		{`SELECT COUNT(*) FROM content_units WHERE NOT json_valid(locator)`, "content_unit_locator"},
		{`SELECT COUNT(*) FROM concepts WHERE NOT json_valid(evidence_refs)`, "concept_evidence"},
		{`SELECT COUNT(*) FROM courses WHERE NOT json_valid(blueprint)`, "course_blueprint"},
		{`SELECT COUNT(*) FROM course_pages WHERE NOT json_valid(elements) OR NOT json_valid(concept_ids) OR NOT json_valid(evidence_refs)`, "course_pages"},
		{`SELECT COUNT(*) FROM assessment_items WHERE NOT json_valid(options) OR NOT json_valid(answer) OR NOT json_valid(rubric) OR NOT json_valid(concept_ids) OR NOT json_valid(evidence_refs)`, "assessment_items"},
		{`SELECT COUNT(*) FROM diagnostics WHERE NOT json_valid(item_ids)`, "diagnostics"},
		{`SELECT COUNT(*) FROM responses WHERE NOT json_valid(response)`, "responses"},
	}
	for _, check := range jsonChecks {
		var invalid int
		if err := tx.QueryRowContext(ctx, check.query).Scan(&invalid); err != nil {
			return err
		}
		if invalid != 0 {
			return fmt.Errorf("legacy_migration_invalid_json: %s", check.label)
		}
	}
	return nil
}
func attach(tx *sql.Tx, name, path string) error {
	escaped := strings.ReplaceAll(path, "'", "''")
	_, err := tx.Exec(`ATTACH DATABASE '` + escaped + `' AS ` + name)
	return err
}
func exists(path string) bool    { info, err := os.Stat(path); return err == nil && !info.IsDir() }
func directory(path string) bool { info, err := os.Stat(path); return err == nil && info.IsDir() }
func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func copyTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("legacy_symlink_rejected: %s", path)
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if _, err = os.Stat(target); err == nil {
			return nil
		}
		return copyFile(path, target)
	})
}

func rewritePaths(ctx context.Context, tx *sql.Tx, dataDir, migrationID string) error {
	type pair struct{ id, path string }
	rewrite := func(query, update, marker, target string) error {
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		var items []pair
		for rows.Next() {
			var item pair
			if err = rows.Scan(&item.id, &item.path); err != nil {
				rows.Close()
				return err
			}
			items = append(items, item)
		}
		if err = rows.Close(); err != nil {
			return err
		}
		for _, item := range items {
			clean := strings.ReplaceAll(item.path, "\\", "/")
			index := strings.Index(strings.ToLower(clean), marker)
			if index < 0 {
				return fmt.Errorf("legacy_path_outside_expected_folder: %s", item.id)
			}
			relative := clean[index+len(marker):]
			next := filepath.Join(dataDir, target, "legacy", migrationID, filepath.FromSlash(relative))
			if _, err = tx.ExecContext(ctx, update, next, item.id); err != nil {
				return err
			}
		}
		return nil
	}
	if err := rewrite(`SELECT id,stored_path FROM documents`, `UPDATE documents SET stored_path=? WHERE id=?`, "course_sources/", "sources"); err != nil {
		return err
	}
	if err := rewrite(`SELECT id,asset_path FROM content_units WHERE asset_path IS NOT NULL AND asset_path<>''`, `UPDATE content_units SET asset_path=? WHERE id=?`, "course_sources/", "sources"); err != nil {
		return err
	}
	return rewrite(`SELECT id,path FROM artifacts`, `UPDATE artifacts SET path=? WHERE id=?`, "course_artifacts/", "artifacts")
}

func installStagedFiles(stageDir, dataDir, migrationID string) ([]string, error) {
	var moved []string
	cleanup := func() {
		for _, path := range moved {
			_ = os.RemoveAll(path)
		}
	}
	for _, folder := range []string{"sources", "artifacts"} {
		source := filepath.Join(stageDir, folder)
		if !directory(source) {
			continue
		}
		destination := filepath.Join(dataDir, folder, "legacy", migrationID)
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			cleanup()
			return nil, err
		}
		if err := os.Rename(source, destination); err != nil {
			cleanup()
			return nil, err
		}
		moved = append(moved, destination)
	}
	return moved, nil
}

func validateMigratedFiles(ctx context.Context, tx *sql.Tx) error {
	for _, item := range []struct {
		query string
		label string
	}{
		{`SELECT id,stored_path,content_hash FROM documents`, "document"},
		{`SELECT id,path,content_hash FROM artifacts`, "artifact"},
	} {
		rows, err := tx.QueryContext(ctx, item.query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, path, expected string
			if err = rows.Scan(&id, &path, &expected); err != nil {
				rows.Close()
				return err
			}
			actual, hashErr := hashFile(path)
			if hashErr != nil || !strings.EqualFold(actual, expected) {
				rows.Close()
				return fmt.Errorf("legacy_migration_file_hash_failed: %s %s", item.label, id)
			}
		}
		if err = rows.Close(); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,asset_path FROM content_units WHERE asset_path IS NOT NULL AND asset_path<>''`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, path string
		if err = rows.Scan(&id, &path); err != nil {
			rows.Close()
			return err
		}
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			rows.Close()
			return fmt.Errorf("legacy_migration_asset_missing: %s", id)
		}
	}
	return rows.Close()
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err = io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

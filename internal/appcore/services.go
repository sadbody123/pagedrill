package appcore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sadbody123/pagedrill/internal/backup"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/store"
)

func (c *Core) ForceConcept(ctx context.Context, id string, forced bool) error {
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO mastery_states(concept_id,probability,evidence_count,forced,model_version,updated_at) VALUES(?,.2,0,?,'bkt-v1',CURRENT_TIMESTAMP) ON CONFLICT(concept_id) DO UPDATE SET forced=excluded.forced,updated_at=excluded.updated_at`, id, boolInt(forced)); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.session_id,p.revision FROM courses c JOIN learning_plans p ON p.id=c.plan_id JOIN discovery_concepts dc ON dc.session_id=c.session_id AND dc.concept_id=? WHERE NOT EXISTS (SELECT 1 FROM course_pages page WHERE page.course_id=c.id AND page.route_state='selected' AND page.completed_at IS NULL)`, id)
	if err != nil {
		return err
	}
	type courseRevision struct {
		id, sessionID string
		revision      int
	}
	var candidates []courseRevision
	for rows.Next() {
		var candidate courseRevision
		if err = rows.Scan(&candidate.id, &candidate.sessionID, &candidate.revision); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, candidate)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, candidate := range candidates {
		if _, err = c.reviseCourseRoute(ctx, tx, candidate.id, candidate.sessionID, candidate.revision); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	missing, err := c.coursesMissingPPTX(ctx, id)
	if err != nil {
		return err
	}
	regenerate := make([]string, 0, len(candidates)+len(missing))
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if !seen[candidate.id] {
			regenerate = append(regenerate, candidate.id)
			seen[candidate.id] = true
		}
	}
	for _, courseID := range missing {
		if !seen[courseID] {
			regenerate = append(regenerate, courseID)
		}
	}
	for _, courseID := range regenerate {
		if err = c.regenerateCoursePPTX(ctx, courseID); err != nil {
			c.logger.Error("forced course pptx regeneration failed", "course_id", courseID, "error", err)
			return domain.NewError("PPTX_REGENERATION_FAILED", "概念已加入路线，但新版本 PPTX 生成失败", true, "再次加入概念以重试生成")
		}
	}
	return nil
}

func (c *Core) DocumentPath(ctx context.Context, documentID string) (string, error) {
	var path string
	if err := c.store.DB().QueryRowContext(ctx, `SELECT stored_path FROM documents WHERE id=?`, documentID).Scan(&path); err != nil {
		return "", err
	}
	return c.safeDataPath(path, "sources")
}

func (c *Core) CoursePPTXPath(ctx context.Context, courseID string) (string, error) {
	var path string
	if err := c.store.DB().QueryRowContext(ctx, `SELECT path FROM artifacts WHERE course_id=? AND artifact_type='pptx' AND stale=0 ORDER BY plan_revision DESC LIMIT 1`, courseID).Scan(&path); err != nil {
		return "", err
	}
	return c.safeDataPath(path, "artifacts")
}

func (c *Core) safeDataPath(path, folder string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(filepath.Join(c.dataDir, folder))
	if err != nil {
		return "", err
	}
	if !pathWithin(root, absolute) {
		return "", domain.NewError("LOCAL_PATH_REJECTED", "资源路径不在应用数据目录中", false, "重新导入资料或生成课程")
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.Mode().IsRegular() {
		return "", domain.NewError("LOCAL_FILE_MISSING", "本地资源文件不存在", true, "重新导入资料或恢复备份")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolvedPath, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	if !pathWithin(resolvedRoot, resolvedPath) {
		return "", domain.NewError("LOCAL_PATH_REJECTED", "资源链接指向应用数据目录外", false, "重新导入资料或生成课程")
	}
	return resolvedPath, nil
}

func pathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}
func (c *Core) ExportBackup(ctx context.Context, path string) error {
	return backup.Export(ctx, c.store, c.dataDir, path)
}
func (c *Core) StageBackupRestore(path string) (string, error) {
	return backup.StageRestore(path, c.dataDir)
}
func (c *Core) ListCourses(ctx context.Context) ([]domain.CourseRecord, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT c.id,c.title,c.status,p.revision,p.mode,c.created_at,(SELECT path FROM artifacts a WHERE a.course_id=c.id AND a.artifact_type='pptx' AND a.stale=0 ORDER BY a.plan_revision DESC LIMIT 1) FROM courses c JOIN learning_plans p ON p.id=c.plan_id ORDER BY c.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.CourseRecord
	for rows.Next() {
		var item domain.CourseRecord
		var created any
		var pptx sql.NullString
		if err = rows.Scan(&item.ID, &item.Title, &item.Status, &item.PlanRevision, &item.Mode, &created, &pptx); err != nil {
			return nil, err
		}
		parsedCreated, parseErr := parseServiceTime(created)
		if parseErr != nil {
			return nil, parseErr
		}
		item.CreatedAt = parsedCreated.Format(time.RFC3339Nano)
		if pptx.Valid {
			item.PPTXPath = pptx.String
		}
		result = append(result, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	// The SQLite store deliberately uses one connection. Release the list
	// cursor before coursePages (and its evidence hydration) queries the DB.
	for index := range result {
		pages, loadErr := c.coursePages(ctx, result[index].ID)
		if loadErr != nil {
			return nil, loadErr
		}
		result[index].Pages = pages
	}
	return result, nil
}
func (c *Core) GetCourse(ctx context.Context, courseID string) (domain.CourseRecord, error) {
	var item domain.CourseRecord
	var created any
	var pptx sql.NullString
	err := c.store.DB().QueryRowContext(ctx, `SELECT c.id,c.title,c.status,p.revision,p.mode,c.created_at,(SELECT path FROM artifacts a WHERE a.course_id=c.id AND a.artifact_type='pptx' AND a.stale=0 ORDER BY a.plan_revision DESC LIMIT 1) FROM courses c JOIN learning_plans p ON p.id=c.plan_id WHERE c.id=?`, courseID).Scan(&item.ID, &item.Title, &item.Status, &item.PlanRevision, &item.Mode, &created, &pptx)
	if err != nil {
		return item, err
	}
	parsedCreated, parseErr := parseServiceTime(created)
	item.CreatedAt = parsedCreated.Format(time.RFC3339Nano)
	err = parseErr
	if err != nil {
		return item, err
	}
	if pptx.Valid {
		item.PPTXPath = pptx.String
	}
	item.Pages, err = c.coursePages(ctx, courseID)
	return item, err
}
func (c *Core) coursePages(ctx context.Context, courseID string) ([]domain.CoursePage, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT id,order_index,title,elements,concept_ids,evidence_refs,route_state,completed_at IS NOT NULL FROM course_pages WHERE course_id=? ORDER BY order_index`, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.CoursePage
	for rows.Next() {
		var item domain.CoursePage
		var bullets, concepts, evidence string
		if err = rows.Scan(&item.ID, &item.OrderIndex, &item.Title, &bullets, &concepts, &evidence, &item.RouteState, &item.Completed); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(bullets), &item.Bullets)
		_ = json.Unmarshal([]byte(concepts), &item.ConceptIDs)
		_ = json.Unmarshal([]byte(evidence), &item.Evidence)
		result = append(result, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	for index := range result {
		c.hydrateEvidence(ctx, result[index].Evidence)
	}
	return result, nil
}

func (c *Core) hydrateEvidence(ctx context.Context, refs []domain.EvidenceRef) {
	for index := range refs {
		if strings.TrimSpace(refs[index].Body) != "" || refs[index].ContentUnitID == "" {
			continue
		}
		var body string
		if err := c.store.DB().QueryRowContext(ctx, `SELECT body FROM content_units WHERE id=?`, refs[index].ContentUnitID).Scan(&body); err != nil {
			continue
		}
		refs[index].Body = body
	}
}

func (c *Core) coursesMissingPPTX(ctx context.Context, conceptID string) ([]string, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT c.id FROM courses c JOIN discovery_concepts dc ON dc.session_id=c.session_id AND dc.concept_id=? WHERE NOT EXISTS (SELECT 1 FROM artifacts a WHERE a.course_id=c.id AND a.artifact_type='pptx' AND a.stale=0)`, conceptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CompletePage applies mastery changes only at a stable page boundary. It keeps
// completed pages visible, revises future routing, and marks the old deck stale.
func (c *Core) CompletePage(ctx context.Context, courseID, pageID string) (domain.CompletePageResult, error) {
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.CompletePageResult{}, err
	}
	defer tx.Rollback()
	var sessionID string
	var revision int
	if err = tx.QueryRowContext(ctx, `SELECT c.session_id,p.revision FROM courses c JOIN learning_plans p ON p.id=c.plan_id WHERE c.id=?`, courseID).Scan(&sessionID, &revision); err != nil {
		return domain.CompletePageResult{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE course_pages SET completed_at=COALESCE(completed_at,?) WHERE id=? AND course_id=? AND route_state='selected'`, time.Now().UTC(), pageID, courseID)
	if err != nil {
		return domain.CompletePageResult{}, err
	}
	if count, _ := result.RowsAffected(); count == 0 {
		return domain.CompletePageResult{}, domain.NewError("COURSE_PAGE_UNAVAILABLE", "找不到课程页面，或该页已被当前路线跳过", false, "返回当前学习路线")
	}
	revised, err := c.reviseCourseRoute(ctx, tx, courseID, sessionID, revision)
	if err != nil {
		return domain.CompletePageResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.CompletePageResult{}, err
	}
	warning := ""
	if revised {
		if regenerateErr := c.regenerateCoursePPTX(ctx, courseID); regenerateErr != nil {
			warning = "路线已更新，但新版本 PPTX 生成失败，可稍后重试"
			c.logger.Error("course pptx regeneration failed", "course_id", courseID, "revision", revision+1, "error", regenerateErr)
		}
	}
	course, err := c.GetCourse(ctx, courseID)
	return domain.CompletePageResult{Course: course, RouteRevised: revised, PPTXStale: revised, Warning: warning}, err
}

func (c *Core) reviseCourseRoute(ctx context.Context, tx *sql.Tx, courseID, sessionID string, revision int) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,concept_ids,evidence_refs,completed_at IS NOT NULL,route_state FROM course_pages WHERE course_id=? ORDER BY order_index`, courseID)
	if err != nil {
		return false, err
	}
	type pageRoute struct {
		id        string
		concepts  []string
		evidence  []domain.EvidenceRef
		completed bool
		state     string
	}
	var pages []pageRoute
	for rows.Next() {
		var page pageRoute
		var conceptJSON, evidenceJSON string
		if err = rows.Scan(&page.id, &conceptJSON, &evidenceJSON, &page.completed, &page.state); err != nil {
			rows.Close()
			return false, err
		}
		if err = json.Unmarshal([]byte(conceptJSON), &page.concepts); err != nil {
			rows.Close()
			return false, err
		}
		if err = json.Unmarshal([]byte(evidenceJSON), &page.evidence); err != nil {
			rows.Close()
			return false, err
		}
		pages = append(pages, page)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	if err = rows.Close(); err != nil {
		return false, err
	}
	conceptRows, err := tx.QueryContext(ctx, `SELECT c.id,c.name,c.description,COALESCE(m.probability,.2),COALESCE(m.evidence_count,0),COALESCE(m.forced,0) FROM discovery_concepts dc JOIN concepts c ON c.id=dc.concept_id LEFT JOIN mastery_states m ON m.concept_id=c.id WHERE dc.session_id=? ORDER BY dc.order_index`, sessionID)
	if err != nil {
		return false, err
	}
	concepts := map[string]domain.Concept{}
	for conceptRows.Next() {
		var concept domain.Concept
		var forced int
		if err = conceptRows.Scan(&concept.ID, &concept.Name, &concept.Description, &concept.Probability, &concept.EvidenceCount, &forced); err != nil {
			conceptRows.Close()
			return false, err
		}
		concept.Forced = forced == 1
		concepts[concept.ID] = concept
	}
	if err = conceptRows.Err(); err != nil {
		conceptRows.Close()
		return false, err
	}
	if err = conceptRows.Close(); err != nil {
		return false, err
	}
	selected, skipped, minutes := []string{}, []string{}, 0
	revised := false
	for _, page := range pages {
		nextState := coursePageRouteState(page.concepts, concepts)
		if page.completed {
			nextState = "selected"
		}
		if nextState == "selected" {
			minutes += 4
		}
		if nextState != page.state {
			revised = true
		}
		for _, evidence := range page.evidence {
			if nextState == "selected" {
				selected = appendUnique(selected, evidence.ContentUnitID)
			} else {
				skipped = appendUnique(skipped, evidence.ContentUnitID)
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE course_pages SET route_state=? WHERE id=?`, nextState, page.id); err != nil {
			return false, err
		}
	}
	if !revised {
		return false, nil
	}
	selectedSet := make(map[string]bool, len(selected))
	for _, id := range selected {
		selectedSet[id] = true
	}
	filteredSkipped := skipped[:0]
	for _, id := range skipped {
		if !selectedSet[id] {
			filteredSkipped = append(filteredSkipped, id)
		}
	}
	planID := store.NewID()
	selectedJSON, _ := json.Marshal(selected)
	skippedJSON, _ := json.Marshal(filteredSkipped)
	statesJSON, _ := json.Marshal(concepts)
	if _, err = tx.ExecContext(ctx, `INSERT INTO learning_plans(id,session_id,revision,mode,concept_states,selected_unit_ids,skipped_unit_ids,estimated_minutes,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, planID, sessionID, revision+1, learningMode(concepts), string(statesJSON), string(selectedJSON), string(skippedJSON), minutes, time.Now().UTC()); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE courses SET plan_id=?,updated_at=? WHERE id=?`, planID, time.Now().UTC(), courseID); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE artifacts SET stale=1 WHERE course_id=? AND plan_revision<=?`, courseID, revision); err != nil {
		return false, err
	}
	return true, nil
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, current := range values {
		if current == value {
			return values
		}
	}
	return append(values, value)
}
func parseServiceTime(value any) (time.Time, error) {
	if typed, ok := value.(time.Time); ok {
		return typed, nil
	}
	text := fmt.Sprint(value)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", text)
}

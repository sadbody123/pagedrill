package appcore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/model"
	pptxwriter "github.com/sadbody123/pagedrill/internal/pptx"
	"github.com/sadbody123/pagedrill/internal/store"
	"github.com/sadbody123/pagedrill/internal/workflow"
)

func (c *Core) StartDiagnostic(ctx context.Context, sessionID, titleID string) (domain.DiagnosticSession, error) {
	if existing, found, err := c.existingDiagnostic(ctx, sessionID, titleID); err != nil {
		return domain.DiagnosticSession{}, err
	} else if found {
		return existing, nil
	}
	var goal, libraryID string
	if err := c.store.DB().QueryRowContext(ctx, `SELECT goal,library_id FROM discovery_sessions WHERE id=?`, sessionID).Scan(&goal, &libraryID); err != nil {
		return domain.DiagnosticSession{}, err
	}
	result, err := c.retriever.Retrieve(ctx, libraryID, goal, 20, 4)
	if err != nil {
		return domain.DiagnosticSession{}, err
	}
	if !result.Coverage.Supported {
		return domain.DiagnosticSession{}, domain.NewError("INSUFFICIENT_EVIDENCE", "资料不足，无法生成可靠前测", true, "补充资料或缩小目标")
	}
	runner, err := c.runner(ctx, libraryID)
	if err != nil {
		return domain.DiagnosticSession{}, err
	}
	conceptOutput, concepts, err := c.conceptWorkflowInput(ctx, sessionID)
	if err != nil {
		return domain.DiagnosticSession{}, err
	}
	generated, err := runner.Diagnostic(ctx, workflow.DiagnosticInput{Concepts: conceptOutput, Evidence: result.Evidence, MaximumItems: domain.MaxDiagnosticItems})
	if err != nil {
		return domain.DiagnosticSession{}, domain.NewError("DIAGNOSTIC_GENERATION_FAILED", err.Error(), true, "检查模型后重试")
	}
	now := time.Now().UTC()
	diagnosticID := store.NewID()
	itemIDs := make([]string, 0, len(generated.Items))
	items := make([]domain.DiagnosticItem, 0, len(generated.Items))
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.DiagnosticSession{}, err
	}
	defer tx.Rollback()
	var selectedTitle int
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM title_candidates WHERE id=? AND session_id=?)`, titleID, sessionID).Scan(&selectedTitle); err != nil {
		return domain.DiagnosticSession{}, err
	}
	if selectedTitle == 0 {
		return domain.DiagnosticSession{}, domain.NewError("TITLE_NOT_FOUND", "所选标题不属于本次探索", false, "返回标题选择")
	}
	if _, err = tx.ExecContext(ctx, `UPDATE title_candidates SET selected=CASE WHEN id=? THEN 1 ELSE 0 END WHERE session_id=?`, titleID, sessionID); err != nil {
		return domain.DiagnosticSession{}, err
	}
	conceptCounts := map[string]int{}
	for _, generatedItem := range generated.Items {
		item, itemErr := groundedAssessmentItem(generatedItem, concepts, result.Evidence)
		if itemErr != nil {
			return domain.DiagnosticSession{}, itemErr
		}
		for _, conceptID := range item.ConceptIDs {
			conceptCounts[conceptID]++
			if conceptCounts[conceptID] > domain.MaxItemsPerConcept {
				return domain.DiagnosticSession{}, domain.NewError("DIAGNOSTIC_UNBALANCED", "模型为同一概念生成了过多题目", true, "重新生成前测")
			}
		}
		item.ID = store.NewID()
		itemIDs = append(itemIDs, item.ID)
		if err = insertAssessmentItem(ctx, tx, libraryID, item); err != nil {
			return domain.DiagnosticSession{}, err
		}
		items = append(items, publicAssessmentItem(item))
	}
	for conceptID := range concepts {
		if conceptCounts[conceptID] == 0 {
			return domain.DiagnosticSession{}, domain.NewError("DIAGNOSTIC_CONCEPT_MISSING", "前测没有覆盖全部核心概念", true, "重新生成前测")
		}
	}
	idsJSON, _ := json.Marshal(itemIDs)
	if _, err = tx.ExecContext(ctx, `INSERT INTO diagnostics(id,session_id,status,item_ids,created_at) VALUES(?,?,?,?,?)`, diagnosticID, sessionID, "active", string(idsJSON), now); err != nil {
		return domain.DiagnosticSession{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE discovery_sessions SET selected_title_id=?,status='diagnostic',updated_at=? WHERE id=?`, titleID, now, sessionID); err != nil {
		return domain.DiagnosticSession{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.DiagnosticSession{}, err
	}
	diagnostic := domain.DiagnosticSession{ID: diagnosticID, SessionID: sessionID, Status: "active", Items: items, CreatedAt: now.Format(time.RFC3339Nano)}
	if err = c.loadDiagnosticProgress(ctx, &diagnostic); err != nil {
		return domain.DiagnosticSession{}, err
	}
	return diagnostic, nil
}

func (c *Core) existingDiagnostic(ctx context.Context, sessionID, titleID string) (domain.DiagnosticSession, bool, error) {
	var result domain.DiagnosticSession
	var itemIDsJSON string
	var created any
	err := c.store.DB().QueryRowContext(ctx, `SELECT d.id,d.session_id,d.status,d.item_ids,d.created_at FROM diagnostics d JOIN discovery_sessions s ON s.id=d.session_id WHERE d.session_id=? AND s.selected_title_id=? ORDER BY d.created_at DESC LIMIT 1`, sessionID, titleID).Scan(&result.ID, &result.SessionID, &result.Status, &itemIDsJSON, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return result, false, nil
	}
	if err != nil {
		return result, false, err
	}
	var itemIDs []string
	if err = json.Unmarshal([]byte(itemIDsJSON), &itemIDs); err != nil {
		return result, false, err
	}
	result.Items, err = c.publicAssessmentItems(ctx, itemIDs)
	if err != nil {
		return result, false, err
	}
	parsedCreated, parseErr := parseServiceTime(created)
	result.CreatedAt = parsedCreated.Format(time.RFC3339Nano)
	err = parseErr
	if err == nil {
		err = c.loadDiagnosticProgress(ctx, &result)
	}
	return result, err == nil, err
}

func (c *Core) SubmitResponse(ctx context.Context, input domain.SubmitResponseInput) (domain.ResponseResult, error) {
	item, err := c.assessmentItem(ctx, input.ItemID)
	if err != nil {
		return domain.ResponseResult{}, err
	}
	grade := domain.GradeDraft(item, input.Response)
	responseJSON, _ := json.Marshal(input.Response)
	now := time.Now().UTC()
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.ResponseResult{}, err
	}
	defer tx.Rollback()
	var status string
	var belongs int
	if err = tx.QueryRowContext(ctx, `SELECT d.status,EXISTS(SELECT 1 FROM json_each(d.item_ids) j WHERE j.value=?) FROM diagnostics d WHERE d.id=?`, input.ItemID, input.DiagnosticID).Scan(&status, &belongs); errors.Is(err, sql.ErrNoRows) {
		return domain.ResponseResult{}, domain.NewError("DIAGNOSTIC_NOT_FOUND", "找不到当前前测", false, "重新开始前测")
	} else if err != nil {
		return domain.ResponseResult{}, err
	}
	if belongs == 0 {
		return domain.ResponseResult{}, domain.NewError("DIAGNOSTIC_ITEM_MISMATCH", "题目不属于当前前测", false, "重新开始前测")
	}
	var storedCorrect int
	err = tx.QueryRowContext(ctx, `SELECT score,correct,confidence,grading_status,grader_version FROM responses WHERE diagnostic_id=? AND item_id=?`, input.DiagnosticID, input.ItemID).Scan(&grade.Score, &storedCorrect, &grade.Confidence, &grade.Status, &grade.GraderVersion)
	if err == nil {
		grade.Correct = storedCorrect == 1
		grade.UpdatesBKT = false
		if err = tx.Commit(); err != nil {
			return domain.ResponseResult{}, err
		}
		mastery, mapErr := c.GetLearningMap(ctx)
		return domain.ResponseResult{Grade: grade, Mastery: mastery, DiagnosticComplete: status == "completed"}, mapErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.ResponseResult{}, err
	}
	if status != "active" {
		return domain.ResponseResult{}, domain.NewError("DIAGNOSTIC_ALREADY_COMPLETED", "前测已经结束，不能继续提交新答案", false, "生成个性化课程")
	}
	insertResult, err := tx.ExecContext(ctx, `INSERT INTO responses(id,diagnostic_id,item_id,response,score,correct,confidence,duration_ms,created_at,grading_status,grader_version) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(diagnostic_id,item_id) DO NOTHING`, store.NewID(), input.DiagnosticID, input.ItemID, string(responseJSON), grade.Score, boolInt(grade.Correct), grade.Confidence, input.DurationMS, now, grade.Status, grade.GraderVersion)
	if err != nil {
		return domain.ResponseResult{}, err
	}
	inserted, _ := insertResult.RowsAffected()
	if inserted > 0 {
		for _, conceptID := range item.ConceptIDs {
			if err = applyMasteryUpdate(ctx, tx, conceptID, item, grade, now); err != nil {
				return domain.ResponseResult{}, err
			}
		}
	}
	if inserted == 0 {
		return domain.ResponseResult{}, domain.NewError("DIAGNOSTIC_RESPONSE_CONFLICT", "答案提交发生冲突", true, "重新加载前测")
	}
	var answered, total int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM responses WHERE diagnostic_id=?`, input.DiagnosticID).Scan(&answered); err != nil {
		return domain.ResponseResult{}, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT json_array_length(item_ids) FROM diagnostics WHERE id=?`, input.DiagnosticID).Scan(&total); err != nil {
		return domain.ResponseResult{}, err
	}
	complete, err := diagnosticComplete(ctx, tx, input.DiagnosticID, answered, total)
	if err != nil {
		return domain.ResponseResult{}, err
	}
	if complete {
		_, err = tx.ExecContext(ctx, `UPDATE diagnostics SET status='completed',completed_at=? WHERE id=?`, now, input.DiagnosticID)
		if err != nil {
			return domain.ResponseResult{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.ResponseResult{}, err
	}
	mastery, err := c.GetLearningMap(ctx)
	return domain.ResponseResult{Grade: grade, Mastery: mastery, DiagnosticComplete: complete}, err
}

func (c *Core) StartPractice(ctx context.Context, courseID, pageID string) (domain.PracticeSession, error) {
	var sessionID, libraryID, evidenceJSON, conceptJSON string
	err := c.store.DB().QueryRowContext(ctx, `SELECT c.session_id,s.library_id,p.evidence_refs,p.concept_ids FROM courses c JOIN discovery_sessions s ON s.id=c.session_id JOIN course_pages p ON p.course_id=c.id WHERE c.id=? AND p.id=? AND p.route_state='selected'`, courseID, pageID).Scan(&sessionID, &libraryID, &evidenceJSON, &conceptJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PracticeSession{}, domain.NewError("PRACTICE_PAGE_UNAVAILABLE", "当前页面不在学习路线中", false, "返回当前学习路线")
	}
	if err != nil {
		return domain.PracticeSession{}, err
	}
	var activeID, itemIDsJSON string
	var activeCreated any
	err = c.store.DB().QueryRowContext(ctx, `SELECT id,item_ids,created_at FROM practice_sessions WHERE course_id=? AND page_id=? AND status='active' ORDER BY created_at DESC LIMIT 1`, courseID, pageID).Scan(&activeID, &itemIDsJSON, &activeCreated)
	if err == nil {
		var itemIDs []string
		_ = json.Unmarshal([]byte(itemIDsJSON), &itemIDs)
		items, loadErr := c.publicAssessmentItems(ctx, itemIDs)
		if loadErr != nil {
			return domain.PracticeSession{}, loadErr
		}
		created, parseErr := parseServiceTime(activeCreated)
		return domain.PracticeSession{ID: activeID, CourseID: courseID, PageID: pageID, Status: "active", Items: items, CreatedAt: created.Format(time.RFC3339Nano)}, parseErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.PracticeSession{}, err
	}
	var evidence []domain.EvidenceRef
	var conceptIDs []string
	_ = json.Unmarshal([]byte(evidenceJSON), &evidence)
	_ = json.Unmarshal([]byte(conceptJSON), &conceptIDs)
	if len(evidence) == 0 || len(conceptIDs) == 0 {
		return domain.PracticeSession{}, domain.NewError("PRACTICE_EVIDENCE_MISSING", "当前学习页缺少可验证的概念或证据", true, "继续阅读或重新生成课程")
	}
	conceptOutput, conceptMap, err := c.conceptWorkflowInput(ctx, sessionID)
	if err != nil {
		return domain.PracticeSession{}, err
	}
	allowed := make(map[string]bool, len(conceptIDs))
	pageConcepts := make(map[string]domain.Concept, len(conceptIDs))
	for _, id := range conceptIDs {
		allowed[id] = true
		if concept, ok := conceptMap[id]; ok {
			pageConcepts[id] = concept
		}
	}
	filtered := workflow.ConceptOutput{}
	for _, generated := range conceptOutput.Concepts {
		for id, concept := range conceptMap {
			if allowed[id] && normalizeConceptName(generated.Name) == normalizeConceptName(concept.Name) {
				filtered.Concepts = append(filtered.Concepts, generated)
				break
			}
		}
	}
	if len(filtered.Concepts) == 0 {
		return domain.PracticeSession{}, domain.NewError("PRACTICE_CONCEPT_MISSING", "当前页概念不在本次学习地图中", true, "重新生成课程")
	}
	runner, err := c.runner(ctx, libraryID)
	if err != nil {
		return domain.PracticeSession{}, err
	}
	generated, err := runner.Diagnostic(ctx, workflow.DiagnosticInput{Concepts: filtered, Evidence: evidence, MaximumItems: 1})
	if err != nil {
		return domain.PracticeSession{}, domain.NewError("PRACTICE_GENERATION_FAILED", err.Error(), true, "检查模型后重试")
	}
	item, err := groundedAssessmentItem(generated.Items[0], pageConcepts, evidence)
	if err != nil {
		return domain.PracticeSession{}, err
	}
	item.ID = store.NewID()
	now := time.Now().UTC()
	practiceID := store.NewID()
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.PracticeSession{}, err
	}
	defer tx.Rollback()
	if err = insertAssessmentItem(ctx, tx, libraryID, item); err != nil {
		return domain.PracticeSession{}, err
	}
	itemIDs, _ := json.Marshal([]string{item.ID})
	if _, err = tx.ExecContext(ctx, `INSERT INTO practice_sessions(id,course_id,page_id,status,item_ids,created_at) VALUES(?,?,?,'active',?,?)`, practiceID, courseID, pageID, string(itemIDs), now); err != nil {
		return domain.PracticeSession{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.PracticeSession{}, err
	}
	return domain.PracticeSession{ID: practiceID, CourseID: courseID, PageID: pageID, Status: "active", Items: []domain.DiagnosticItem{publicAssessmentItem(item)}, CreatedAt: now.Format(time.RFC3339Nano)}, nil
}

func (c *Core) SubmitPractice(ctx context.Context, input domain.SubmitPracticeInput) (domain.PracticeResult, error) {
	item, err := c.assessmentItem(ctx, input.ItemID)
	if err != nil {
		return domain.PracticeResult{}, err
	}
	grade := domain.GradeDraft(item, input.Response)
	responseJSON, _ := json.Marshal(input.Response)
	now := time.Now().UTC()
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.PracticeResult{}, err
	}
	defer tx.Rollback()
	var status string
	var exists int
	if err = tx.QueryRowContext(ctx, `SELECT p.status,EXISTS(SELECT 1 FROM json_each(p.item_ids) j WHERE j.value=?) FROM practice_sessions p WHERE p.id=?`, input.ItemID, input.PracticeID).Scan(&status, &exists); errors.Is(err, sql.ErrNoRows) {
		return domain.PracticeResult{}, domain.NewError("PRACTICE_NOT_FOUND", "找不到当前练习", false, "重新开始练习")
	} else if err != nil {
		return domain.PracticeResult{}, err
	}
	if exists == 0 {
		return domain.PracticeResult{}, domain.NewError("PRACTICE_ITEM_MISMATCH", "练习题不属于当前练习", false, "重新开始练习")
	}
	var storedCorrect int
	err = tx.QueryRowContext(ctx, `SELECT score,correct,confidence,grading_status,grader_version FROM practice_responses WHERE practice_id=? AND item_id=?`, input.PracticeID, input.ItemID).Scan(&grade.Score, &storedCorrect, &grade.Confidence, &grade.Status, &grade.GraderVersion)
	if err == nil {
		grade.Correct = storedCorrect == 1
		grade.UpdatesBKT = false
		if err = tx.Commit(); err != nil {
			return domain.PracticeResult{}, err
		}
		mastery, mapErr := c.GetLearningMap(ctx)
		return domain.PracticeResult{Grade: grade, Mastery: mastery}, mapErr
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.PracticeResult{}, err
	}
	if status != "active" {
		return domain.PracticeResult{}, domain.NewError("PRACTICE_ALREADY_COMPLETED", "练习已经提交", false, "继续当前学习路线")
	}
	insertedResult, err := tx.ExecContext(ctx, `INSERT INTO practice_responses(id,practice_id,item_id,response,score,correct,confidence,duration_ms,created_at,grading_status,grader_version) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(practice_id,item_id) DO NOTHING`, store.NewID(), input.PracticeID, input.ItemID, string(responseJSON), grade.Score, boolInt(grade.Correct), grade.Confidence, input.DurationMS, now, grade.Status, grade.GraderVersion)
	if err != nil {
		return domain.PracticeResult{}, err
	}
	inserted, _ := insertedResult.RowsAffected()
	if inserted == 0 {
		return domain.PracticeResult{}, domain.NewError("PRACTICE_RESPONSE_CONFLICT", "练习提交发生冲突", true, "重新加载当前页面")
	}
	if inserted > 0 {
		for _, conceptID := range item.ConceptIDs {
			if err = applyMasteryUpdate(ctx, tx, conceptID, item, grade, now); err != nil {
				return domain.PracticeResult{}, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE practice_sessions SET status='completed',completed_at=COALESCE(completed_at,?) WHERE id=?`, now, input.PracticeID); err != nil {
		return domain.PracticeResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.PracticeResult{}, err
	}
	mastery, err := c.GetLearningMap(ctx)
	return domain.PracticeResult{Grade: grade, Mastery: mastery}, err
}

func diagnosticComplete(ctx context.Context, tx *sql.Tx, diagnosticID string, answered, total int) (bool, error) {
	if answered >= total {
		return true, nil
	}
	progress := map[string]domain.ConceptEvidence{}
	rows, err := tx.QueryContext(ctx, `SELECT a.concept_ids FROM diagnostics d,json_each(d.item_ids) j JOIN assessment_items a ON a.id=j.value WHERE d.id=?`, diagnosticID)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return false, err
		}
		var ids []string
		_ = json.Unmarshal([]byte(raw), &ids)
		for _, id := range ids {
			if _, ok := progress[id]; !ok {
				progress[id] = domain.ConceptEvidence{}
			}
		}
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT a.concept_ids,r.confidence FROM responses r JOIN assessment_items a ON a.id=r.item_id WHERE r.diagnostic_id=?`, diagnosticID)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var raw string
		var confidence float64
		if err = rows.Scan(&raw, &confidence); err != nil {
			rows.Close()
			return false, err
		}
		var ids []string
		_ = json.Unmarshal([]byte(raw), &ids)
		for _, id := range ids {
			state := progress[id]
			state.Asked++
			if confidence >= domain.MinimumGradingConfidence {
				state.Reliable++
			}
			progress[id] = state
		}
	}
	rows.Close()
	if len(progress) == 0 {
		return false, nil
	}
	for _, state := range progress {
		if state.Reliable < domain.EarlyStopEvidence && state.Asked < domain.MaxItemsPerConcept {
			return false, nil
		}
	}
	return true, nil
}

func (c *Core) GenerateCourse(ctx context.Context, input domain.GenerateCourseInput) (domain.CourseRecord, error) {
	if strings.TrimSpace(input.SessionID) == "" || strings.TrimSpace(input.DiagnosticID) == "" {
		return domain.CourseRecord{}, domain.NewError("INVALID_COURSE_REQUEST", "探索会话和前测不能为空", true, "完成前测后再生成课程")
	}
	var diagnosticStatus string
	err := c.store.DB().QueryRowContext(ctx, `SELECT status FROM diagnostics WHERE id=? AND session_id=?`, input.DiagnosticID, input.SessionID).Scan(&diagnosticStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.CourseRecord{}, domain.NewError("DIAGNOSTIC_SESSION_MISMATCH", "前测不属于当前探索会话", false, "返回本次探索并重新前测")
	}
	if err != nil {
		return domain.CourseRecord{}, err
	}
	if diagnosticStatus != "completed" {
		return domain.CourseRecord{}, domain.NewError("DIAGNOSTIC_INCOMPLETE", "需要先完成前测才能生成个性化课程", true, "继续完成前测")
	}
	var existingCourseID string
	err = c.store.DB().QueryRowContext(ctx, `SELECT id FROM courses WHERE session_id=? ORDER BY created_at DESC LIMIT 1`, input.SessionID).Scan(&existingCourseID)
	if err == nil {
		return c.GetCourse(ctx, existingCourseID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return domain.CourseRecord{}, err
	}
	var goal, libraryID, title string
	if err = c.store.DB().QueryRowContext(ctx, `SELECT s.goal,s.library_id,t.title FROM discovery_sessions s JOIN title_candidates t ON t.id=s.selected_title_id AND t.session_id=s.id AND t.selected=1 WHERE s.id=?`, input.SessionID).Scan(&goal, &libraryID, &title); err != nil {
		return domain.CourseRecord{}, err
	}
	retrieved, err := c.retriever.Retrieve(ctx, libraryID, goal, 20, 4)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	if !retrieved.Coverage.Supported {
		return domain.CourseRecord{}, domain.NewError("INSUFFICIENT_EVIDENCE", "资料不足，课程生成已停止", true, "补充资料或缩小目标")
	}
	_, conceptMap, err := c.conceptWorkflowInput(ctx, input.SessionID)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	units := make([]domain.RouteUnit, 0, len(retrieved.Evidence))
	for _, evidence := range retrieved.Evidence {
		units = append(units, domain.RouteUnit{ID: evidence.ContentUnitID, ConceptIDs: conceptsForUnit(evidence.ContentUnitID, conceptMap), Minutes: 4})
	}
	route := domain.BuildRoute(units, conceptMap)
	concepts := make([]domain.Concept, 0, len(conceptMap))
	for _, concept := range conceptMap {
		concepts = append(concepts, concept)
	}
	allUnits := make([]string, 0, len(units))
	for _, unit := range units {
		allUnits = append(allUnits, unit.ID)
	}
	runner, runnerErr := c.runner(ctx, libraryID)
	if runnerErr != nil {
		return domain.CourseRecord{}, runnerErr
	}
	generated, err := runner.Course(ctx, workflow.CourseInput{Title: title, Route: domain.LearningRoute{Selected: allUnits}, Concepts: concepts, Evidence: retrieved.Evidence})
	if err != nil {
		return domain.CourseRecord{}, domain.NewError("COURSE_GENERATION_FAILED", err.Error(), true, "检查模型后重试")
	}
	evidenceByID := make(map[string]domain.EvidenceRef, len(retrieved.Evidence))
	for _, evidence := range retrieved.Evidence {
		evidenceByID[evidence.ContentUnitID] = evidence
	}
	generated, err = completeCourseConceptPages(generated, conceptMap, evidenceByID)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	diagnosticSummary, err := c.buildDiagnosticSummary(ctx, input.DiagnosticID, conceptMap, route)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	blueprintJSON, _ := json.Marshal(courseBlueprint{DiagnosticID: input.DiagnosticID, DiagnosticSummary: diagnosticSummary})
	now := time.Now().UTC()
	planID, courseID := store.NewID(), store.NewID()
	selectedJSON, _ := json.Marshal(route.Selected)
	skippedJSON, _ := json.Marshal(route.Skipped)
	statesJSON, _ := json.Marshal(conceptMap)
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO learning_plans(id,session_id,revision,mode,concept_states,selected_unit_ids,skipped_unit_ids,estimated_minutes,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, planID, input.SessionID, 1, learningMode(conceptMap), string(statesJSON), string(selectedJSON), string(skippedJSON), route.EstimatedMinutes, now)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO courses(id,session_id,plan_id,title,language,status,blueprint,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, courseID, input.SessionID, planID, title, "zh", "ready", string(blueprintJSON), now, now)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	record := domain.CourseRecord{ID: courseID, Title: title, Status: "ready", PlanRevision: 1, Mode: learningMode(conceptMap), CreatedAt: now.Format(time.RFC3339Nano)}
	deck := pptxwriter.Deck{Title: title, Subtitle: fmt.Sprintf("%s路线 · 前测后生成", record.Mode), Slides: []pptxwriter.Slide{{Title: "诊断摘要与个性化路线", Body: diagnosticSummary}}}
	for index, page := range generated.Pages {
		page.Title = strings.TrimSpace(page.Title)
		page.ConceptIDs = normalizeConceptIDs(page.ConceptIDs, conceptMap)
		pageID := store.NewID()
		refs := make([]domain.EvidenceRef, 0, len(page.EvidenceUnitIDs))
		for _, id := range page.EvidenceUnitIDs {
			if evidence, ok := evidenceByID[id]; ok {
				refs = append(refs, evidence)
				for _, conceptID := range conceptsForUnit(id, conceptMap) {
					page.ConceptIDs = appendUnique(page.ConceptIDs, conceptID)
				}
			}
		}
		if page.Title == "" || len(page.Bullets) == 0 || len(page.ConceptIDs) == 0 {
			return domain.CourseRecord{}, domain.NewError("COURSE_PAGE_INVALID", "课程页缺少标题、内容或有效概念", true, "重新生成课程")
		}
		if len(refs) == 0 {
			return domain.CourseRecord{}, domain.NewError("COURSE_PAGE_UNGROUNDED", "课程页缺少有效来源", true, "重新生成课程")
		}
		routeState := coursePageRouteState(page.ConceptIDs, conceptMap)
		elements, _ := json.Marshal(page.Bullets)
		conceptJSON, _ := json.Marshal(page.ConceptIDs)
		refsJSON, _ := json.Marshal(refs)
		_, err = tx.ExecContext(ctx, `INSERT INTO course_pages(id,course_id,order_index,title,layout,elements,concept_ids,evidence_refs,notes,route_state) VALUES(?,?,?,?,?,?,?,?,?,?)`, pageID, courseID, index, page.Title, "content", string(elements), string(conceptJSON), string(refsJSON), "", routeState)
		if err != nil {
			return domain.CourseRecord{}, err
		}
		record.Pages = append(record.Pages, domain.CoursePage{ID: pageID, OrderIndex: index, Title: page.Title, Bullets: page.Bullets, ConceptIDs: page.ConceptIDs, Evidence: refs, RouteState: routeState})
		if routeState == "selected" {
			deck.Slides = append(deck.Slides, pptxwriter.Slide{Title: page.Title, Body: page.Bullets, Source: sourceLabel(refs[0]), ImagePath: refs[0].AssetPath})
		}
	}
	artifactDir := filepath.Join(c.dataDir, "artifacts", courseID, "v1")
	pptxPath := filepath.Join(artifactDir, "course.pptx")
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(artifactDir)
		}
	}()
	if err = pptxwriter.Write(pptxPath, deck); err != nil {
		return domain.CourseRecord{}, err
	}
	digest, err := fileHash(pptxPath)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	metadataJSON, _ := json.Marshal(map[string]any{"editable": true, "aspect_ratio": "16:9", "diagnostic_id": input.DiagnosticID})
	_, err = tx.ExecContext(ctx, `INSERT INTO artifacts(id,course_id,artifact_type,path,content_hash,plan_revision,stale,metadata,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, store.NewID(), courseID, "pptx", pptxPath, digest, 1, 0, string(metadataJSON), now)
	if err != nil {
		return domain.CourseRecord{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE discovery_sessions SET status='course_ready',updated_at=? WHERE id=?`, now, input.SessionID); err != nil {
		return domain.CourseRecord{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.CourseRecord{}, err
	}
	committed = true
	record.PPTXPath = pptxPath
	for index := range record.Pages {
		c.hydrateEvidence(ctx, record.Pages[index].Evidence)
	}
	return record, nil
}

type courseBlueprint struct {
	DiagnosticID      string   `json:"diagnostic_id"`
	DiagnosticSummary []string `json:"diagnostic_summary"`
}

func (c *Core) buildDiagnosticSummary(ctx context.Context, diagnosticID string, concepts map[string]domain.Concept, route domain.LearningRoute) ([]string, error) {
	var answered, correct, reliable int
	var averageConfidence float64
	err := c.store.DB().QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(correct),0),COALESCE(SUM(CASE WHEN confidence>=? THEN 1 ELSE 0 END),0),COALESCE(AVG(confidence),0) FROM responses WHERE diagnostic_id=?`, domain.MinimumGradingConfidence, diagnosticID).Scan(&answered, &correct, &reliable, &averageConfidence)
	if err != nil {
		return nil, err
	}
	mastered, review, learn := 0, 0, 0
	for _, concept := range concepts {
		switch domain.MasteryState(concept.Probability, concept.EvidenceCount, concept.Forced) {
		case "mastered":
			mastered++
		case "review":
			review++
		default:
			learn++
		}
	}
	return []string{
		fmt.Sprintf("前测作答 %d 题，匹配参考答案 %d 题，旧规则置信门槛计数 %d 题", answered, correct, reliable),
		fmt.Sprintf("历史评分参数均值 %.0f%%（未经校准，不代表掌握度）", averageConfidence*100),
		fmt.Sprintf("历史实验分类：mastered %d，review %d，learn %d（待独立验证）", mastered, review, learn),
		fmt.Sprintf("个性化路线：保留 %d 个证据单元，旧规则跳过 %d 个单元", len(route.Selected), len(route.Skipped)),
	}, nil
}

func (c *Core) regenerateCoursePPTX(ctx context.Context, courseID string) error {
	record, err := c.GetCourse(ctx, courseID)
	if err != nil {
		return err
	}
	if record.PPTXPath != "" {
		return nil
	}
	var blueprintRaw string
	if err = c.store.DB().QueryRowContext(ctx, `SELECT blueprint FROM courses WHERE id=?`, courseID).Scan(&blueprintRaw); err != nil {
		return err
	}
	blueprint := courseBlueprint{}
	_ = json.Unmarshal([]byte(blueprintRaw), &blueprint)
	summary := append([]string{}, blueprint.DiagnosticSummary...)
	summary = append(summary, fmt.Sprintf("当前路线版本：v%d", record.PlanRevision))
	deck := pptxwriter.Deck{Title: record.Title, Subtitle: fmt.Sprintf("%s路线 · 动态修订 v%d", record.Mode, record.PlanRevision), Slides: []pptxwriter.Slide{{Title: "诊断摘要与个性化路线", Body: summary}}}
	for _, page := range record.Pages {
		if page.RouteState == "skipped" {
			continue
		}
		source := ""
		if len(page.Evidence) > 0 {
			source = sourceLabel(page.Evidence[0])
		}
		imagePath := ""
		if len(page.Evidence) > 0 {
			imagePath = page.Evidence[0].AssetPath
		}
		deck.Slides = append(deck.Slides, pptxwriter.Slide{Title: page.Title, Body: page.Bullets, Source: source, ImagePath: imagePath})
	}
	artifactDir := filepath.Join(c.dataDir, "artifacts", courseID, fmt.Sprintf("v%d", record.PlanRevision))
	pptxPath := filepath.Join(artifactDir, "course.pptx")
	if err = pptxwriter.Write(pptxPath, deck); err != nil {
		return err
	}
	digest, err := fileHash(pptxPath)
	if err != nil {
		return err
	}
	_, err = c.store.DB().ExecContext(ctx, `INSERT INTO artifacts(id,course_id,artifact_type,path,content_hash,plan_revision,stale,metadata,created_at) VALUES(?,?,?,?,?,?,0,?,?)`, store.NewID(), courseID, "pptx", pptxPath, digest, record.PlanRevision, `{"editable":true,"aspect_ratio":"16:9","regenerated":true}`, time.Now().UTC())
	return err
}

func groundedAssessmentItem(item domain.AssessmentItem, concepts map[string]domain.Concept, evidence []domain.EvidenceRef) (domain.AssessmentItem, error) {
	item.Stem = strings.TrimSpace(item.Stem)
	if item.Stem == "" || item.Answer == nil {
		return item, domain.NewError("INVALID_ASSESSMENT_ITEM", "模型生成了不完整的题目", true, "重新生成题目")
	}
	allowedTypes := map[string]bool{"single_choice": true, "multiple_choice": true, "true_false": true, "numeric": true, "short_answer": true}
	if !allowedTypes[item.ItemType] || item.Difficulty < 0 || item.Difficulty > 1 || item.Confidence < 0 || item.Confidence > 1 {
		return item, domain.NewError("INVALID_ASSESSMENT_ITEM", "模型生成了无法评分的题目", true, "重新生成题目")
	}
	if (item.ItemType == "single_choice" || item.ItemType == "multiple_choice") && len(item.Options) < 2 {
		return item, domain.NewError("INVALID_ASSESSMENT_OPTIONS", "选择题缺少有效选项", true, "重新生成题目")
	}
	item.ConceptIDs = normalizeConceptIDs(item.ConceptIDs, concepts)
	if len(item.ConceptIDs) == 0 {
		return item, domain.NewError("ASSESSMENT_CONCEPT_MISSING", "题目没有关联本次学习概念", true, "重新生成题目")
	}
	available := make(map[string]domain.EvidenceRef, len(evidence))
	for _, reference := range evidence {
		available[reference.ContentUnitID] = reference
	}
	var grounded []domain.EvidenceRef
	for _, reference := range item.Evidence {
		if trusted, ok := available[reference.ContentUnitID]; ok {
			grounded = append(grounded, trusted)
		}
	}
	if len(grounded) == 0 {
		return item, domain.NewError("ASSESSMENT_EVIDENCE_MISSING", "题目缺少可验证来源", true, "补充资料或重新生成")
	}
	item.Evidence = grounded
	return item, nil
}

func insertAssessmentItem(ctx context.Context, tx *sql.Tx, libraryID string, item domain.AssessmentItem) error {
	options, _ := json.Marshal(item.Options)
	answer, _ := json.Marshal(item.Answer)
	conceptIDs, _ := json.Marshal(item.ConceptIDs)
	evidence, _ := json.Marshal(item.Evidence)
	metadata, _ := json.Marshal(item.Metadata)
	_, err := tx.ExecContext(ctx, `INSERT INTO assessment_items(id,library_id,item_type,stem,options,answer,rationale,rubric,concept_ids,evidence_refs,difficulty,confidence) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, item.ID, libraryID, item.ItemType, item.Stem, string(options), string(answer), "", string(metadata), string(conceptIDs), string(evidence), item.Difficulty, item.Confidence)
	return err
}

func (c *Core) assessmentItem(ctx context.Context, itemID string) (domain.AssessmentItem, error) {
	var item domain.AssessmentItem
	var options, answer, concepts, evidence, metadata string
	err := c.store.DB().QueryRowContext(ctx, `SELECT id,item_type,stem,options,answer,concept_ids,evidence_refs,difficulty,confidence,rubric FROM assessment_items WHERE id=?`, itemID).Scan(&item.ID, &item.ItemType, &item.Stem, &options, &answer, &concepts, &evidence, &item.Difficulty, &item.Confidence, &metadata)
	if err != nil {
		return item, err
	}
	_ = json.Unmarshal([]byte(options), &item.Options)
	_ = json.Unmarshal([]byte(answer), &item.Answer)
	_ = json.Unmarshal([]byte(concepts), &item.ConceptIDs)
	_ = json.Unmarshal([]byte(evidence), &item.Evidence)
	_ = json.Unmarshal([]byte(metadata), &item.Metadata)
	return item, nil
}

func (c *Core) publicAssessmentItems(ctx context.Context, ids []string) ([]domain.DiagnosticItem, error) {
	items := make([]domain.DiagnosticItem, 0, len(ids))
	for _, id := range ids {
		item, err := c.assessmentItem(ctx, id)
		if err != nil {
			return nil, err
		}
		items = append(items, publicAssessmentItem(item))
	}
	return items, nil
}

func publicAssessmentItem(item domain.AssessmentItem) domain.DiagnosticItem {
	return domain.DiagnosticItem{ID: item.ID, ItemType: item.ItemType, Stem: item.Stem, Options: item.Options, ConceptIDs: item.ConceptIDs, Difficulty: item.Difficulty, Evidence: item.Evidence}
}

func applyMasteryUpdate(ctx context.Context, tx *sql.Tx, conceptID string, item domain.AssessmentItem, grade domain.GradedResponse, now time.Time) error {
	probability := .2
	evidenceCount := 0
	forced := 0
	scanErr := tx.QueryRowContext(ctx, `SELECT probability,evidence_count,forced FROM mastery_states WHERE concept_id=?`, conceptID).Scan(&probability, &evidenceCount, &forced)
	if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
		return scanErr
	}
	next, count := domain.ApplyResponse(probability, evidenceCount, item, grade)
	_, err := tx.ExecContext(ctx, `INSERT INTO mastery_states(concept_id,probability,evidence_count,forced,model_version,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(concept_id) DO UPDATE SET probability=excluded.probability,evidence_count=excluded.evidence_count,updated_at=excluded.updated_at`, conceptID, next, count, forced, "bkt-v1", now)
	return err
}

func (c *Core) runner(ctx context.Context, libraryID string) (*workflow.Runner, error) {
	settings, err := c.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.ModelProvider == "" || settings.ChatModel == "" {
		return nil, domain.NewError("MODEL_REQUIRED", "需要先配置模型", true, "打开设置")
	}
	library, err := c.store.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	if settings.ModelProvider == "openai-compatible" && !library.CloudProcessingAllowed {
		return nil, domain.NewError("CLOUD_PROCESSING_DISABLED", "资料库未允许云端处理", true, "开启云端处理授权")
	}
	key := ""
	if settings.ModelProvider == "openai-compatible" {
		key, _ = c.secrets.Get("model-api-key")
		if key == "" {
			return nil, domain.NewError("API_KEY_REQUIRED", "未找到模型 API Key", true, "在设置中保存 API Key")
		}
	}
	client, err := chatModelClient(settings, key)
	if err != nil {
		return nil, err
	}
	return workflow.New(client, c.store), nil
}

func chatModelClient(settings domain.Settings, apiKey string) (model.Client, error) {
	if err := model.ValidateReasoningEffort(settings.ReasoningEffort); err != nil {
		return model.Client{}, domain.NewError("INVALID_REASONING_EFFORT", "推理强度须为默认、low、medium、high 或 max", true, "在模型设置中选择服务支持的推理强度")
	}
	timeout, err := model.GenerationTimeoutFromSeconds(settings.GenerationTimeoutSeconds)
	if err != nil {
		return model.Client{}, domain.NewError("INVALID_GENERATION_TIMEOUT", "生成超时须为 0（默认 180 秒），或 30–600 秒", true, "在模型设置中调整生成超时")
	}
	baseURL := settings.BaseURL
	if settings.ModelProvider == "ollama" {
		baseURL = settings.OllamaURL
	}
	return model.Client{Provider: settings.ModelProvider, BaseURL: baseURL, Model: settings.ChatModel, APIKey: apiKey, ReasoningEffort: settings.ReasoningEffort, GenerationTimeout: timeout}, nil
}

func (c *Core) conceptWorkflowInput(ctx context.Context, sessionID string) (workflow.ConceptOutput, map[string]domain.Concept, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT c.id,c.name,c.description,c.evidence_refs,COALESCE(m.probability,.2),COALESCE(m.evidence_count,0),COALESCE(m.forced,0) FROM discovery_concepts dc JOIN concepts c ON c.id=dc.concept_id LEFT JOIN mastery_states m ON m.concept_id=c.id WHERE dc.session_id=? ORDER BY dc.order_index`, sessionID)
	if err != nil {
		return workflow.ConceptOutput{}, nil, err
	}
	output := workflow.ConceptOutput{}
	concepts := map[string]domain.Concept{}
	var conceptOrder []string
	for rows.Next() {
		var concept domain.Concept
		var refsJSON string
		var forced int
		if err = rows.Scan(&concept.ID, &concept.Name, &concept.Description, &refsJSON, &concept.Probability, &concept.EvidenceCount, &forced); err != nil {
			return output, nil, err
		}
		var refs []string
		_ = json.Unmarshal([]byte(refsJSON), &refs)
		concept.Forced = forced == 1
		concept.EvidenceUnitIDs = refs
		concepts[concept.ID] = concept
		conceptOrder = append(conceptOrder, concept.ID)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return output, nil, err
	}
	if err = rows.Close(); err != nil {
		return output, nil, err
	}
	edgeRows, err := c.store.DB().QueryContext(ctx, `SELECT e.from_concept_id,e.to_concept_id FROM concept_edges e JOIN discovery_concepts dc ON dc.concept_id=e.to_concept_id WHERE dc.session_id=? AND e.relation='prerequisite' ORDER BY e.rowid`, sessionID)
	if err != nil {
		return output, nil, err
	}
	for edgeRows.Next() {
		var fromID, toID string
		if err = edgeRows.Scan(&fromID, &toID); err != nil {
			edgeRows.Close()
			return output, nil, err
		}
		concept, ok := concepts[toID]
		if ok {
			concept.Prerequisites = appendUnique(concept.Prerequisites, fromID)
			concepts[toID] = concept
		}
	}
	if err = edgeRows.Err(); err != nil {
		edgeRows.Close()
		return output, nil, err
	}
	if err = edgeRows.Close(); err != nil {
		return output, nil, err
	}
	for _, conceptID := range conceptOrder {
		concept := concepts[conceptID]
		output.Concepts = append(output.Concepts, struct {
			Name            string   `json:"name"`
			Description     string   `json:"description"`
			Prerequisites   []string `json:"prerequisites"`
			EvidenceUnitIDs []string `json:"evidence_unit_ids"`
		}{Name: concept.Name, Description: concept.Description, Prerequisites: concept.Prerequisites, EvidenceUnitIDs: concept.EvidenceUnitIDs})
	}
	return output, concepts, nil
}
func normalizeConceptIDs(ids []string, concepts map[string]domain.Concept) []string {
	byName := map[string]string{}
	for id, concept := range concepts {
		byName[strings.ToLower(concept.Name)] = id
	}
	var result []string
	for _, id := range ids {
		if _, ok := concepts[id]; ok {
			result = append(result, id)
		} else if mapped := byName[strings.ToLower(id)]; mapped != "" {
			result = append(result, mapped)
		}
	}
	return result
}
func conceptsForUnit(unitID string, concepts map[string]domain.Concept) []string {
	var result []string
	for id, concept := range concepts {
		for _, reference := range concept.EvidenceUnitIDs {
			if reference == unitID {
				result = append(result, id)
				break
			}
		}
	}
	sort.Strings(result)
	return result
}
func completeCourseConceptPages(output workflow.CourseOutput, concepts map[string]domain.Concept, evidenceByID map[string]domain.EvidenceRef) (workflow.CourseOutput, error) {
	covered := map[string]bool{}
	for _, page := range output.Pages {
		for _, id := range normalizeConceptIDs(page.ConceptIDs, concepts) {
			covered[id] = true
		}
		for _, unitID := range page.EvidenceUnitIDs {
			for _, id := range conceptsForUnit(unitID, concepts) {
				covered[id] = true
			}
		}
	}
	ids := make([]string, 0, len(concepts))
	for id := range concepts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if covered[id] {
			continue
		}
		concept := concepts[id]
		var source domain.EvidenceRef
		for _, unitID := range concept.EvidenceUnitIDs {
			if evidence, ok := evidenceByID[unitID]; ok {
				source = evidence
				break
			}
		}
		if source.ContentUnitID == "" || strings.TrimSpace(source.Excerpt) == "" {
			return output, domain.NewError("INSUFFICIENT_CONCEPT_EVIDENCE", "概念缺少可恢复的资料页", true, "补充资料或缩小目标")
		}
		bullets := []string{source.Excerpt}
		if description := strings.TrimSpace(concept.Description); description != "" {
			bullets = append([]string{description}, bullets...)
		}
		output.Pages = append(output.Pages, workflow.CoursePage{Title: concept.Name + " · 证据回看", Bullets: bullets, ConceptIDs: []string{id}, EvidenceUnitIDs: []string{source.ContentUnitID}})
	}
	return output, nil
}
func coursePageRouteState(conceptIDs []string, concepts map[string]domain.Concept) string {
	if len(conceptIDs) == 0 {
		return "selected"
	}
	for _, id := range conceptIDs {
		concept, ok := concepts[id]
		if !ok || domain.MasteryState(concept.Probability, concept.EvidenceCount, concept.Forced) != "mastered" {
			return "selected"
		}
	}
	return "skipped"
}
func learningMode(concepts map[string]domain.Concept) string {
	mastered := 0
	for _, concept := range concepts {
		if domain.MasteryState(concept.Probability, concept.EvidenceCount, concept.Forced) == "mastered" {
			mastered++
		}
	}
	if mastered == 0 {
		return "full"
	}
	if mastered == len(concepts) {
		return "review"
	}
	return "partial"
}
func sourceLabel(evidence domain.EvidenceRef) string {
	locator, _ := json.Marshal(evidence.Locator)
	return evidence.DocumentTitle + " · " + string(locator)
}
func fileHash(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

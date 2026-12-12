package learningpack

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Service struct {
	DB    *sql.DB
	Grade Grader
	Now   func() time.Time
}

// ErrVersionConflict means this package ID and version already identify
// different content on this machine. Database failures are reported separately.
var ErrVersionConflict = errors.New("本机已有相同标识和版本但内容不同的学习包，请修改版本号后再导入")

func NewService(db *sql.DB, grader Grader) *Service {
	return &Service{DB: db, Grade: grader, Now: time.Now}
}

type Summary struct {
	Hash     string `json:"hash"`
	ID       string `json:"id"`
	Version  string `json:"version"`
	Title    string `json:"title"`
	Reviewed bool   `json:"reviewed"`
	Stale    bool   `json:"stale"`
}
type Response struct {
	QuestionID    string `json:"question_id"`
	Answer        string `json:"answer"`
	Correct       bool   `json:"correct"`
	HintUsed      bool   `json:"hint_used"`
	Status        string `json:"status"`
	GraderVersion string `json:"grader_version"`
	Feedback      string `json:"feedback"`
	DurationMS    int64  `json:"duration_ms"`
	CreatedAt     string `json:"created_at"`
}
type Assessment struct {
	ID          string     `json:"id"`
	Hash        string     `json:"hash"`
	Phase       string     `json:"phase"`
	Status      string     `json:"status"`
	ItemIDs     []string   `json:"item_ids"`
	Responses   []Response `json:"responses"`
	CreatedAt   string     `json:"created_at"`
	CompletedAt string     `json:"completed_at"`
	DueAt       string     `json:"due_at"`
}
type SkillResult struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	NeedsPractice bool   `json:"needs_practice"`
}
type Progress struct {
	Hash         string        `json:"hash"`
	Reviewed     bool          `json:"reviewed"`
	Skills       []SkillResult `json:"skills"`
	Assessments  []Assessment  `json:"assessments"`
	ReadSkillIDs []string      `json:"read_skill_ids"`
	ReviewedBy   string        `json:"reviewed_by"`
	ReviewedAt   string        `json:"reviewed_at"`
	Stale        bool          `json:"stale"`
}

const timestampLayout = "2006-01-02T15:04:05.000000000Z"

func (s *Service) MarkRead(ctx context.Context, hash, skillID string) error {
	p, _, err := s.Get(ctx, hash)
	if err != nil {
		return err
	}
	found := false
	for _, skill := range p.Skills {
		if skill.ID == skillID {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("unknown skill")
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO package_reading(content_hash,skill_id,read_at) VALUES(?,?,?) ON CONFLICT DO NOTHING", hash, skillID, s.Now().UTC().Format(timestampLayout))
	return err
}

// TryPractice gives formative feedback without consuming an assessment answer.
// It is deliberately unavailable for pretest, posttest and delayed review.
func (s *Service) TryPractice(ctx context.Context, assessmentID, questionID, answer string) (Grade, error) {
	a, err := s.Assessment(ctx, assessmentID)
	if err != nil {
		return Grade{}, err
	}
	if a.Phase != "practice" || a.Status != "active" || !contains(a.ItemIDs, questionID) {
		return Grade{}, fmt.Errorf("active practice required")
	}
	// Formative feedback is assistance. Record it before grading, so a later
	// formal pass cannot be mistaken for an unaided first attempt.
	if _, err = s.Hint(ctx, assessmentID, questionID); err != nil {
		return Grade{}, err
	}
	p, _, err := s.Get(ctx, a.Hash)
	if err != nil {
		return Grade{}, err
	}
	for _, q := range p.Questions {
		if q.ID == questionID && q.Phase == "practice" && q.Kind != "self_check" {
			return s.Grade(ctx, q, answer)
		}
	}
	return Grade{}, fmt.Errorf("trial runs are available only for SQL practice questions")
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func (s *Service) Install(ctx context.Context, p Package) (Summary, error) {
	if err := p.Validate(); err != nil {
		return Summary{}, err
	}
	manifest, err := json.Marshal(p)
	if err != nil {
		return Summary{}, err
	}
	// Importing a package never imports another machine's trust decision.
	reviewed := false
	_, err = s.DB.ExecContext(ctx, `INSERT INTO learning_packages(content_hash,package_id,version,manifest,reviewed,imported_at) VALUES(?,?,?,?,?,?) ON CONFLICT(package_id,version) DO NOTHING`, p.ContentHash, p.ID, p.Version, string(manifest), reviewed, s.Now().UTC().Format(timestampLayout))
	if err != nil {
		return Summary{}, fmt.Errorf("cannot import package: %w", err)
	}
	var installedHash string
	if err = s.DB.QueryRowContext(ctx, "SELECT content_hash,reviewed FROM learning_packages WHERE package_id=? AND version=?", p.ID, p.Version).Scan(&installedHash, &reviewed); err != nil {
		return Summary{}, err
	}
	if installedHash != p.ContentHash {
		return Summary{}, ErrVersionConflict
	}
	return Summary{Hash: p.ContentHash, ID: p.ID, Version: p.Version, Title: p.Title, Reviewed: reviewed}, nil
}
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT content_hash,manifest,reviewed,EXISTS(SELECT 1 FROM learning_packages newer WHERE newer.package_id=p.package_id AND newer.imported_at>p.imported_at) FROM learning_packages p ORDER BY imported_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Summary{}
	for rows.Next() {
		var p Package
		var m string
		var r Summary
		if err = rows.Scan(&r.Hash, &m, &r.Reviewed, &r.Stale); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(m), &p); err != nil {
			return nil, err
		}
		r.ID = p.ID
		r.Version = p.Version
		r.Title = p.Title
		result = append(result, r)
	}
	return result, rows.Err()
}
func (s *Service) Get(ctx context.Context, hash string) (Package, bool, error) {
	var p Package
	var m string
	var reviewed bool
	err := s.DB.QueryRowContext(ctx, "SELECT manifest,reviewed FROM learning_packages WHERE content_hash=?", hash).Scan(&m, &reviewed)
	if err != nil {
		return p, false, err
	}
	err = json.Unmarshal([]byte(m), &p)
	return p, reviewed, err
}
func (s *Service) Review(ctx context.Context, hash, reviewer string) error {
	if strings.TrimSpace(reviewer) == "" || len(reviewer) > 120 {
		return fmt.Errorf("a human reviewer name is required")
	}
	p, _, err := s.Get(ctx, hash)
	if err != nil {
		return err
	}
	for _, q := range p.Questions {
		if q.Kind == "self_check" {
			return fmt.Errorf("self-check drafts cannot be marked as verified")
		}
		g, err := s.Grade(ctx, q, q.Solution)
		if err != nil {
			return err
		}
		if !g.Correct || g.Status != "verified" {
			return fmt.Errorf("reference validation failed: %s", q.ID)
		}
	}
	_, err = s.DB.ExecContext(ctx, "UPDATE learning_packages SET reviewed=1,reviewed_by=?,reviewed_at=? WHERE content_hash=?", reviewer, s.Now().UTC().Format(timestampLayout), hash)
	return err
}
func (s *Service) Assessment(ctx context.Context, id string) (Assessment, error) {
	var a Assessment
	var items string
	err := s.DB.QueryRowContext(ctx, `SELECT id,content_hash,phase,status,item_ids,created_at,COALESCE(completed_at,''),COALESCE(due_at,'') FROM package_assessments WHERE id=?`, id).Scan(&a.ID, &a.Hash, &a.Phase, &a.Status, &items, &a.CreatedAt, &a.CompletedAt, &a.DueAt)
	if err != nil {
		return a, err
	}
	if err = json.Unmarshal([]byte(items), &a.ItemIDs); err != nil {
		return a, err
	}
	a.Responses = []Response{}
	rows, err := s.DB.QueryContext(ctx, `SELECT question_id,response,correct,hint_used,grading_status,grader_version,feedback,duration_ms,created_at FROM package_responses WHERE assessment_id=? ORDER BY created_at,question_id`, id)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Response
		if err = rows.Scan(&r.QuestionID, &r.Answer, &r.Correct, &r.HintUsed, &r.Status, &r.GraderVersion, &r.Feedback, &r.DurationMS, &r.CreatedAt); err != nil {
			return a, err
		}
		a.Responses = append(a.Responses, r)
	}
	return a, rows.Err()
}
func (s *Service) Progress(ctx context.Context, hash string) (Progress, error) {
	p, reviewed, err := s.Get(ctx, hash)
	if err != nil {
		return Progress{}, err
	}
	result := Progress{Hash: hash, Reviewed: reviewed, Skills: []SkillResult{}, Assessments: []Assessment{}}
	if err = s.DB.QueryRowContext(ctx, `SELECT reviewed_by,reviewed_at,EXISTS(SELECT 1 FROM learning_packages n WHERE n.package_id=p.package_id AND n.imported_at>p.imported_at) FROM learning_packages p WHERE content_hash=?`, hash).Scan(&result.ReviewedBy, &result.ReviewedAt, &result.Stale); err != nil {
		return result, err
	}
	result.ReadSkillIDs = []string{}
	readRows, err := s.DB.QueryContext(ctx, "SELECT skill_id FROM package_reading WHERE content_hash=? ORDER BY skill_id", hash)
	if err != nil {
		return result, err
	}
	for readRows.Next() {
		var id string
		if err = readRows.Scan(&id); err != nil {
			readRows.Close()
			return result, err
		}
		result.ReadSkillIDs = append(result.ReadSkillIDs, id)
	}
	err = readRows.Err()
	readRows.Close()
	if err != nil {
		return result, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id FROM package_assessments WHERE content_hash=? ORDER BY created_at", hash)
	if err != nil {
		return result, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return result, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		a, err := s.Assessment(ctx, id)
		if err != nil {
			return result, err
		}
		result.Assessments = append(result.Assessments, a)
	}
	for _, skill := range p.Skills {
		r := SkillResult{ID: skill.ID, Title: skill.Title, Status: "untested", NeedsPractice: true}
		type phaseEvidence struct {
			expected    int
			answered    int
			verified    int
			independent int
			assisted    bool
		}
		evidence := map[string]*phaseEvidence{}
		for _, q := range p.Questions {
			if q.SkillID == skill.ID {
				if evidence[q.Phase] == nil {
					evidence[q.Phase] = &phaseEvidence{}
				}
				evidence[q.Phase].expected++
			}
		}
		for _, a := range result.Assessments {
			for _, response := range a.Responses {
				for _, q := range p.Questions {
					if q.ID != response.QuestionID || q.SkillID != skill.ID || q.Phase != a.Phase {
						continue
					}
					phase := evidence[a.Phase]
					phase.answered++
					if q.Kind != "self_check" && response.GraderVersion != GraderVersion {
						result.Stale = true
						continue
					}
					if response.Correct && response.Status == "verified" {
						phase.verified++
						if response.HintUsed {
							phase.assisted = true
						} else {
							phase.independent++
						}
					}
				}
			}
		}
		// Later-stage evidence supersedes earlier success for this skill, even
		// when it is a failure or no longer verifiable. Fixed phase order also
		// avoids relying on distinct timestamps for assessments created together.
		for _, phase := range []string{"pretest", "practice", "posttest", "review_7d"} {
			current := evidence[phase]
			if current == nil || current.answered == 0 {
				continue
			}
			r.Status = "needs_practice"
			if current.answered != current.expected || current.verified != current.expected {
				r.NeedsPractice = true
				continue
			}
			if phase == "pretest" {
				if reviewed && current.independent >= 2 && !current.assisted {
					r.NeedsPractice = false
					r.Status = "pretest_passed"
				}
				continue
			}
			prefix := phase
			if phase == "review_7d" {
				prefix = "review"
			}
			r.Status = prefix + "_passed"
			if current.assisted {
				r.Status = prefix + "_assisted"
				r.NeedsPractice = true
			}
		}
		result.Skills = append(result.Skills, r)
	}
	// A demonstrated downstream skill cannot skip an untested prerequisite.
	for pass := 0; pass < len(p.Skills); pass++ {
		for i, skill := range p.Skills {
			for _, dependency := range skill.Prerequisites {
				for _, r := range result.Skills {
					if r.ID == dependency && r.NeedsPractice {
						result.Skills[i].NeedsPractice = true
					}
				}
			}
		}
	}
	return result, nil
}
func (s *Service) Start(ctx context.Context, hash, phase string) (Assessment, error) {
	if phase != "pretest" && phase != "practice" && phase != "posttest" && phase != "review_7d" {
		return Assessment{}, fmt.Errorf("invalid assessment phase")
	}
	var existing string
	err := s.DB.QueryRowContext(ctx, "SELECT id FROM package_assessments WHERE content_hash=? AND phase=?", hash, phase).Scan(&existing)
	if err == nil {
		return s.Assessment(ctx, existing)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Assessment{}, err
	}
	p, _, err := s.Get(ctx, hash)
	if err != nil {
		return Assessment{}, err
	}
	progress, err := s.Progress(ctx, hash)
	if err != nil {
		return Assessment{}, err
	}
	completed := map[string]Assessment{}
	for _, a := range progress.Assessments {
		if a.Status == "completed" {
			completed[a.Phase] = a
		}
	}
	if phase != "pretest" && completed["pretest"].ID == "" {
		return Assessment{}, fmt.Errorf("complete the pretest first")
	}
	if phase == "posttest" && completed["practice"].ID == "" {
		return Assessment{}, fmt.Errorf("complete the practice first")
	}
	if phase == "review_7d" {
		post := completed["posttest"]
		due, err := time.Parse(time.RFC3339Nano, post.DueAt)
		if err != nil || s.Now().Before(due) {
			return Assessment{}, fmt.Errorf("seven-day review is not due")
		}
	}
	items := []string{}
	skip := map[string]bool{}
	for _, r := range progress.Skills {
		skip[r.ID] = !r.NeedsPractice
	}
	for _, q := range p.Questions {
		if q.Phase != phase {
			continue
		}
		if phase == "practice" && skip[q.SkillID] {
			continue
		}
		items = append(items, q.ID)
	}
	now := s.Now().UTC().Format(timestampLayout)
	status := "active"
	var ended any
	if len(items) == 0 {
		status = "completed"
		ended = now
	}
	data, _ := json.Marshal(items)
	id := newID()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO package_assessments(id,content_hash,phase,status,item_ids,created_at,completed_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(content_hash,phase) DO NOTHING`, id, hash, phase, status, string(data), now, ended)
	if err != nil {
		return Assessment{}, err
	}
	if err = s.DB.QueryRowContext(ctx, "SELECT id FROM package_assessments WHERE content_hash=? AND phase=?", hash, phase).Scan(&id); err != nil {
		return Assessment{}, err
	}
	return s.Assessment(ctx, id)
}

func contains(ids []string, id string) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}
func (s *Service) Hint(ctx context.Context, assessmentID, questionID string) (string, error) {
	a, err := s.Assessment(ctx, assessmentID)
	if err != nil {
		return "", err
	}
	if a.Status != "active" || !contains(a.ItemIDs, questionID) {
		return "", fmt.Errorf("question is not active")
	}
	for _, r := range a.Responses {
		if r.QuestionID == questionID {
			return "", fmt.Errorf("question already submitted")
		}
	}
	p, _, err := s.Get(ctx, a.Hash)
	if err != nil {
		return "", err
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO package_hints(assessment_id,question_id) VALUES(?,?) ON CONFLICT DO NOTHING", assessmentID, questionID)
	if err != nil {
		return "", err
	}
	for _, q := range p.Questions {
		if q.ID == questionID {
			return q.Hint, nil
		}
	}
	return "", fmt.Errorf("question missing")
}
func (s *Service) Submit(ctx context.Context, id, questionID, answer string, duration int64) (Assessment, error) {
	if len(answer) > 8192 || duration < 0 || duration > 86400000 {
		return Assessment{}, fmt.Errorf("invalid answer or duration")
	}
	a, err := s.Assessment(ctx, id)
	if err != nil {
		return a, err
	}
	for _, r := range a.Responses {
		if r.QuestionID == questionID {
			return a, nil
		}
	}
	if a.Status != "active" || !contains(a.ItemIDs, questionID) {
		return a, fmt.Errorf("question is not active")
	}
	p, _, err := s.Get(ctx, a.Hash)
	if err != nil {
		return a, err
	}
	var q Question
	for _, item := range p.Questions {
		if item.ID == questionID {
			q = item
		}
	}
	grade := Grade{Status: "unverified", Feedback: "已保存自检回答；需要独立审核，不用于自动跳过。", GraderVersion: "self-check-v1"}
	if q.Kind != "self_check" {
		grade, err = s.Grade(ctx, q, answer)
		if err != nil {
			return a, err
		}
		if grade.Status != "verified" {
			return a, fmt.Errorf("grading unavailable: %s", grade.Feedback)
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	var hint bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM package_hints WHERE assessment_id=? AND question_id=?)", id, questionID).Scan(&hint)
	if err != nil {
		return a, err
	}
	now := s.Now().UTC()
	stamp := now.Format(timestampLayout)
	_, err = tx.ExecContext(ctx, `INSERT INTO package_responses(assessment_id,question_id,response,correct,hint_used,grading_status,grader_version,feedback,duration_ms,created_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, id, questionID, answer, grade.Correct, hint, grade.Status, grade.GraderVersion, grade.Feedback, duration, stamp)
	if err != nil {
		return a, err
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM package_responses WHERE assessment_id=?", id).Scan(&count); err != nil {
		return a, err
	}
	if count == len(a.ItemIDs) {
		var due any
		if a.Phase == "posttest" {
			due = now.Add(7 * 24 * time.Hour).Format(timestampLayout)
		}
		_, err = tx.ExecContext(ctx, "UPDATE package_assessments SET status='completed',completed_at=?,due_at=? WHERE id=? AND status='active'", stamp, due, id)
		if err != nil {
			return a, err
		}
	}
	if err = tx.Commit(); err != nil {
		return a, err
	}
	return s.Assessment(ctx, id)
}
func (s *Service) Due(ctx context.Context) ([]Assessment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM package_assessments p WHERE phase='posttest' AND status='completed' AND due_at<=? AND NOT EXISTS(SELECT 1 FROM package_assessments r WHERE r.content_hash=p.content_hash AND r.phase='review_7d' AND r.status='completed')`, s.Now().UTC().Format(timestampLayout))
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := []Assessment{}
	for _, id := range ids {
		a, err := s.Assessment(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, nil
}

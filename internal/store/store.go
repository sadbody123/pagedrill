package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/sadbody123/pagedrill/internal/domain"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := ensureParent(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		"PRAGMA foreign_keys=ON",
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA cache_size=-65536",
		"PRAGMA mmap_size=268435456",
		"PRAGMA temp_store=MEMORY",
	} {
		if _, err = db.Exec(statement); err != nil {
			db.Close()
			return nil, err
		}
	}
	goose.SetBaseFS(migrations)
	if err = goose.SetDialect("sqlite3"); err != nil {
		db.Close()
		return nil, err
	}
	if err = goose.Up(db, "migrations"); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return &Store{db: db}, nil
}

func ensureParent(path string) error {
	return mkdirAll(filepath.Dir(path))
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Snapshot(ctx context.Context, destination string) error {
	if _, err := s.db.ExecContext(ctx, "PRAGMA wal_checkpoint(FULL)"); err != nil {
		return err
	}
	escaped := strings.ReplaceAll(destination, "'", "''")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return fmt.Errorf("snapshot database: %w", err)
	}
	return nil
}

func (s *Store) RecoverJobs(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE jobs
		SET status='queued', stage='recovered', updated_at=?
		WHERE status='running'`, time.Now().UTC())
	return err
}

func NewID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	hexValue := hex.EncodeToString(bytes)
	return strings.Join([]string{hexValue[:8], hexValue[8:12], hexValue[12:16], hexValue[16:20], hexValue[20:]}, "-")
}

func (s *Store) ListLibraries(ctx context.Context) ([]domain.Library, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, l.name, l.description, l.origin, l.language,
		       l.cloud_processing_allowed, l.status, l.created_at,
		       COUNT(DISTINCT d.id), COUNT(DISTINCT u.id)
		FROM libraries l
		LEFT JOIN documents d ON d.library_id=l.id
		LEFT JOIN content_units u ON u.library_id=l.id
		GROUP BY l.id ORDER BY l.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Library, 0)
	for rows.Next() {
		var item domain.Library
		var cloud int
		var created any
		if err = rows.Scan(&item.ID, &item.Name, &item.Description, &item.Origin, &item.Language,
			&cloud, &item.Status, &created, &item.DocumentCount, &item.UnitCount); err != nil {
			return nil, err
		}
		parsed, parseErr := parseTime(created)
		item.CreatedAt = parsed.Format(time.RFC3339Nano)
		err = parseErr
		if err != nil {
			return nil, err
		}
		item.CloudProcessingAllowed = cloud == 1
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) CreateLibrary(ctx context.Context, input domain.CreateLibraryInput) (domain.Library, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return domain.Library{}, domain.NewError("INVALID_LIBRARY", "资料库名称不能为空", true, "输入资料库名称")
	}
	if input.Language != "en" {
		input.Language = "zh"
	}
	now := time.Now().UTC()
	item := domain.Library{
		ID:                     NewID(),
		Name:                   input.Name,
		Description:            strings.TrimSpace(input.Description),
		Origin:                 "local",
		Language:               input.Language,
		CloudProcessingAllowed: input.CloudProcessingAllowed,
		Status:                 "ready",
		CreatedAt:              now.Format(time.RFC3339Nano),
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO libraries
		(id,name,description,origin,language,cloud_processing_allowed,status,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, item.ID, item.Name, item.Description, item.Origin, item.Language,
		boolInt(item.CloudProcessingAllowed), item.Status, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.Library{}, domain.NewError("LIBRARY_EXISTS", "已有同名资料库", true, "换一个名称")
		}
		return domain.Library{}, err
	}
	return item, nil
}

func (s *Store) UpsertCatalogLibrary(ctx context.Context, id, name, description, language string) (domain.Library, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(name) == "" {
		return domain.Library{}, domain.NewError("INVALID_CATALOG_LIBRARY", "开放目录缺少课程标识或名称", false, "检查目录清单")
	}
	if language != "en" {
		language = "zh"
	}
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO libraries(id,name,description,origin,language,cloud_processing_allowed,catalog_id,status,created_at,updated_at) VALUES(?,?,?,?,?,0,?,'ready',?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,description=excluded.description,language=excluded.language,catalog_id=excluded.catalog_id,status='ready',updated_at=excluded.updated_at`, id, name, description, "catalog", language, id, now, now)
	if err != nil {
		return domain.Library{}, err
	}
	return s.GetLibrary(ctx, id)
}

func (s *Store) GetLibrary(ctx context.Context, id string) (domain.Library, error) {
	var item domain.Library
	var cloud int
	var created any
	err := s.db.QueryRowContext(ctx, `SELECT id,name,description,origin,language,cloud_processing_allowed,status,created_at FROM libraries WHERE id=?`, id).Scan(&item.ID, &item.Name, &item.Description, &item.Origin, &item.Language, &cloud, &item.Status, &created)
	if err != nil {
		return item, err
	}
	item.CloudProcessingAllowed = cloud == 1
	parsed, parseErr := parseTime(created)
	item.CreatedAt = parsed.Format(time.RFC3339Nano)
	err = parseErr
	return item, err
}

func (s *Store) SetLibraryCloudProcessing(ctx context.Context, id string, allowed bool) (domain.Library, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE libraries SET cloud_processing_allowed=?,updated_at=? WHERE id=?`, boolInt(allowed), time.Now().UTC(), id)
	if err != nil {
		return domain.Library{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return domain.Library{}, err
	}
	if count == 0 {
		return domain.Library{}, domain.NewError("LIBRARY_NOT_FOUND", "资料库不存在", true, "重新选择资料库")
	}
	return s.GetLibrary(ctx, id)
}

func (s *Store) CreateJob(ctx context.Context, kind string, payload any) (domain.Job, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return domain.Job{}, err
	}
	now := time.Now().UTC()
	job := domain.Job{ID: NewID(), Kind: kind, Status: "queued", Stage: "queued", Payload: map[string]any{}, CreatedAt: now.Format(time.RFC3339Nano), UpdatedAt: now.Format(time.RFC3339Nano)}
	_ = json.Unmarshal(encoded, &job.Payload)
	_, err = s.db.ExecContext(ctx, `INSERT INTO jobs(id,kind,status,stage,progress,payload,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		job.ID, job.Kind, job.Status, job.Stage, 0, string(encoded), now, now)
	return job, err
}

func (s *Store) ListActiveJobs(ctx context.Context) ([]domain.Job, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,status,stage,progress,payload,error,created_at,updated_at FROM jobs WHERE status IN ('queued','running') ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Job
	for rows.Next() {
		job, scanErr := scanJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (s *Store) ListRecentJobs(ctx context.Context, limit int) ([]domain.Job, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,status,stage,progress,payload,error,created_at,updated_at FROM jobs ORDER BY CASE WHEN status IN ('queued','running') THEN 0 ELSE 1 END,updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Job, 0, limit)
	for rows.Next() {
		job, scanErr := scanJob(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (s *Store) ClaimNextJob(ctx context.Context) (domain.Job, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Job{}, false, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id,kind,status,stage,progress,payload,error,created_at,updated_at FROM jobs WHERE status='queued' ORDER BY created_at LIMIT 1`)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, false, nil
	}
	if err != nil {
		return domain.Job{}, false, err
	}
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE jobs SET status='running',stage='starting',attempts=attempts+1,updated_at=? WHERE id=? AND status='queued'`, now, job.ID)
	if err != nil {
		return domain.Job{}, false, err
	}
	count, _ := result.RowsAffected()
	if count != 1 {
		return domain.Job{}, false, nil
	}
	if err = tx.Commit(); err != nil {
		return domain.Job{}, false, err
	}
	job.Status, job.Stage, job.UpdatedAt = "running", "starting", now.Format(time.RFC3339Nano)
	return job, true, nil
}

func (s *Store) UpdateJob(ctx context.Context, id, status, stage string, progress int, result any, appErr *domain.AppError) error {
	resultJSON := "{}"
	if result != nil {
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		resultJSON = string(encoded)
	}
	var errorJSON any
	if appErr != nil {
		encoded, _ := json.Marshal(appErr)
		errorJSON = string(encoded)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE jobs SET status=?,stage=?,progress=?,result=?,error=?,updated_at=? WHERE id=? AND status<>'cancelled'`,
		status, stage, progress, resultJSON, errorJSON, time.Now().UTC(), id)
	return err
}

func (s *Store) JobStatus(ctx context.Context, id string) (string, error) {
	var status string
	err := s.db.QueryRowContext(ctx, `SELECT status FROM jobs WHERE id=?`, id).Scan(&status)
	return status, err
}

func (s *Store) CancelJob(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET status='cancelled',stage='cancelled',updated_at=? WHERE id=? AND status IN ('queued','running')`, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return domain.NewError("JOB_NOT_CANCELLABLE", "任务不存在或已经结束", false, "")
	}
	return nil
}

func (s *Store) RetryJob(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET status='queued',stage='queued',error=NULL,result='{}',updated_at=? WHERE id=? AND (status='blocked' OR (status='failed' AND json_extract(error,'$.recoverable')=1))`, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return domain.NewError("JOB_NOT_RETRYABLE", "任务不存在、仍在运行或已经完成", false, "")
	}
	return nil
}

func (s *Store) Meta(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_meta WHERE key=?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO app_meta(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, value, time.Now().UTC())
	return err
}

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (domain.Job, error) {
	var job domain.Job
	var payload string
	var errorJSON sql.NullString
	var created, updated any
	err := row.Scan(&job.ID, &job.Kind, &job.Status, &job.Stage, &job.Progress, &payload, &errorJSON, &created, &updated)
	if err != nil {
		return domain.Job{}, err
	}
	parsedCreated, parseErr := parseTime(created)
	job.CreatedAt = parsedCreated.Format(time.RFC3339Nano)
	err = parseErr
	if err != nil {
		return domain.Job{}, err
	}
	parsedUpdated, parseErr := parseTime(updated)
	job.UpdatedAt = parsedUpdated.Format(time.RFC3339Nano)
	err = parseErr
	if err != nil {
		return domain.Job{}, err
	}
	_ = json.Unmarshal([]byte(payload), &job.Payload)
	if errorJSON.Valid {
		var appErr domain.AppError
		if json.Unmarshal([]byte(errorJSON.String), &appErr) == nil {
			job.Error = &appErr
		}
	}
	return job, nil
}

func parseTime(value any) (time.Time, error) {
	if typed, ok := value.(time.Time); ok {
		return typed, nil
	}
	text := fmt.Sprint(value)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid database timestamp %q", text)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

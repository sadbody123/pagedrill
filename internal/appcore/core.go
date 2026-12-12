package appcore

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sadbody123/pagedrill/internal/backup"
	"github.com/sadbody123/pagedrill/internal/catalog"
	"github.com/sadbody123/pagedrill/internal/content"
	"github.com/sadbody123/pagedrill/internal/credentials"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/jobs"
	"github.com/sadbody123/pagedrill/internal/legacy"
	applog "github.com/sadbody123/pagedrill/internal/logging"
	"github.com/sadbody123/pagedrill/internal/model"
	"github.com/sadbody123/pagedrill/internal/retrieval"
	"github.com/sadbody123/pagedrill/internal/store"
	"github.com/sadbody123/pagedrill/internal/updatecheck"
	"github.com/sadbody123/pagedrill/internal/workflow"
)

var Version = "1.0.0-beta.1"

type Options struct {
	DataDir   string
	LegacyDir string
	// Credentials allows an embedding host to supply its own secret store.
	// Nil uses the platform credential store as before.
	Credentials credentials.Store
}

type Core struct {
	dataDir   string
	store     *store.Store
	jobs      *jobs.Manager
	importer  *content.Importer
	retriever *retrieval.Retriever
	secrets   credentials.Store
	logger    *slog.Logger
	logCloser io.Closer
	stop      sync.Once
}

func New(options Options) (*Core, error) {
	dataDir := options.DataDir
	if dataDir == "" {
		dataDir = strings.TrimSpace(os.Getenv("COURSE_GENERATOR_DATA_DIR"))
	}
	if dataDir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		// Keep existing databases, backups, and credentials available after the rename.
		dataDir = filepath.Join(base, "Course Generator")
	}
	if _, err := backup.ApplyPendingRestore(dataDir); err != nil {
		return nil, fmt.Errorf("apply pending backup: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "sources"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "artifacts"), 0o700); err != nil {
		return nil, err
	}
	logger, logCloser, err := applog.Open(dataDir)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(logger)
	database, err := store.Open(filepath.Join(dataDir, "course-generator.db"))
	if err != nil {
		logCloser.Close()
		return nil, err
	}
	if err = database.RecoverJobs(context.Background()); err != nil {
		database.Close()
		return nil, err
	}
	legacyDir := options.LegacyDir
	if legacyDir == "" {
		legacyDir = strings.TrimSpace(os.Getenv("COURSE_GENERATOR_LEGACY_DIR"))
	}
	if legacyDir == "" {
		if workingDir, workingErr := os.Getwd(); workingErr == nil {
			legacyDir = filepath.Join(workingDir, "data")
		}
	}
	migrationStatus, _ := database.Meta(context.Background(), "legacy_migration")
	if migrationStatus != "completed" && filepath.Clean(legacyDir) != filepath.Clean(dataDir) {
		if _, migrationErr := legacy.Migrate(context.Background(), database, legacyDir, dataDir); migrationErr != nil {
			database.Close()
			return nil, fmt.Errorf("migrate legacy data: %w", migrationErr)
		}
	}
	manager := jobs.New(database)
	secrets := options.Credentials
	if secrets == nil {
		secrets = credentials.New()
	}
	core := &Core{dataDir: dataDir, store: database, jobs: manager, importer: content.NewImporter(dataDir, database), retriever: retrieval.New(database, nil), secrets: secrets, logger: logger, logCloser: logCloser}
	settings, settingsErr := core.GetSettings(context.Background())
	if settingsErr == nil {
		core.importer.SetOCRExecutable(settings.OCRExecutable)
		core.configureEmbedding(settings)
	}
	logger.Info("application initialized", "version", Version, "data_dir", dataDir)
	core.registerJobs()
	if settingsErr == nil {
		if queueErr := core.queueEmbeddingReindex(context.Background(), settings); queueErr != nil {
			logger.Warn("embedding reindex queue failed", "error", queueErr)
		}
	}
	return core, nil
}

func (c *Core) Start(ctx context.Context) { c.jobs.Start(ctx) }
func (c *Core) Stop()                     { c.stop.Do(c.jobs.Stop) }
func (c *Core) Close() error {
	c.Stop()
	err := c.store.Close()
	if c.logCloser != nil {
		_ = c.logCloser.Close()
	}
	return err
}
func (c *Core) SetEventSink(sink jobs.EventSink) { c.jobs.SetEventSink(sink) }
func (c *Core) DataDir() string                  { return c.dataDir }
func (c *Core) Database() *sql.DB                { return c.store.DB() }
func (c *Core) DatabaseStore() *store.Store      { return c.store }

func (c *Core) CheckForUpdates(ctx context.Context) (domain.UpdateInfo, error) {
	result, err := (updatecheck.Checker{}).Check(ctx, Version)
	if err != nil {
		c.logger.Warn("release check failed", "error", err)
		return domain.UpdateInfo{}, domain.NewError("UPDATE_CHECK_FAILED", "无法检查新版本", true, "检查网络后重试")
	}
	return result, nil
}

func (c *Core) Bootstrap(ctx context.Context) (domain.BootstrapState, error) {
	libraries, err := c.store.ListLibraries(ctx)
	if err != nil {
		return domain.BootstrapState{}, err
	}
	activeJobs, err := c.store.ListActiveJobs(ctx)
	if err != nil {
		return domain.BootstrapState{}, err
	}
	recentJobs, err := c.store.ListRecentJobs(ctx, 20)
	if err != nil {
		return domain.BootstrapState{}, err
	}
	settings, _ := c.GetSettings(ctx)
	modelReady := settings.ModelProvider == "ollama" && settings.ChatModel != ""
	if settings.ModelProvider == "openai-compatible" && settings.ChatModel != "" {
		key, _ := c.secrets.Get("model-api-key")
		modelReady = key != ""
	}
	migrationStatus, _ := c.store.Meta(ctx, "legacy_migration")
	if migrationStatus == "" {
		migrationStatus = "not_checked"
	}
	learningMap, err := c.GetLearningMap(ctx)
	if err != nil {
		return domain.BootstrapState{}, err
	}
	return domain.BootstrapState{
		AppName: "PageDrill", Version: Version, DataDirectory: c.dataDir,
		ModelReady: modelReady, ModelLabel: modelLabel(settings), Libraries: libraries,
		ActiveJobs: activeJobs, RecentJobs: recentJobs, Migration: domain.Migration{Status: migrationStatus},
		LearningMap: learningMap,
	}, nil
}

func (c *Core) ListLibraries(ctx context.Context) ([]domain.Library, error) {
	return c.store.ListLibraries(ctx)
}
func (c *Core) CreateLibrary(ctx context.Context, input domain.CreateLibraryInput) (domain.Library, error) {
	return c.store.CreateLibrary(ctx, input)
}

func (c *Core) SetLibraryCloudProcessing(ctx context.Context, id string, allowed bool) (domain.Library, error) {
	library, err := c.store.SetLibraryCloudProcessing(ctx, id, allowed)
	if err != nil || !allowed {
		return library, err
	}
	settings, err := c.GetSettings(ctx)
	if err != nil {
		return domain.Library{}, err
	}
	if err = c.queueEmbeddingReindex(ctx, settings); err != nil {
		return domain.Library{}, err
	}
	return library, nil
}

func (c *Core) ImportSources(ctx context.Context, input domain.ImportSourcesInput) (domain.JobRef, error) {
	if input.LibraryID == "" || len(input.Paths) == 0 {
		return domain.JobRef{}, domain.NewError("INVALID_IMPORT", "请选择资料库和至少一个文件", true, "选择本地资料")
	}
	job, err := c.store.CreateJob(ctx, "import_sources", input)
	if err != nil {
		return domain.JobRef{}, err
	}
	c.jobs.Notify()
	return domain.JobRef{ID: job.ID, Status: job.Status}, nil
}

func (c *Core) QueueDiscovery(ctx context.Context, input domain.DiscoveryInput) (domain.JobRef, error) {
	if strings.TrimSpace(input.Goal) == "" || input.LibraryID == "" {
		return domain.JobRef{}, domain.NewError("INVALID_DISCOVERY", "请输入学习目标并选择资料库", true, "完善探索目标")
	}
	return c.queueJob(ctx, "start_discovery", input)
}

func (c *Core) QueueDiagnostic(ctx context.Context, input domain.StartDiagnosticInput) (domain.JobRef, error) {
	if input.SessionID == "" || input.TitleID == "" {
		return domain.JobRef{}, domain.NewError("INVALID_DIAGNOSTIC", "探索会话和标题不能为空", true, "重新选择标题")
	}
	return c.queueJob(ctx, "start_diagnostic", input)
}

func (c *Core) QueueCourse(ctx context.Context, input domain.GenerateCourseInput) (domain.JobRef, error) {
	if input.SessionID == "" || input.DiagnosticID == "" {
		return domain.JobRef{}, domain.NewError("INVALID_COURSE_REQUEST", "探索会话和前测不能为空", true, "完成前测后再生成课程")
	}
	return c.queueJob(ctx, "generate_course", input)
}

func (c *Core) QueuePractice(ctx context.Context, input domain.StartPracticeInput) (domain.JobRef, error) {
	if input.CourseID == "" || input.PageID == "" {
		return domain.JobRef{}, domain.NewError("INVALID_PRACTICE", "课程和学习页不能为空", true, "返回当前学习页")
	}
	return c.queueJob(ctx, "start_practice", input)
}

func (c *Core) queueJob(ctx context.Context, kind string, payload any) (domain.JobRef, error) {
	job, err := c.store.CreateJob(ctx, kind, payload)
	if err != nil {
		return domain.JobRef{}, err
	}
	c.jobs.Notify()
	return domain.JobRef{ID: job.ID, Status: job.Status}, nil
}

func (c *Core) ImportSourcesSync(ctx context.Context, input domain.ImportSourcesInput) (content.ImportResult, error) {
	result, appErr := c.importer.Import(ctx, input, func(string, int) {})
	if appErr != nil {
		return result, appErr
	}
	return result, nil
}

func (c *Core) SyncCatalog(ctx context.Context, input domain.CatalogSyncInput) (domain.JobRef, error) {
	if strings.TrimSpace(input.ManifestURL) == "" || strings.TrimSpace(input.PublicKey) == "" {
		return domain.JobRef{}, domain.NewError("INVALID_CATALOG_CONFIG", "开放目录地址和 Ed25519 公钥不能为空", true, "在设置中填写目录地址与公钥")
	}
	job, err := c.store.CreateJob(ctx, "catalog_sync", input)
	if err != nil {
		return domain.JobRef{}, err
	}
	c.jobs.Notify()
	return domain.JobRef{ID: job.ID, Status: job.Status}, nil
}

func (c *Core) StartDiscovery(ctx context.Context, input domain.DiscoveryInput) (domain.DiscoverySession, error) {
	return c.startDiscovery(ctx, input, "")
}

func (c *Core) startDiscovery(ctx context.Context, input domain.DiscoveryInput, sessionID string) (domain.DiscoverySession, error) {
	input.Goal = strings.TrimSpace(input.Goal)
	if input.Goal == "" || input.LibraryID == "" {
		return domain.DiscoverySession{}, domain.NewError("INVALID_DISCOVERY", "请输入学习目标并选择资料库", true, "完善探索目标")
	}
	if sessionID != "" {
		if existing, found, err := c.discoverySession(ctx, sessionID); err != nil {
			return domain.DiscoverySession{}, err
		} else if found {
			return existing, nil
		}
	}
	if input.Duration <= 0 {
		input.Duration = 45
	}
	evidence, err := c.retriever.Retrieve(ctx, input.LibraryID, input.Goal, 20, 4)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	if !evidence.Coverage.Supported {
		return domain.DiscoverySession{}, domain.NewError("INSUFFICIENT_EVIDENCE", "资料不足以支撑这个学习目标", true, "补充资料或缩小学习目标")
	}
	settings, err := c.GetSettings(ctx)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	if settings.ModelProvider == "" || settings.ChatModel == "" {
		return domain.DiscoverySession{}, domain.NewError("MODEL_REQUIRED", "生成概念和课程前需要配置模型", true, "打开设置配置 Ollama 或云模型")
	}
	library, err := c.store.GetLibrary(ctx, input.LibraryID)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	if settings.ModelProvider == "openai-compatible" && !library.CloudProcessingAllowed {
		return domain.DiscoverySession{}, domain.NewError("CLOUD_PROCESSING_DISABLED", "此资料库未允许云端处理", true, "在资料库中明确开启云端处理")
	}
	apiKey := ""
	if settings.ModelProvider == "openai-compatible" {
		apiKey, _ = c.secrets.Get("model-api-key")
		if apiKey == "" {
			return domain.DiscoverySession{}, domain.NewError("API_KEY_REQUIRED", "云模型 API Key 尚未保存", true, "在设置中保存 API Key")
		}
	}
	client, err := chatModelClient(settings, apiKey)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	runner := workflow.New(client, c.store)
	conceptOutput, err := runner.Concepts(ctx, workflow.ConceptInput{Goal: input.Goal, Evidence: evidence.Evidence})
	if err != nil {
		return domain.DiscoverySession{}, domain.NewError("CONCEPT_GENERATION_FAILED", err.Error(), true, "检查模型后重试")
	}
	// Only evidence supplied to this generation can support its concepts. A unit
	// existing elsewhere in the database does not make an invented citation valid.
	evidenceIDs := make(map[string]struct{}, len(evidence.Evidence))
	for _, ref := range evidence.Evidence {
		evidenceIDs[ref.ContentUnitID] = struct{}{}
	}
	for _, generated := range conceptOutput.Concepts {
		if len(generated.EvidenceUnitIDs) == 0 {
			return domain.DiscoverySession{}, domain.NewError("INVALID_CONCEPT_EVIDENCE", "模型生成的概念缺少本次检索的来源，未保存学习草稿", true, "调整学习目标或模型后重新生成")
		}
		for _, unitID := range generated.EvidenceUnitIDs {
			if _, supported := evidenceIDs[unitID]; !supported {
				return domain.DiscoverySession{}, domain.NewError("INVALID_CONCEPT_EVIDENCE", "模型生成的概念引用了本次检索之外的来源，未保存学习草稿", true, "调整学习目标或模型后重新生成")
			}
		}
	}
	titleOutput, err := runner.Titles(ctx, workflow.TitleInput{Goal: input.Goal, Duration: input.Duration, Concepts: conceptOutput})
	if err != nil {
		return domain.DiscoverySession{}, domain.NewError("TITLE_GENERATION_FAILED", err.Error(), true, "检查模型后重试")
	}
	id := sessionID
	if id == "" {
		id = store.NewID()
	}
	now := nowUTC()
	tx, err := c.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO discovery_sessions(id,goal,library_id,language,duration_minutes,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, id, input.Goal, input.LibraryID, input.Language, input.Duration, "titles_ready", now, now)
	if err != nil {
		return domain.DiscoverySession{}, err
	}
	conceptIDs := map[string]string{}
	concepts := make([]domain.Concept, 0, len(conceptOutput.Concepts))
	conceptIndexes := map[string]int{}
	for index, generated := range conceptOutput.Concepts {
		normalized := normalizeConceptName(generated.Name)
		if normalized == "" {
			continue
		}
		conceptID := store.NewID()
		refs, _ := json.Marshal(generated.EvidenceUnitIDs)
		err = tx.QueryRowContext(ctx, `INSERT INTO concepts(id,library_id,name,normalized_name,description,evidence_refs,created_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(library_id,normalized_name) DO UPDATE SET name=excluded.name,description=excluded.description,evidence_refs=excluded.evidence_refs RETURNING id`, conceptID, input.LibraryID, strings.TrimSpace(generated.Name), normalized, generated.Description, string(refs), now).Scan(&conceptID)
		if err != nil {
			return domain.DiscoverySession{}, err
		}
		conceptIDs[normalized] = conceptID
		if _, exists := conceptIndexes[conceptID]; exists {
			continue
		}
		conceptIndexes[conceptID] = len(concepts)
		concepts = append(concepts, domain.Concept{ID: conceptID, Name: strings.TrimSpace(generated.Name), Description: generated.Description, EvidenceUnitIDs: generated.EvidenceUnitIDs, Probability: .2})
		if _, err = tx.ExecContext(ctx, `INSERT INTO discovery_concepts(session_id,concept_id,order_index) VALUES(?,?,?) ON CONFLICT(session_id,concept_id) DO UPDATE SET order_index=excluded.order_index`, id, conceptID, index); err != nil {
			return domain.DiscoverySession{}, err
		}
	}
	if len(concepts) == 0 {
		return domain.DiscoverySession{}, domain.NewError("EMPTY_CONCEPTS", "模型没有生成可用概念", true, "调整学习目标或模型后重试")
	}
	for _, generated := range conceptOutput.Concepts {
		targetID := conceptIDs[normalizeConceptName(generated.Name)]
		if targetID == "" {
			continue
		}
		for _, prerequisite := range generated.Prerequisites {
			fromID := conceptIDs[normalizeConceptName(prerequisite)]
			if fromID == "" || fromID == targetID {
				continue
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO concept_edges(id,from_concept_id,to_concept_id,relation,confidence,evidence_refs) VALUES(?,?,?,'prerequisite',1,'[]') ON CONFLICT(from_concept_id,to_concept_id,relation) DO UPDATE SET confidence=excluded.confidence`, store.NewID(), fromID, targetID); err != nil {
				return domain.DiscoverySession{}, err
			}
			conceptIndex := conceptIndexes[targetID]
			concepts[conceptIndex].Prerequisites = appendUnique(concepts[conceptIndex].Prerequisites, fromID)
		}
	}
	titles := make([]domain.TitleCandidate, 0, len(titleOutput.Titles))
	for _, generated := range titleOutput.Titles {
		titles = append(titles, domain.TitleCandidate{ID: store.NewID(), Title: generated.Title, Score: generated.Score, Reason: generated.Reason})
	}
	for index, title := range titles {
		_, err = tx.ExecContext(ctx, `INSERT INTO title_candidates(id,session_id,title,score,reason,order_index) VALUES(?,?,?,?,?,?)`, title.ID, id, title.Title, title.Score, title.Reason, index)
		if err != nil {
			return domain.DiscoverySession{}, err
		}
	}
	if len(titles) == 0 {
		return domain.DiscoverySession{}, domain.NewError("EMPTY_TITLES", "模型没有生成可用标题", true, "调整学习目标或模型后重试")
	}
	if err = tx.Commit(); err != nil {
		return domain.DiscoverySession{}, err
	}
	return domain.DiscoverySession{ID: id, Goal: input.Goal, LibraryID: input.LibraryID, Status: "titles_ready", Titles: titles, Concepts: concepts, CreatedAt: now.Format(time.RFC3339Nano)}, nil
}

func (c *Core) discoverySession(ctx context.Context, sessionID string) (domain.DiscoverySession, bool, error) {
	var session domain.DiscoverySession
	var created any
	err := c.store.DB().QueryRowContext(ctx, `SELECT id,goal,library_id,status,created_at FROM discovery_sessions WHERE id=?`, sessionID).Scan(&session.ID, &session.Goal, &session.LibraryID, &session.Status, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return session, false, nil
	}
	if err != nil {
		return session, false, err
	}
	parsedCreated, parseErr := parseServiceTime(created)
	session.CreatedAt = parsedCreated.Format(time.RFC3339Nano)
	err = parseErr
	if err != nil {
		return session, false, err
	}
	rows, err := c.store.DB().QueryContext(ctx, `SELECT id,title,score,reason FROM title_candidates WHERE session_id=? ORDER BY order_index`, sessionID)
	if err != nil {
		return session, false, err
	}
	for rows.Next() {
		var title domain.TitleCandidate
		if err = rows.Scan(&title.ID, &title.Title, &title.Score, &title.Reason); err != nil {
			rows.Close()
			return session, false, err
		}
		session.Titles = append(session.Titles, title)
	}
	if err = rows.Close(); err != nil {
		return session, false, err
	}
	conceptOutput, conceptMap, err := c.conceptWorkflowInput(ctx, sessionID)
	if err != nil {
		return session, false, err
	}
	byName := make(map[string]domain.Concept, len(conceptMap))
	for _, concept := range conceptMap {
		concept.State = domain.MasteryState(concept.Probability, concept.EvidenceCount, concept.Forced)
		byName[normalizeConceptName(concept.Name)] = concept
	}
	for _, generated := range conceptOutput.Concepts {
		if concept, ok := byName[normalizeConceptName(generated.Name)]; ok {
			session.Concepts = append(session.Concepts, concept)
		}
	}
	return session, true, nil
}

func (c *Core) GetLearningMap(ctx context.Context) (domain.LearningMap, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT c.id,c.name,c.description,c.evidence_refs,COALESCE(m.probability,0.2),COALESCE(m.evidence_count,0),COALESCE(m.forced,0) FROM concepts c LEFT JOIN mastery_states m ON m.concept_id=c.id ORDER BY c.created_at`)
	if err != nil {
		return domain.LearningMap{}, err
	}
	defer rows.Close()
	var concepts []domain.Concept
	for rows.Next() {
		var item domain.Concept
		var evidenceJSON string
		var forced int
		if err = rows.Scan(&item.ID, &item.Name, &item.Description, &evidenceJSON, &item.Probability, &item.EvidenceCount, &forced); err != nil {
			return domain.LearningMap{}, err
		}
		_ = json.Unmarshal([]byte(evidenceJSON), &item.EvidenceUnitIDs)
		item.Forced = forced == 1
		concepts = append(concepts, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return domain.LearningMap{}, err
	}
	if err = rows.Close(); err != nil {
		return domain.LearningMap{}, err
	}
	edgeRows, err := c.store.DB().QueryContext(ctx, `SELECT from_concept_id,to_concept_id FROM concept_edges WHERE relation='prerequisite' ORDER BY rowid`)
	if err != nil {
		return domain.LearningMap{}, err
	}
	defer edgeRows.Close()
	indexes := make(map[string]int, len(concepts))
	for index := range concepts {
		indexes[concepts[index].ID] = index
	}
	for edgeRows.Next() {
		var fromID, toID string
		if err = edgeRows.Scan(&fromID, &toID); err != nil {
			return domain.LearningMap{}, err
		}
		if index, ok := indexes[toID]; ok {
			concepts[index].Prerequisites = appendUnique(concepts[index].Prerequisites, fromID)
		}
	}
	if err = edgeRows.Err(); err != nil {
		return domain.LearningMap{}, err
	}
	return domain.BuildLearningMap(concepts), nil
}

func normalizeConceptName(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

func (c *Core) GetSettings(ctx context.Context) (domain.Settings, error) {
	raw, err := c.store.Meta(ctx, "settings")
	if err != nil {
		return domain.Settings{}, err
	}
	settings := domain.Settings{Language: "zh", OllamaURL: "http://127.0.0.1:11434"}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &settings)
	}
	return settings, nil
}

func (c *Core) SaveSettings(ctx context.Context, input domain.Settings) error {
	// Reject invalid generation options before changing settings, cancelling
	// reindex jobs or touching importer/retriever configuration.
	if _, err := chatModelClient(input, ""); err != nil {
		return err
	}
	previous, _ := c.GetSettings(ctx)
	embeddingChanged := embeddingFingerprint(previous) != embeddingFingerprint(input)
	if embeddingChanged {
		if err := c.cancelEmbeddingJobs(ctx); err != nil {
			return err
		}
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return err
	}
	if err = c.store.SetMeta(ctx, "settings", string(encoded)); err != nil {
		return err
	}
	c.importer.SetOCRExecutable(input.OCRExecutable)
	c.configureEmbedding(input)
	if embeddingChanged {
		if _, err = c.store.DB().ExecContext(ctx, `UPDATE content_units SET embedding=NULL`); err != nil {
			return err
		}
	}
	return c.queueEmbeddingReindex(ctx, input)
}

func (c *Core) SaveAPIKey(value string) error {
	if strings.TrimSpace(value) == "" {
		if err := c.secrets.Delete("model-api-key"); err != nil {
			return err
		}
		if settings, err := c.GetSettings(context.Background()); err == nil {
			c.configureEmbedding(settings)
		}
		return nil
	}
	if err := c.secrets.Set("model-api-key", strings.TrimSpace(value)); err != nil {
		return err
	}
	if settings, err := c.GetSettings(context.Background()); err == nil {
		c.configureEmbedding(settings)
		if queueErr := c.queueEmbeddingReindex(context.Background(), settings); queueErr != nil {
			return queueErr
		}
	}
	return nil
}
func (c *Core) HasAPIKey() bool {
	value, err := c.secrets.Get("model-api-key")
	return err == nil && value != ""
}

func (c *Core) configureEmbedding(settings domain.Settings) {
	client, cloud, ready := c.embeddingClient(settings)
	if !ready {
		c.importer.SetEmbedder(nil, false)
		c.retriever.SetVectorSearcher(nil)
		return
	}
	c.importer.SetEmbedder(client, cloud)
	c.retriever.SetVectorSearcher(retrieval.NewSQLiteVectors(c.store, client, cloud))
}

func (c *Core) embeddingClient(settings domain.Settings) (model.Client, bool, bool) {
	if strings.TrimSpace(settings.EmbeddingModel) == "" {
		return model.Client{}, false, false
	}
	baseURL := settings.BaseURL
	apiKey := ""
	cloud := false
	switch settings.ModelProvider {
	case "ollama":
		baseURL = settings.OllamaURL
	case "openai-compatible":
		cloud = true
		apiKey, _ = c.secrets.Get("model-api-key")
		if apiKey == "" {
			return model.Client{}, true, false
		}
	default:
		return model.Client{}, false, false
	}
	client := model.Client{Provider: settings.ModelProvider, BaseURL: baseURL, Model: settings.EmbeddingModel, APIKey: apiKey}
	return client, cloud, strings.TrimSpace(baseURL) != ""
}

func embeddingFingerprint(settings domain.Settings) string {
	return strings.Join([]string{settings.ModelProvider, settings.EmbeddingModel, settings.BaseURL, settings.OllamaURL}, "\x00")
}

func (c *Core) queueEmbeddingReindex(ctx context.Context, settings domain.Settings) error {
	if _, _, ready := c.embeddingClient(settings); !ready {
		return nil
	}
	var active int
	if err := c.store.DB().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM jobs WHERE kind='embedding_reindex' AND status='queued')`).Scan(&active); err != nil {
		return err
	}
	if active == 1 {
		return nil
	}
	if _, err := c.store.CreateJob(ctx, "embedding_reindex", map[string]any{}); err != nil {
		return err
	}
	c.jobs.Notify()
	return nil
}

func (c *Core) cancelEmbeddingJobs(ctx context.Context) error {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT id FROM jobs WHERE kind='embedding_reindex' AND status IN ('queued','running')`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		if err = c.jobs.Cancel(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) CancelJob(jobID string) error { return c.jobs.Cancel(context.Background(), jobID) }
func (c *Core) RetryJob(jobID string) error  { return c.jobs.Retry(context.Background(), jobID) }

func (c *Core) registerJobs() {
	c.jobs.Register("import_sources", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		var input domain.ImportSourcesInput
		encoded, err := json.Marshal(job.Payload)
		if err != nil || json.Unmarshal(encoded, &input) != nil {
			return nil, domain.NewError("INVALID_JOB_PAYLOAD", "导入任务参数无效", false, "重新创建导入任务")
		}
		result, appErr := c.importer.Import(ctx, input, progress)
		if appErr != nil {
			return result, appErr
		}
		return result, nil
	})
	c.jobs.Register("catalog_sync", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		var input domain.CatalogSyncInput
		encoded, err := json.Marshal(job.Payload)
		if err != nil || json.Unmarshal(encoded, &input) != nil {
			return nil, domain.NewError("INVALID_JOB_PAYLOAD", "开放目录任务参数无效", false, "重新创建同步任务")
		}
		result, appErr := c.SyncCatalogNow(ctx, input, progress)
		return result, appErr
	})
	c.jobs.Register("embedding_reindex", func(ctx context.Context, _ domain.Job, progress func(string, int)) (any, *domain.AppError) {
		settings, err := c.GetSettings(ctx)
		if err != nil {
			return nil, domain.NewError("EMBEDDING_SETTINGS_FAILED", err.Error(), true, "检查设置后重试")
		}
		client, cloud, ready := c.embeddingClient(settings)
		if !ready {
			return map[string]int{"updated": 0}, nil
		}
		updated, err := c.reindexEmbeddings(ctx, client, cloud, progress)
		if err != nil {
			return map[string]int{"updated": updated}, domain.NewError("EMBEDDING_REINDEX_FAILED", err.Error(), true, "检查 Embedding 模型和云处理授权后重试")
		}
		return map[string]int{"updated": updated}, nil
	})
	c.jobs.Register("start_discovery", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		input, appErr := decodeJobPayload[domain.DiscoveryInput](job)
		if appErr != nil {
			return nil, appErr
		}
		ctx = workflow.WithCheckpointID(ctx, job.ID)
		progress("retrieving_evidence", 10)
		result, err := c.startDiscovery(ctx, input, job.ID)
		if err != nil {
			return nil, jobAppError(err, "DISCOVERY_FAILED", "探索生成失败", "检查资料、模型和设置后重试")
		}
		progress("titles_ready", 95)
		return result, nil
	})
	c.jobs.Register("start_diagnostic", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		input, appErr := decodeJobPayload[domain.StartDiagnosticInput](job)
		if appErr != nil {
			return nil, appErr
		}
		ctx = workflow.WithCheckpointID(ctx, job.ID)
		progress("generating_diagnostic", 10)
		result, err := c.StartDiagnostic(ctx, input.SessionID, input.TitleID)
		if err != nil {
			return nil, jobAppError(err, "DIAGNOSTIC_GENERATION_FAILED", "前测生成失败", "检查模型后重试")
		}
		progress("diagnostic_ready", 95)
		return result, nil
	})
	c.jobs.Register("generate_course", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		input, appErr := decodeJobPayload[domain.GenerateCourseInput](job)
		if appErr != nil {
			return nil, appErr
		}
		ctx = workflow.WithCheckpointID(ctx, job.ID)
		progress("building_route", 10)
		result, err := c.GenerateCourse(ctx, input)
		if err != nil {
			return nil, jobAppError(err, "COURSE_GENERATION_FAILED", "课程生成失败", "检查前测、证据和模型后重试")
		}
		progress("pptx_ready", 95)
		return result, nil
	})
	c.jobs.Register("start_practice", func(ctx context.Context, job domain.Job, progress func(string, int)) (any, *domain.AppError) {
		input, appErr := decodeJobPayload[domain.StartPracticeInput](job)
		if appErr != nil {
			return nil, appErr
		}
		ctx = workflow.WithCheckpointID(ctx, job.ID)
		progress("generating_practice", 10)
		result, err := c.StartPractice(ctx, input.CourseID, input.PageID)
		if err != nil {
			return nil, jobAppError(err, "PRACTICE_GENERATION_FAILED", "练习生成失败", "检查当前页证据和模型后重试")
		}
		progress("practice_ready", 95)
		return result, nil
	})
}

func decodeJobPayload[T any](job domain.Job) (T, *domain.AppError) {
	var input T
	encoded, err := json.Marshal(job.Payload)
	if err != nil || json.Unmarshal(encoded, &input) != nil {
		return input, domain.NewError("INVALID_JOB_PAYLOAD", "后台任务参数无效", false, "重新创建任务")
	}
	return input, nil
}

func jobAppError(err error, code, message, action string) *domain.AppError {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	if errors.Is(err, context.Canceled) {
		return domain.NewError("JOB_CANCELLED", "任务已取消", true, "重新开始任务")
	}
	cause := strings.TrimSpace(err.Error())
	if cause != "" {
		message += "：" + cause
	}
	return domain.NewError(code, message, true, action)
}

func (c *Core) reindexEmbeddings(ctx context.Context, embedder model.Client, cloud bool, progress func(string, int)) (int, error) {
	consent := ""
	if cloud {
		consent = " AND l.cloud_processing_allowed=1"
	}
	var total int
	if err := c.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM content_units u JOIN libraries l ON l.id=u.library_id WHERE u.status='ready' AND u.body<>'' AND u.embedding IS NULL`+consent).Scan(&total); err != nil {
		return 0, err
	}
	updated := 0
	for updated < total {
		if err := ctx.Err(); err != nil {
			return updated, err
		}
		rows, err := c.store.DB().QueryContext(ctx, `SELECT u.id,u.body FROM content_units u JOIN libraries l ON l.id=u.library_id WHERE u.status='ready' AND u.body<>'' AND u.embedding IS NULL`+consent+` ORDER BY u.id LIMIT 32`)
		if err != nil {
			return updated, err
		}
		var ids, texts []string
		for rows.Next() {
			var id, body string
			if err = rows.Scan(&id, &body); err != nil {
				rows.Close()
				return updated, err
			}
			ids = append(ids, id)
			texts = append(texts, body)
		}
		if err = rows.Close(); err != nil {
			return updated, err
		}
		if len(ids) == 0 {
			break
		}
		vectors, err := embedder.Embed(ctx, texts)
		if err != nil {
			return updated, err
		}
		if len(vectors) != len(ids) {
			return updated, fmt.Errorf("embedding count mismatch: got %d, want %d", len(vectors), len(ids))
		}
		tx, err := c.store.DB().BeginTx(ctx, nil)
		if err != nil {
			return updated, err
		}
		for index, id := range ids {
			if len(vectors[index]) == 0 {
				tx.Rollback()
				return updated, fmt.Errorf("empty embedding for unit %s", id)
			}
			encoded, marshalErr := json.Marshal(vectors[index])
			if marshalErr != nil {
				tx.Rollback()
				return updated, marshalErr
			}
			if _, err = tx.ExecContext(ctx, `UPDATE content_units SET embedding=? WHERE id=? AND embedding IS NULL`, encoded, id); err != nil {
				tx.Rollback()
				return updated, err
			}
		}
		if err = tx.Commit(); err != nil {
			return updated, err
		}
		updated += len(ids)
		value := 100
		if total > 0 {
			value = min(99, (updated*100)/total)
		}
		progress("embedding", value)
	}
	progress("indexed", 100)
	return updated, nil
}

func (c *Core) SyncCatalogNow(ctx context.Context, input domain.CatalogSyncInput, progress func(string, int)) (domain.CatalogSyncResult, *domain.AppError) {
	publicKey, err := base64.StdEncoding.DecodeString(input.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return domain.CatalogSyncResult{}, domain.NewError("CATALOG_PUBLIC_KEY_INVALID", "开放目录公钥无效", true, "检查 Base64 Ed25519 公钥")
	}
	if progress == nil {
		progress = func(string, int) {}
	}
	progress("verifying_manifest", 10)
	result, err := (catalog.Client{PublicKey: ed25519.PublicKey(publicKey)}).Sync(ctx, input.ManifestURL, filepath.Join(c.dataDir, "catalog"))
	if err != nil {
		return domain.CatalogSyncResult{}, domain.NewError("CATALOG_SYNC_FAILED", err.Error(), true, "检查目录签名、许可证和网络后重试")
	}
	progress("importing_resources", 55)
	filesByCourse := map[string][]string{}
	for _, file := range result.Files {
		courseID := filepath.Base(filepath.Dir(file))
		filesByCourse[courseID] = append(filesByCourse[courseID], file)
	}
	summary := domain.CatalogSyncResult{ManifestID: result.Manifest.ID, Courses: len(result.Manifest.Courses)}
	for _, course := range result.Manifest.Courses {
		libraryID := "catalog-" + result.Manifest.ID + "-" + course.ID
		description := course.License + " · " + course.Attribution
		if _, err = c.store.UpsertCatalogLibrary(ctx, libraryID, course.Title, description, course.Language); err != nil {
			return summary, domain.NewError("CATALOG_LIBRARY_FAILED", err.Error(), true, "检查本地数据库后重试")
		}
		if len(filesByCourse[course.ID]) > 0 {
			importResult, appErr := c.importer.Import(ctx, domain.ImportSourcesInput{LibraryID: libraryID, Paths: filesByCourse[course.ID]}, func(string, int) {})
			if appErr != nil && importResult.Duplicates == 0 {
				return summary, appErr
			}
			summary.Imported += importResult.Imported
		}
		if err = c.store.SetLibraryDocumentsLicense(ctx, libraryID, course.License, course.Attribution); err != nil {
			return summary, domain.NewError("CATALOG_ATTRIBUTION_FAILED", err.Error(), true, "重新同步开放目录")
		}
	}
	progress("completed", 100)
	return summary, nil
}

func modelLabel(settings domain.Settings) string {
	if settings.ModelProvider == "ollama" {
		return "Ollama · " + settings.ChatModel
	}
	if settings.ModelProvider != "" {
		return settings.ModelProvider + " · " + settings.ChatModel
	}
	return "未配置模型"
}

func nowUTC() time.Time { return time.Now().UTC() }

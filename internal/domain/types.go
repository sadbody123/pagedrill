package domain

type BootstrapState struct {
	AppName       string      `json:"app_name"`
	Version       string      `json:"version"`
	DataDirectory string      `json:"data_directory"`
	ModelReady    bool        `json:"model_ready"`
	ModelLabel    string      `json:"model_label"`
	Libraries     []Library   `json:"libraries"`
	ActiveJobs    []Job       `json:"active_jobs"`
	RecentJobs    []Job       `json:"recent_jobs"`
	Migration     Migration   `json:"migration"`
	LearningMap   LearningMap `json:"learning_map"`
}

type Migration struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type Library struct {
	ID                     string `json:"id"`
	Name                   string `json:"name"`
	Description            string `json:"description"`
	Origin                 string `json:"origin"`
	Language               string `json:"language"`
	CloudProcessingAllowed bool   `json:"cloud_processing_allowed"`
	DocumentCount          int    `json:"document_count"`
	UnitCount              int    `json:"unit_count"`
	Status                 string `json:"status"`
	CreatedAt              string `json:"created_at"`
}

type CreateLibraryInput struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	Language               string `json:"language"`
	CloudProcessingAllowed bool   `json:"cloud_processing_allowed"`
}

type ImportSourcesInput struct {
	LibraryID string   `json:"library_id"`
	Paths     []string `json:"paths"`
}

type CatalogSyncInput struct {
	ManifestURL string `json:"manifest_url"`
	PublicKey   string `json:"public_key"`
}
type CatalogSyncResult struct {
	ManifestID string `json:"manifest_id"`
	Courses    int    `json:"courses"`
	Imported   int    `json:"imported"`
}

type BackupImportResult struct {
	PendingPath     string `json:"pending_path"`
	RestartRequired bool   `json:"restart_required"`
}

type DiscoveryInput struct {
	Goal      string `json:"goal"`
	LibraryID string `json:"library_id"`
	Language  string `json:"language"`
	Duration  int    `json:"duration_minutes"`
}

type DiscoverySession struct {
	ID        string           `json:"id"`
	Goal      string           `json:"goal"`
	LibraryID string           `json:"library_id"`
	Status    string           `json:"status"`
	Titles    []TitleCandidate `json:"titles"`
	Concepts  []Concept        `json:"concepts"`
	CreatedAt string           `json:"created_at"`
}

type TitleCandidate struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
}

type DiscoverySummary struct {
	ID        string `json:"id"`
	Goal      string `json:"goal"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

type DiscoveryProgress struct {
	Session         DiscoverySession   `json:"session"`
	SelectedTitleID string             `json:"selected_title_id"`
	Duration        int                `json:"duration_minutes"`
	Diagnostic      *DiagnosticSession `json:"diagnostic,omitempty"`
	CourseID        string             `json:"course_id,omitempty"`
}

type Concept struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Prerequisites   []string `json:"prerequisites"`
	EvidenceUnitIDs []string `json:"evidence_unit_ids,omitempty"`
	Probability     float64  `json:"probability"`
	EvidenceCount   int      `json:"evidence_count"`
	State           string   `json:"state"`
	Forced          bool     `json:"forced"`
}

type LearningMap struct {
	Concepts      []Concept `json:"concepts"`
	MasteredRatio float64   `json:"mastered_ratio"`
	Mode          string    `json:"mode"`
	SkippedPages  int       `json:"skipped_pages"`
	EstimatedMins int       `json:"estimated_minutes"`
}

type JobRef struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type Job struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Status    string         `json:"status"`
	Stage     string         `json:"stage"`
	Progress  int            `json:"progress"`
	Payload   map[string]any `json:"payload,omitempty"`
	Error     *AppError      `json:"error,omitempty"`
	CreatedAt string         `json:"created_at"`
	UpdatedAt string         `json:"updated_at"`
}

type Settings struct {
	Language                 string `json:"language"`
	ModelProvider            string `json:"model_provider"`
	ChatModel                string `json:"chat_model"`
	ReasoningEffort          string `json:"reasoning_effort,omitempty"`
	GenerationTimeoutSeconds int    `json:"generation_timeout_seconds,omitempty"`
	EmbeddingModel           string `json:"embedding_model"`
	BaseURL                  string `json:"base_url"`
	OllamaURL                string `json:"ollama_url"`
	OCRExecutable            string `json:"ocr_executable"`
	CatalogURL               string `json:"catalog_url"`
	CatalogKey               string `json:"catalog_public_key"`
}

type UpdateInfo struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	Available      bool   `json:"available"`
	ReleaseURL     string `json:"release_url"`
	PublishedAt    string `json:"published_at"`
}

type EvidenceRef struct {
	DocumentID    string         `json:"document_id"`
	ContentUnitID string         `json:"content_unit_id"`
	DocumentTitle string         `json:"document_title"`
	Heading       string         `json:"heading"`
	Locator       map[string]any `json:"locator"`
	Excerpt       string         `json:"excerpt"`
	Body          string         `json:"body,omitempty"`
	ExcerptHash   string         `json:"excerpt_hash"`
	AssetPath     string         `json:"asset_path,omitempty"`
	Score         float64        `json:"score"`
}

type CoverageReport struct {
	Query               string  `json:"query"`
	Supported           bool    `json:"supported"`
	EvidenceUnitCount   int     `json:"evidence_unit_count"`
	UniqueEvidenceCount int     `json:"unique_evidence_unit_count"`
	DocumentCount       int     `json:"document_count"`
	MinimumUnits        int     `json:"minimum_units"`
	QueryTokenCoverage  float64 `json:"query_token_coverage"`
	Reason              string  `json:"reason"`
}

type RetrievalResult struct {
	Evidence []EvidenceRef  `json:"evidence"`
	Coverage CoverageReport `json:"coverage"`
}

type DiagnosticItem struct {
	ID         string        `json:"id"`
	ItemType   string        `json:"item_type"`
	Stem       string        `json:"stem"`
	Options    []string      `json:"options,omitempty"`
	ConceptIDs []string      `json:"concept_ids"`
	Difficulty float64       `json:"difficulty"`
	Evidence   []EvidenceRef `json:"evidence_refs"`
}
type DiagnosticSession struct {
	ID              string           `json:"id"`
	SessionID       string           `json:"session_id"`
	Status          string           `json:"status"`
	Items           []DiagnosticItem `json:"items"`
	CreatedAt       string           `json:"created_at"`
	AnsweredItemIDs []string         `json:"answered_item_ids"`
	PendingItemIDs  []string         `json:"pending_item_ids"`
}
type SubmitResponseInput struct {
	DiagnosticID string `json:"diagnostic_id"`
	ItemID       string `json:"item_id"`
	Response     any    `json:"response"`
	DurationMS   int    `json:"duration_ms"`
}
type StartDiagnosticInput struct {
	SessionID string `json:"session_id"`
	TitleID   string `json:"title_id"`
}
type ResponseResult struct {
	Grade              GradedResponse `json:"grade"`
	Mastery            LearningMap    `json:"mastery"`
	DiagnosticComplete bool           `json:"diagnostic_complete"`
}
type GenerateCourseInput struct {
	SessionID    string `json:"session_id"`
	DiagnosticID string `json:"diagnostic_id"`
}
type CoursePage struct {
	ID         string        `json:"id"`
	OrderIndex int           `json:"order_index"`
	Title      string        `json:"title"`
	Bullets    []string      `json:"bullets"`
	ConceptIDs []string      `json:"concept_ids"`
	Evidence   []EvidenceRef `json:"evidence_refs"`
	RouteState string        `json:"route_state"`
	Completed  bool          `json:"completed"`
}
type CompletePageResult struct {
	Course       CourseRecord `json:"course"`
	RouteRevised bool         `json:"route_revised"`
	PPTXStale    bool         `json:"pptx_stale"`
	Warning      string       `json:"warning,omitempty"`
}

type PracticeSession struct {
	ID        string           `json:"id"`
	CourseID  string           `json:"course_id"`
	PageID    string           `json:"page_id"`
	Status    string           `json:"status"`
	Items     []DiagnosticItem `json:"items"`
	CreatedAt string           `json:"created_at"`
}

type SubmitPracticeInput struct {
	PracticeID string `json:"practice_id"`
	ItemID     string `json:"item_id"`
	Response   any    `json:"response"`
	DurationMS int    `json:"duration_ms"`
}
type StartPracticeInput struct {
	CourseID string `json:"course_id"`
	PageID   string `json:"page_id"`
}

type PracticeResult struct {
	Grade   GradedResponse `json:"grade"`
	Mastery LearningMap    `json:"mastery"`
}
type CourseRecord struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Status       string       `json:"status"`
	PlanRevision int          `json:"plan_revision"`
	Mode         string       `json:"mode"`
	Pages        []CoursePage `json:"pages"`
	PPTXPath     string       `json:"pptx_path"`
	CreatedAt    string       `json:"created_at"`
}

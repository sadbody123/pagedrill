-- +goose Up
PRAGMA foreign_keys = ON;

CREATE TABLE app_meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE libraries (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    origin TEXT NOT NULL CHECK(origin IN ('local', 'catalog')),
    language TEXT NOT NULL DEFAULT 'zh',
    cloud_processing_allowed INTEGER NOT NULL DEFAULT 0,
    catalog_id TEXT,
    status TEXT NOT NULL DEFAULT 'ready',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE documents (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    original_path TEXT NOT NULL DEFAULT '',
    stored_path TEXT NOT NULL,
    media_type TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    license_note TEXT NOT NULL DEFAULT '',
    attribution TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'uploaded',
    parse_report TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(library_id, content_hash)
);

CREATE TABLE content_units (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    order_index INTEGER NOT NULL,
    unit_type TEXT NOT NULL,
    heading TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL,
    locator TEXT NOT NULL DEFAULT '{}',
    asset_path TEXT,
    excerpt_hash TEXT NOT NULL,
    embedding BLOB,
    quality REAL NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'ready',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(document_id, order_index)
);

CREATE VIRTUAL TABLE content_units_fts USING fts5(
    unit_id UNINDEXED,
    library_id UNINDEXED,
    heading,
    body,
    tokenize='unicode61'
);

CREATE TABLE concepts (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    normalized_name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(library_id, normalized_name)
);

CREATE TABLE concept_edges (
    id TEXT PRIMARY KEY,
    from_concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
    to_concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
    relation TEXT NOT NULL DEFAULT 'prerequisite',
    confidence REAL NOT NULL DEFAULT 1,
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    UNIQUE(from_concept_id, to_concept_id, relation)
);

CREATE TABLE discovery_sessions (
    id TEXT PRIMARY KEY,
    goal TEXT NOT NULL,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE RESTRICT,
    language TEXT NOT NULL DEFAULT 'zh',
    duration_minutes INTEGER NOT NULL DEFAULT 45,
    status TEXT NOT NULL DEFAULT 'discovering',
    selected_title_id TEXT,
    conversation TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE title_candidates (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES discovery_sessions(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    score REAL NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    selected INTEGER NOT NULL DEFAULT 0,
    order_index INTEGER NOT NULL
);

CREATE TABLE jobs (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued',
    stage TEXT NOT NULL DEFAULT 'queued',
    progress INTEGER NOT NULL DEFAULT 0,
    payload TEXT NOT NULL DEFAULT '{}',
    result TEXT NOT NULL DEFAULT '{}',
    error TEXT,
    attempts INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_jobs_status ON jobs(status, created_at);

CREATE TABLE diagnostics (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES discovery_sessions(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'active',
    item_ids TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TEXT
);

CREATE TABLE assessment_items (
    id TEXT PRIMARY KEY,
    library_id TEXT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    item_type TEXT NOT NULL,
    stem TEXT NOT NULL,
    options TEXT NOT NULL DEFAULT '[]',
    answer TEXT NOT NULL DEFAULT '{}',
    rationale TEXT NOT NULL DEFAULT '',
    rubric TEXT NOT NULL DEFAULT '{}',
    concept_ids TEXT NOT NULL DEFAULT '[]',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    difficulty REAL NOT NULL DEFAULT 0.5,
    confidence REAL NOT NULL DEFAULT 1
);

CREATE TABLE responses (
    id TEXT PRIMARY KEY,
    diagnostic_id TEXT REFERENCES diagnostics(id) ON DELETE CASCADE,
    item_id TEXT NOT NULL REFERENCES assessment_items(id) ON DELETE CASCADE,
    response TEXT NOT NULL DEFAULT '{}',
    score REAL NOT NULL DEFAULT 0,
    correct INTEGER NOT NULL DEFAULT 0,
    confidence REAL NOT NULL DEFAULT 1,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(diagnostic_id, item_id)
);

CREATE TABLE mastery_states (
    concept_id TEXT PRIMARY KEY REFERENCES concepts(id) ON DELETE CASCADE,
    probability REAL NOT NULL DEFAULT 0.2,
    evidence_count INTEGER NOT NULL DEFAULT 0,
    forced INTEGER NOT NULL DEFAULT 0,
    model_version TEXT NOT NULL DEFAULT 'bkt-v1',
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE learning_plans (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES discovery_sessions(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL DEFAULT 1,
    mode TEXT NOT NULL,
    concept_states TEXT NOT NULL DEFAULT '{}',
    selected_unit_ids TEXT NOT NULL DEFAULT '[]',
    skipped_unit_ids TEXT NOT NULL DEFAULT '[]',
    estimated_minutes INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(session_id, revision)
);

CREATE TABLE courses (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES discovery_sessions(id) ON DELETE CASCADE,
    plan_id TEXT NOT NULL REFERENCES learning_plans(id) ON DELETE RESTRICT,
    title TEXT NOT NULL,
    language TEXT NOT NULL DEFAULT 'zh',
    status TEXT NOT NULL DEFAULT 'generating',
    blueprint TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE course_pages (
    id TEXT PRIMARY KEY,
    course_id TEXT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    order_index INTEGER NOT NULL,
    title TEXT NOT NULL,
    layout TEXT NOT NULL DEFAULT 'content',
    elements TEXT NOT NULL DEFAULT '[]',
    concept_ids TEXT NOT NULL DEFAULT '[]',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    notes TEXT NOT NULL DEFAULT '',
    UNIQUE(course_id, order_index)
);

CREATE TABLE artifacts (
    id TEXT PRIMARY KEY,
    course_id TEXT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    artifact_type TEXT NOT NULL,
    path TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    plan_revision INTEGER NOT NULL,
    stale INTEGER NOT NULL DEFAULT 0,
    metadata TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE history_events (
    id TEXT PRIMARY KEY,
    event_type TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id TEXT NOT NULL,
    payload TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS history_events;
DROP TABLE IF EXISTS artifacts;
DROP TABLE IF EXISTS course_pages;
DROP TABLE IF EXISTS courses;
DROP TABLE IF EXISTS learning_plans;
DROP TABLE IF EXISTS mastery_states;
DROP TABLE IF EXISTS responses;
DROP TABLE IF EXISTS assessment_items;
DROP TABLE IF EXISTS diagnostics;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS title_candidates;
DROP TABLE IF EXISTS discovery_sessions;
DROP TABLE IF EXISTS concept_edges;
DROP TABLE IF EXISTS concepts;
DROP TABLE IF EXISTS content_units_fts;
DROP TABLE IF EXISTS content_units;
DROP TABLE IF EXISTS documents;
DROP TABLE IF EXISTS libraries;
DROP TABLE IF EXISTS app_meta;

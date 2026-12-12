-- +goose Up
CREATE TABLE practice_sessions (
    id TEXT PRIMARY KEY,
    course_id TEXT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
    page_id TEXT NOT NULL REFERENCES course_pages(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active', 'completed')),
    item_ids TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at TEXT
);
CREATE INDEX idx_practice_page ON practice_sessions(course_id, page_id, created_at DESC);

CREATE TABLE practice_responses (
    id TEXT PRIMARY KEY,
    practice_id TEXT NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    item_id TEXT NOT NULL REFERENCES assessment_items(id) ON DELETE CASCADE,
    response TEXT NOT NULL DEFAULT '{}',
    score REAL NOT NULL DEFAULT 0,
    correct INTEGER NOT NULL DEFAULT 0,
    confidence REAL NOT NULL DEFAULT 1,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(practice_id, item_id)
);

-- +goose Down
DROP TABLE IF EXISTS practice_responses;
DROP INDEX IF EXISTS idx_practice_page;
DROP TABLE IF EXISTS practice_sessions;

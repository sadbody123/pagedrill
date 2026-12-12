-- +goose Up
ALTER TABLE responses ADD COLUMN grading_status TEXT NOT NULL DEFAULT 'legacy-unverified';
ALTER TABLE responses ADD COLUMN grader_version TEXT NOT NULL DEFAULT 'legacy-unverified';
ALTER TABLE practice_responses ADD COLUMN grading_status TEXT NOT NULL DEFAULT 'legacy-unverified';
ALTER TABLE practice_responses ADD COLUMN grader_version TEXT NOT NULL DEFAULT 'legacy-unverified';
CREATE TABLE learning_packages (
    content_hash TEXT PRIMARY KEY,
    package_id TEXT NOT NULL,
    version TEXT NOT NULL,
    manifest TEXT NOT NULL,
    reviewed INTEGER NOT NULL DEFAULT 0,
    reviewed_by TEXT NOT NULL DEFAULT '',
    reviewed_at TEXT NOT NULL DEFAULT '',
    imported_at TEXT NOT NULL,
    UNIQUE(package_id, version)
);
CREATE TABLE package_assessments (
    id TEXT PRIMARY KEY,
    content_hash TEXT NOT NULL REFERENCES learning_packages(content_hash),
    phase TEXT NOT NULL CHECK(phase IN ('pretest','practice','posttest','review_7d')),
    status TEXT NOT NULL DEFAULT 'active',
    item_ids TEXT NOT NULL,
    created_at TEXT NOT NULL,
    completed_at TEXT,
    due_at TEXT,
    UNIQUE(content_hash, phase)
);
CREATE TABLE package_responses (
    assessment_id TEXT NOT NULL REFERENCES package_assessments(id),
    question_id TEXT NOT NULL,
    response TEXT NOT NULL,
    correct INTEGER NOT NULL,
    hint_used INTEGER NOT NULL,
    grading_status TEXT NOT NULL,
    grader_version TEXT NOT NULL,
    feedback TEXT NOT NULL,
    duration_ms INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY(assessment_id, question_id)
);
CREATE TABLE package_hints (
    assessment_id TEXT NOT NULL REFERENCES package_assessments(id),
    question_id TEXT NOT NULL,
    PRIMARY KEY(assessment_id, question_id)
);
CREATE TABLE package_reading (
    content_hash TEXT NOT NULL REFERENCES learning_packages(content_hash),
    skill_id TEXT NOT NULL,
    read_at TEXT NOT NULL,
    PRIMARY KEY(content_hash, skill_id)
);

-- +goose Down
DROP TABLE package_reading;
DROP TABLE package_hints;
DROP TABLE package_responses;
DROP TABLE package_assessments;
DROP TABLE learning_packages;
ALTER TABLE practice_responses DROP COLUMN grader_version;
ALTER TABLE practice_responses DROP COLUMN grading_status;
ALTER TABLE responses DROP COLUMN grader_version;
ALTER TABLE responses DROP COLUMN grading_status;

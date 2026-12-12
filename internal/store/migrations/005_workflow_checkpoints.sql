-- +goose Up
CREATE TABLE workflow_checkpoints (
    id TEXT PRIMARY KEY,
    data BLOB NOT NULL,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS workflow_checkpoints;

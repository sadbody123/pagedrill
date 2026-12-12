-- +goose Up
CREATE TABLE discovery_concepts (
    session_id TEXT NOT NULL REFERENCES discovery_sessions(id) ON DELETE CASCADE,
    concept_id TEXT NOT NULL REFERENCES concepts(id) ON DELETE CASCADE,
    order_index INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(session_id, concept_id)
);
CREATE INDEX idx_discovery_concepts_order
    ON discovery_concepts(session_id, order_index);

-- Associate existing sessions with their library concepts so upgrades preserve
-- the behavior of sessions created before this relation existed.
INSERT OR IGNORE INTO discovery_concepts(session_id, concept_id, order_index)
SELECT s.id, c.id,
       ROW_NUMBER() OVER (PARTITION BY s.id ORDER BY c.created_at, c.id) - 1
FROM discovery_sessions s
JOIN concepts c ON c.library_id = s.library_id;

-- +goose Down
DROP INDEX IF EXISTS idx_discovery_concepts_order;
DROP TABLE IF EXISTS discovery_concepts;

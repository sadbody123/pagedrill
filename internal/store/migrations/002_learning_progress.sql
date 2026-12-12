-- +goose Up
ALTER TABLE course_pages ADD COLUMN route_state TEXT NOT NULL DEFAULT 'selected'
    CHECK(route_state IN ('selected', 'skipped'));
ALTER TABLE course_pages ADD COLUMN completed_at TEXT;
CREATE INDEX idx_course_pages_route ON course_pages(course_id, route_state, order_index);

-- +goose Down
DROP INDEX IF EXISTS idx_course_pages_route;
ALTER TABLE course_pages DROP COLUMN completed_at;
ALTER TABLE course_pages DROP COLUMN route_state;

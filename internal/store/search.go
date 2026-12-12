package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const lexicalRankingBudget = 200 * time.Millisecond

type SearchHit struct {
	UnitID        string
	DocumentID    string
	DocumentTitle string
	Heading       string
	Body          string
	Locator       map[string]any
	AssetPath     string
	ExcerptHash   string
	Rank          float64
}

func (s *Store) SearchFTS(ctx context.Context, libraryID, query string, limit int) ([]SearchHit, error) {
	rankedContext, cancel := context.WithTimeout(ctx, lexicalRankingBudget)
	result, err := s.searchFTS(rankedContext, libraryID, query, limit, true)
	cancel()
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return s.searchFTS(ctx, libraryID, query, limit, false)
	}
	return result, err
}

func (s *Store) searchFTS(ctx context.Context, libraryID, query string, limit int, ranked bool) ([]SearchHit, error) {
	statement := `
		SELECT u.id,u.document_id,d.title,u.heading,u.body,u.locator,u.asset_path,u.excerpt_hash,content_units_fts.rank
		FROM content_units_fts
		JOIN content_units u ON u.id=content_units_fts.unit_id
		JOIN documents d ON d.id=u.document_id
		WHERE content_units_fts MATCH ? AND content_units_fts.library_id=? AND u.status='ready'`
	if ranked {
		statement += ` ORDER BY content_units_fts.rank`
	}
	statement += ` LIMIT ?`
	rows, err := s.db.QueryContext(ctx, statement, query, libraryID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []SearchHit
	for rows.Next() {
		var hit SearchHit
		var locator string
		var asset sql.NullString
		if err = rows.Scan(&hit.UnitID, &hit.DocumentID, &hit.DocumentTitle, &hit.Heading, &hit.Body, &locator, &asset, &hit.ExcerptHash, &hit.Rank); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(locator), &hit.Locator)
		if asset.Valid {
			hit.AssetPath = asset.String
		}
		result = append(result, hit)
	}
	return result, rows.Err()
}

func (s *Store) ContentUnitsByIDs(ctx context.Context, ids []string) (map[string]SearchHit, error) {
	result := make(map[string]SearchHit, len(ids))
	for _, id := range ids {
		var hit SearchHit
		var locator string
		var asset sql.NullString
		err := s.db.QueryRowContext(ctx, `SELECT u.id,u.document_id,d.title,u.heading,u.body,u.locator,u.asset_path,u.excerpt_hash,0 FROM content_units u JOIN documents d ON d.id=u.document_id WHERE u.id=? AND u.status='ready'`, id).
			Scan(&hit.UnitID, &hit.DocumentID, &hit.DocumentTitle, &hit.Heading, &hit.Body, &locator, &asset, &hit.ExcerptHash, &hit.Rank)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(locator), &hit.Locator)
		if asset.Valid {
			hit.AssetPath = asset.String
		}
		result[id] = hit
	}
	return result, nil
}

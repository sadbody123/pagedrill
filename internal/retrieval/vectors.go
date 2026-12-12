package retrieval

import (
	"context"
	"encoding/json"
	"math"
	"sort"

	"github.com/sadbody123/pagedrill/internal/store"
)

type Embedder interface {
	Embed(context.Context, []string) ([][]float64, error)
}

// SQLiteVectors keeps all vectors on the current device. Cloud embedders are
// invoked only for libraries that explicitly allow cloud processing.
type SQLiteVectors struct {
	store *store.Store
	embed Embedder
	cloud bool
}

func NewSQLiteVectors(database *store.Store, embedder Embedder, cloud bool) *SQLiteVectors {
	return &SQLiteVectors{store: database, embed: embedder, cloud: cloud}
}

func (v *SQLiteVectors) Search(ctx context.Context, libraryID, query string, limit int) ([]RankedHit, error) {
	if v.cloud {
		library, err := v.store.GetLibrary(ctx, libraryID)
		if err != nil {
			return nil, err
		}
		if !library.CloudProcessingAllowed {
			return nil, nil
		}
	}
	vectors, err := v.embed.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, nil
	}
	rows, err := v.store.DB().QueryContext(ctx, `SELECT id,embedding FROM content_units WHERE library_id=? AND status='ready' AND embedding IS NOT NULL`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []RankedHit
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var candidate []float64
		if json.Unmarshal(raw, &candidate) != nil {
			continue
		}
		if score, ok := cosine(vectors[0], candidate); ok {
			hits = append(hits, RankedHit{UnitID: id, Score: score})
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score == hits[j].Score {
			return hits[i].UnitID < hits[j].UnitID
		}
		return hits[i].Score > hits[j].Score
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func cosine(left, right []float64) (float64, bool) {
	if len(left) == 0 || len(left) != len(right) {
		return 0, false
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += left[index] * right[index]
		leftNorm += left[index] * left[index]
		rightNorm += right[index] * right[index]
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0, false
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm)), true
}

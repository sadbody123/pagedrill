package appcore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
)

func (c *Core) ListDiscoveries(ctx context.Context) ([]domain.DiscoverySummary, error) {
	rows, err := c.store.DB().QueryContext(ctx, `SELECT id,goal,status,created_at FROM discovery_sessions ORDER BY created_at DESC,id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.DiscoverySummary, 0)
	for rows.Next() {
		var item domain.DiscoverySummary
		var created any
		if err = rows.Scan(&item.ID, &item.Goal, &item.Status, &created); err != nil {
			return nil, err
		}
		parsed, err := parseServiceTime(created)
		if err != nil {
			return nil, err
		}
		item.CreatedAt = parsed.Format(time.RFC3339Nano)
		result = append(result, item)
	}
	return result, rows.Err()
}

// Resume loads persisted progress without invoking a model or changing mastery.
func (c *Core) ResumeDiscovery(ctx context.Context, id string) (domain.DiscoveryProgress, error) {
	var progress domain.DiscoveryProgress
	session, found, err := c.discoverySession(ctx, id)
	if err != nil {
		return progress, err
	}
	if !found {
		return progress, domain.NewError("DISCOVERY_NOT_FOUND", "找不到这次探索", false, "返回学习历史")
	}
	progress.Session = session
	err = c.store.DB().QueryRowContext(ctx, `SELECT COALESCE(selected_title_id,''),duration_minutes FROM discovery_sessions WHERE id=?`, id).Scan(&progress.SelectedTitleID, &progress.Duration)
	if err != nil {
		return progress, err
	}
	if progress.SelectedTitleID != "" {
		diagnostic, exists, loadErr := c.existingDiagnostic(ctx, id, progress.SelectedTitleID)
		if loadErr != nil {
			return progress, loadErr
		}
		if exists {
			progress.Diagnostic = &diagnostic
		}
	}
	err = c.store.DB().QueryRowContext(ctx, `SELECT id FROM courses WHERE session_id=? ORDER BY created_at DESC LIMIT 1`, id).Scan(&progress.CourseID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return progress, err
}

func (c *Core) loadDiagnosticProgress(ctx context.Context, diagnostic *domain.DiagnosticSession) error {
	diagnostic.AnsweredItemIDs = make([]string, 0)
	diagnostic.PendingItemIDs = make([]string, 0)
	rows, err := c.store.DB().QueryContext(ctx, `SELECT item_id,confidence FROM responses WHERE diagnostic_id=?`, diagnostic.ID)
	if err != nil {
		return err
	}
	answered := map[string]bool{}
	confidence := map[string]float64{}
	for rows.Next() {
		var id string
		var value float64
		if err = rows.Scan(&id, &value); err != nil {
			rows.Close()
			return err
		}
		answered[id], confidence[id] = true, value
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	conceptProgress := map[string]domain.ConceptEvidence{}
	for _, item := range diagnostic.Items {
		if !answered[item.ID] {
			continue
		}
		diagnostic.AnsweredItemIDs = append(diagnostic.AnsweredItemIDs, item.ID)
		for _, id := range item.ConceptIDs {
			state := conceptProgress[id]
			state.Asked++
			if confidence[item.ID] >= domain.MinimumGradingConfidence {
				state.Reliable++
			}
			conceptProgress[id] = state
		}
	}
	if diagnostic.Status != "active" {
		return nil
	}
	for _, item := range diagnostic.Items {
		if answered[item.ID] {
			continue
		}
		for _, id := range item.ConceptIDs {
			state := conceptProgress[id]
			if state.Reliable < domain.EarlyStopEvidence && state.Asked < domain.MaxItemsPerConcept {
				diagnostic.PendingItemIDs = append(diagnostic.PendingItemIDs, item.ID)
				break
			}
		}
	}
	return nil
}

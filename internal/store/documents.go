package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

type DocumentRecord struct {
	ID           string
	LibraryID    string
	Title        string
	OriginalPath string
	StoredPath   string
	MediaType    string
	ContentHash  string
	Status       string
	ParseReport  any
	CreatedAt    time.Time
}

type ContentUnitRecord struct {
	Heading   string
	Body      string
	UnitType  string
	Locator   map[string]any
	AssetPath string
	Quality   float64
	Status    string
	Embedding []float64
}

func (s *Store) FindDocumentByHash(ctx context.Context, libraryID, hash string) (string, bool, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM documents WHERE library_id=? AND content_hash=?`, libraryID, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

func (s *Store) SetDocumentLicense(ctx context.Context, id, license, attribution string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE documents SET license_note=?,attribution=? WHERE id=?`, license, attribution, id)
	return err
}

func (s *Store) SetLibraryDocumentsLicense(ctx context.Context, libraryID, license, attribution string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE documents SET license_note=?,attribution=? WHERE library_id=?`, license, attribution, libraryID)
	return err
}

func (s *Store) SaveDocument(ctx context.Context, document DocumentRecord, units []ContentUnitRecord) error {
	report, err := json.Marshal(document.ParseReport)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO documents
		(id,library_id,title,original_path,stored_path,media_type,content_hash,status,parse_report,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, document.ID, document.LibraryID, document.Title, document.OriginalPath,
		document.StoredPath, document.MediaType, document.ContentHash, document.Status, string(report), document.CreatedAt)
	if err != nil {
		return err
	}
	for index, unit := range units {
		locator, marshalErr := json.Marshal(unit.Locator)
		if marshalErr != nil {
			return marshalErr
		}
		digest := sha256.Sum256([]byte(unit.Body))
		unitID := NewID()
		var embedding any
		if len(unit.Embedding) > 0 {
			embedding, err = json.Marshal(unit.Embedding)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO content_units
			(id,library_id,document_id,order_index,unit_type,heading,body,locator,asset_path,excerpt_hash,embedding,quality,status,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, unitID, document.LibraryID, document.ID, index, unit.UnitType,
			unit.Heading, unit.Body, string(locator), nullString(unit.AssetPath), hex.EncodeToString(digest[:]), embedding, unit.Quality, unit.Status, document.CreatedAt)
		if err != nil {
			return err
		}
		if unit.Status == "ready" && unit.Body != "" {
			_, err = tx.ExecContext(ctx, `INSERT INTO content_units_fts(unit_id,library_id,heading,body) VALUES(?,?,?,?)`, unitID, document.LibraryID, unit.Heading, unit.Body)
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

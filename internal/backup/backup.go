package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sadbody123/pagedrill/internal/store"
)

const MaxRestoreBytes int64 = 4 << 30

type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type Manifest struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	Files     []File    `json:"files"`
}

func Export(ctx context.Context, database *store.Store, dataDir, destination string) error {
	if inside, err := within(dataDir, destination); err != nil {
		return err
	} else if inside {
		return errors.New("backup_destination_inside_data_directory")
	}
	tempDir, err := os.MkdirTemp("", "course-generator-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)
	snapshot := filepath.Join(tempDir, "course-generator.db")
	if err = database.Snapshot(ctx, snapshot); err != nil {
		return err
	}
	paths := []struct{ source, name string }{{snapshot, "course-generator.db"}}
	for _, folder := range []string{"sources", "artifacts"} {
		root := filepath.Join(dataDir, folder)
		walkErr := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("backup_symlink_rejected: %s", path)
			}
			if entry.IsDir() {
				return nil
			}
			relative, relErr := filepath.Rel(dataDir, path)
			if relErr != nil {
				return relErr
			}
			paths = append(paths, struct{ source, name string }{path, filepath.ToSlash(relative)})
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, os.ErrNotExist) {
			return walkErr
		}
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].name < paths[j].name })
	if err = os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(destination), ".course-generator-backup-*")
	if err != nil {
		return err
	}
	temporaryOutput := output.Name()
	defer os.Remove(temporaryOutput)
	if err = output.Chmod(0o600); err != nil {
		output.Close()
		return err
	}
	archive := zip.NewWriter(output)
	closed := false
	defer func() {
		if !closed {
			_ = archive.Close()
			_ = output.Close()
		}
	}()
	manifest := Manifest{Format: "course-generator-backup", Version: 1, CreatedAt: time.Now().UTC()}
	for _, item := range paths {
		info, statErr := os.Stat(item.source)
		if statErr != nil {
			archive.Close()
			output.Close()
			return statErr
		}
		hash, hashErr := hashFile(item.source)
		if hashErr != nil {
			archive.Close()
			output.Close()
			return hashErr
		}
		manifest.Files = append(manifest.Files, File{Path: item.name, SHA256: hash, Size: info.Size()})
		writer, createErr := archive.Create("data/" + item.name)
		if createErr != nil {
			return createErr
		}
		input, openErr := os.Open(item.source)
		if openErr != nil {
			return openErr
		}
		_, copyErr := io.Copy(writer, input)
		input.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	manifestJSON, _ := json.MarshalIndent(manifest, "", "  ")
	writer, err := archive.Create("manifest.json")
	if err == nil {
		_, err = writer.Write(manifestJSON)
	}
	if err != nil {
		archive.Close()
		output.Close()
		return err
	}
	if err = archive.Close(); err != nil {
		output.Close()
		return err
	}
	if err = output.Close(); err != nil {
		return err
	}
	closed = true
	return replaceFile(temporaryOutput, destination)
}

func Restore(archivePath, destination string) error {
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		return errors.New("invalid_backup_archive")
	}
	defer archive.Close()
	if len(archive.File) > 100000 {
		return errors.New("backup_has_too_many_files")
	}
	var manifest Manifest
	manifestCount := 0
	for _, file := range archive.File {
		if strings.Contains(file.Name, `\`) || filepath.IsAbs(filepath.FromSlash(file.Name)) {
			return errors.New("invalid_backup_archive_path")
		}
		if file.Name == "manifest.json" {
			manifestCount++
			reader, openErr := file.Open()
			if openErr != nil {
				return openErr
			}
			data, readErr := io.ReadAll(io.LimitReader(reader, (4<<20)+1))
			reader.Close()
			if readErr != nil || len(data) > 4<<20 {
				return errors.New("invalid_backup_manifest")
			}
			decoder := json.NewDecoder(strings.NewReader(string(data)))
			decoder.DisallowUnknownFields()
			err = decoder.Decode(&manifest)
			if err == nil && decoder.Decode(&struct{}{}) != io.EOF {
				err = errors.New("trailing data")
			}
			continue
		}
		if !strings.HasPrefix(file.Name, "data/") && !strings.HasSuffix(file.Name, "/") {
			return errors.New("unexpected_backup_archive_entry")
		}
	}
	if err != nil || manifestCount != 1 || manifest.Format != "course-generator-backup" || manifest.Version != 1 {
		return errors.New("invalid_backup_manifest")
	}
	expected := map[string]File{}
	var total int64
	for _, file := range manifest.Files {
		clean := filepath.ToSlash(filepath.Clean(file.Path))
		decodedHash, hashErr := hex.DecodeString(file.SHA256)
		if !safeArchivePath(file.Path) || clean != file.Path || file.Size < 0 || len(decodedHash) != sha256.Size || hashErr != nil {
			return errors.New("invalid_backup_manifest_entry")
		}
		if _, duplicate := expected[file.Path]; duplicate {
			return errors.New("duplicate_backup_manifest_entry")
		}
		expected[file.Path] = file
		if file.Size > MaxRestoreBytes-total {
			return errors.New("backup_expands_too_large")
		}
		total += file.Size
	}
	if total > MaxRestoreBytes {
		return errors.New("backup_expands_too_large")
	}
	temporary := destination + ".restore"
	if err = os.RemoveAll(temporary); err != nil {
		return err
	}
	if err = os.MkdirAll(temporary, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	seen := map[string]bool{}
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, "data/") {
			continue
		}
		relative := strings.TrimPrefix(file.Name, "data/")
		clean := filepath.ToSlash(filepath.Clean(relative))
		if !safeArchivePath(relative) || clean != relative {
			return errors.New("backup_path_traversal")
		}
		entry, ok := expected[relative]
		if !ok {
			return fmt.Errorf("backup_file_not_manifested: %s", relative)
		}
		if seen[relative] {
			return fmt.Errorf("duplicate_backup_file: %s", relative)
		}
		seen[relative] = true
		target := filepath.Join(temporary, filepath.FromSlash(relative))
		if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		reader, openErr := file.Open()
		if openErr != nil {
			return openErr
		}
		output, createErr := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if createErr != nil {
			reader.Close()
			return createErr
		}
		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(output, hash), io.LimitReader(reader, entry.Size+1))
		reader.Close()
		closeErr := output.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written != entry.Size || hex.EncodeToString(hash.Sum(nil)) != entry.SHA256 {
			return fmt.Errorf("backup_hash_mismatch: %s", relative)
		}
	}
	if len(seen) != len(expected) {
		return errors.New("backup_manifest_file_missing")
	}
	if _, err = os.Stat(filepath.Join(temporary, "course-generator.db")); err != nil {
		return errors.New("backup_database_missing")
	}
	if err = validateDatabase(temporary, destination); err != nil {
		return err
	}
	old := destination + ".previous"
	_ = os.RemoveAll(old)
	if _, statErr := os.Stat(destination); statErr == nil {
		if err = os.Rename(destination, old); err != nil {
			return err
		}
	}
	if err = os.Rename(temporary, destination); err != nil {
		_ = os.Rename(old, destination)
		return err
	}
	return nil
}

// StageRestore validates an archive by restoring it to an isolated sibling
// directory, then copies the original archive to a startup marker. The live
// database is never replaced while it is open.
func StageRestore(archivePath, dataDir string) (string, error) {
	validation := dataDir + ".restore-validation"
	_ = os.RemoveAll(validation)
	if err := Restore(archivePath, validation); err != nil {
		return "", err
	}
	if err := os.RemoveAll(validation); err != nil {
		return "", err
	}
	pending := dataDir + ".pending.cgbak"
	input, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer input.Close()
	output, err := os.CreateTemp(filepath.Dir(pending), ".pending-backup-*")
	if err != nil {
		return "", err
	}
	temporary := output.Name()
	defer os.Remove(temporary)
	if err = output.Chmod(0o600); err != nil {
		output.Close()
		return "", err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err = replaceFile(temporary, pending); err != nil {
		return "", err
	}
	return pending, nil
}

func ApplyPendingRestore(dataDir string) (bool, error) {
	pending := dataDir + ".pending.cgbak"
	if _, err := os.Stat(pending); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := Restore(pending, dataDir); err != nil {
		return false, err
	}
	if err := os.Remove(pending); err != nil {
		return false, err
	}
	return true, nil
}
func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func safeArchivePath(value string) bool {
	if value == "" || strings.ContainsAny(value, `\:`) {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(value))
	native := filepath.FromSlash(value)
	return clean == value && clean != "." && !strings.HasPrefix(clean, "../") && !filepath.IsAbs(native) && filepath.VolumeName(native) == ""
}

func within(root, path string) (bool, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return false, err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return false, err
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false, err
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)), nil
}

func replaceFile(source, destination string) error {
	previous := destination + ".previous"
	_ = os.Remove(previous)
	if _, err := os.Stat(destination); err == nil {
		if err = os.Rename(destination, previous); err != nil {
			return err
		}
	}
	if err := os.Rename(source, destination); err != nil {
		_ = os.Rename(previous, destination)
		return err
	}
	_ = os.Remove(previous)
	return nil
}

func validateDatabase(temporary, finalDestination string) error {
	database, err := store.Open(filepath.Join(temporary, "course-generator.db"))
	if err != nil {
		return fmt.Errorf("backup_database_invalid: %w", err)
	}
	defer database.Close()
	var quickCheck string
	if err = database.DB().QueryRow(`PRAGMA quick_check`).Scan(&quickCheck); err != nil || quickCheck != "ok" {
		return errors.New("backup_database_integrity_failed")
	}
	rows, err := database.DB().Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	if rows.Next() {
		rows.Close()
		return errors.New("backup_database_foreign_key_failed")
	}
	rows.Close()
	for _, item := range []struct {
		query  string
		update string
		folder string
	}{
		{`SELECT id,stored_path,content_hash FROM documents`, `UPDATE documents SET stored_path=? WHERE id=?`, "sources"},
		{`SELECT id,path,content_hash FROM artifacts`, `UPDATE artifacts SET path=? WHERE id=?`, "artifacts"},
	} {
		rows, err = database.DB().Query(item.query)
		if err != nil {
			return err
		}
		type record struct{ id, relative string }
		var records []record
		for rows.Next() {
			var id, storedPath, expectedHash string
			if err = rows.Scan(&id, &storedPath, &expectedHash); err != nil {
				rows.Close()
				return err
			}
			relative, relativeErr := relativeFromFolder(storedPath, item.folder)
			if relativeErr != nil {
				rows.Close()
				return relativeErr
			}
			validationPath := filepath.Join(temporary, filepath.FromSlash(relative))
			actualHash, hashErr := hashFile(validationPath)
			if hashErr != nil || !strings.EqualFold(actualHash, expectedHash) {
				rows.Close()
				return fmt.Errorf("backup_referenced_file_invalid: %s", id)
			}
			records = append(records, record{id: id, relative: relative})
		}
		if err = rows.Close(); err != nil {
			return err
		}
		for _, record := range records {
			finalPath := filepath.Join(finalDestination, filepath.FromSlash(record.relative))
			if _, err = database.DB().Exec(item.update, finalPath, record.id); err != nil {
				return err
			}
		}
	}
	rows, err = database.DB().Query(`SELECT id,asset_path FROM content_units WHERE asset_path IS NOT NULL AND asset_path<>''`)
	if err != nil {
		return err
	}
	type assetRecord struct{ id, relative string }
	var assets []assetRecord
	for rows.Next() {
		var id, assetPath string
		if err = rows.Scan(&id, &assetPath); err != nil {
			rows.Close()
			return err
		}
		relative, relativeErr := relativeFromFolder(assetPath, "sources")
		if relativeErr != nil {
			rows.Close()
			return relativeErr
		}
		info, statErr := os.Stat(filepath.Join(temporary, filepath.FromSlash(relative)))
		if statErr != nil || !info.Mode().IsRegular() {
			rows.Close()
			return fmt.Errorf("backup_content_asset_invalid: %s", id)
		}
		assets = append(assets, assetRecord{id: id, relative: relative})
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, asset := range assets {
		finalPath := filepath.Join(finalDestination, filepath.FromSlash(asset.relative))
		if _, err = database.DB().Exec(`UPDATE content_units SET asset_path=? WHERE id=?`, finalPath, asset.id); err != nil {
			return err
		}
	}
	return nil
}

func relativeFromFolder(path, folder string) (string, error) {
	normalized := filepath.ToSlash(strings.ReplaceAll(path, `\`, "/"))
	parts := strings.Split(normalized, "/")
	for index, part := range parts {
		if part == folder && index < len(parts)-1 {
			return strings.Join(parts[index:], "/"), nil
		}
	}
	return "", fmt.Errorf("backup_reference_outside_data: %s", folder)
}

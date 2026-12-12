package content

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/ocr"
	"github.com/sadbody123/pagedrill/internal/store"
)

type Importer struct {
	root       string
	store      *store.Store
	mu         sync.RWMutex
	ocr        ocr.Runner
	embed      Embedder
	embedCloud bool
}

type Embedder interface {
	Embed(context.Context, []string) ([][]float64, error)
}

func (i *Importer) SetOCRExecutable(path string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if strings.TrimSpace(path) == "" {
		i.ocr = nil
		return
	}
	i.ocr = ocr.Executable{Path: path}
}

func (i *Importer) SetEmbedder(embedder Embedder, cloud bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.embed = embedder
	i.embedCloud = cloud
}

type ImportResult struct {
	Imported    int      `json:"imported"`
	Duplicates  int      `json:"duplicates"`
	Failed      int      `json:"failed"`
	OCRRequired int      `json:"ocr_required"`
	Documents   []string `json:"document_ids"`
	Warnings    []string `json:"warnings,omitempty"`
}

func NewImporter(root string, database *store.Store) *Importer {
	return &Importer{root: root, store: database}
}

func (i *Importer) Import(ctx context.Context, input domain.ImportSourcesInput, progress func(string, int)) (ImportResult, *domain.AppError) {
	paths, err := collectPaths(ctx, input.Paths)
	if err != nil {
		return ImportResult{}, domain.NewError("IMPORT_PATH_INVALID", err.Error(), true, "重新选择资料")
	}
	if len(paths) == 0 {
		return ImportResult{}, domain.NewError("NO_SUPPORTED_DOCUMENTS", "没有找到支持的资料文件", true, "选择 PDF、PPTX、DOCX、Markdown 或 TXT")
	}
	result := ImportResult{}
	for index, path := range paths {
		if ctx.Err() != nil {
			return result, domain.NewError("JOB_CANCELLED", "导入已取消", true, "重新开始导入")
		}
		progress("parsing", 5+(index*85)/len(paths))
		documentID, report, duplicate, importErr := i.importOne(ctx, input.LibraryID, path)
		if importErr != nil {
			result.Failed++
			result.Warnings = append(result.Warnings, filepath.Base(path)+": "+importErr.Error())
			slog.Warn("source import failed", "library_id", input.LibraryID, "source_index", index, "error_code", importErrorCode(importErr))
			continue
		}
		if duplicate {
			result.Duplicates++
			continue
		}
		result.Imported++
		result.OCRRequired += report.OCRRequired
		result.Documents = append(result.Documents, documentID)
	}
	progress("indexed", 95)
	if result.Imported == 0 && result.Duplicates == 0 {
		return result, domain.NewError("IMPORT_FAILED", "资料导入失败", true, "查看文件格式与解析提示")
	}
	return result, nil
}

func importErrorCode(err error) string {
	message := err.Error()
	known := []string{
		"unsupported_document_type", "invalid_office_document_archive", "document_archive_has_too_many_entries",
		"document_archive_path_traversal", "document_archive_expands_too_large", "invalid_office_document_structure",
		"invalid_pdf_document", "document_contains_no_extractable_units", "text_document_too_large", "text_is_not_utf8",
		"office_asset_relationships_missing", "office_unit_has_too_many_assets", "office_asset_missing", "office_asset_too_large",
	}
	for _, code := range known {
		if strings.Contains(message, code) {
			return code
		}
	}
	return "source_io_or_parser_error"
}

func (i *Importer) importOne(ctx context.Context, libraryID, source string) (string, Report, bool, error) {
	hash, err := hashFile(ctx, source)
	if err != nil {
		return "", Report{}, false, err
	}
	if existing, found, lookupErr := i.store.FindDocumentByHash(ctx, libraryID, hash); lookupErr != nil {
		return "", Report{}, false, lookupErr
	} else if found {
		return existing, Report{}, true, nil
	}
	documentID := store.NewID()
	destinationDir := filepath.Join(i.root, "sources", libraryID, hash)
	if err = os.MkdirAll(destinationDir, 0o700); err != nil {
		return "", Report{}, false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(destinationDir)
		}
	}()
	destination := filepath.Join(destinationDir, safeFilename(filepath.Base(source)))
	if err = copyFile(ctx, source, destination); err != nil {
		return "", Report{}, false, err
	}
	units, report, err := Parse(ctx, destination, filepath.Join(destinationDir, "assets"))
	if err != nil {
		return "", report, false, err
	}
	i.mu.RLock()
	ocrRunner, embedder, embedCloud := i.ocr, i.embed, i.embedCloud
	i.mu.RUnlock()
	if report.OCRRequired > 0 && ocrRunner != nil && strings.EqualFold(filepath.Ext(destination), ".pdf") {
		requested := make([]int, 0, report.OCRRequired)
		for _, unit := range units {
			if unit.Status == "ocr_required" {
				if page, ok := unit.Locator["page"].(int); ok {
					requested = append(requested, page)
				}
			}
		}
		recognized, recognizeErr := ocrRunner.Recognize(ctx, destination, requested)
		if recognizeErr == nil {
			byPage := map[int]ocr.Page{}
			for _, page := range recognized {
				byPage[page.Page] = page
			}
			for index := range units {
				page, ok := units[index].Locator["page"].(int)
				result, found := byPage[page]
				if !ok || !found {
					continue
				}
				units[index].Body = result.Text
				if result.Heading != "" {
					units[index].Heading = result.Heading
				}
				units[index].Quality = result.Confidence
				units[index].Status = "ready"
				report.OCRRequired--
			}
			report.Parser += "+ocr-v1"
		} else {
			slog.Warn("ocr recognition failed", "document_id", documentID, "page_count", len(requested), "error", recognizeErr)
		}
	}
	report.CharacterCount = 0
	for _, unit := range units {
		report.CharacterCount += len([]rune(unit.Body))
	}
	records := make([]store.ContentUnitRecord, 0, len(units))
	for _, unit := range units {
		records = append(records, store.ContentUnitRecord{Heading: unit.Heading, Body: unit.Body, UnitType: unit.UnitType, Locator: unit.Locator, AssetPath: unit.AssetPath, Quality: unit.Quality, Status: unit.Status})
	}
	if embedder != nil {
		allowed := true
		if embedCloud {
			library, libraryErr := i.store.GetLibrary(ctx, libraryID)
			allowed = libraryErr == nil && library.CloudProcessingAllowed
		}
		if allowed {
			if embedErr := i.embedRecords(ctx, embedder, records); embedErr != nil {
				slog.Warn("document embedding failed; lexical index retained", "document_id", documentID, "error", embedErr)
			}
		}
	}
	document := store.DocumentRecord{ID: documentID, LibraryID: libraryID, Title: strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)), OriginalPath: source, StoredPath: destination, MediaType: mediaType(source), ContentHash: hash, Status: documentStatus(report), ParseReport: report, CreatedAt: time.Now().UTC()}
	if err = i.store.SaveDocument(ctx, document, records); err != nil {
		return "", report, false, err
	}
	committed = true
	return documentID, report, false, nil
}

func (i *Importer) embedRecords(ctx context.Context, embedder Embedder, records []store.ContentUnitRecord) error {
	const batchSize = 32
	for start := 0; start < len(records); start += batchSize {
		end := start + batchSize
		if end > len(records) {
			end = len(records)
		}
		texts := make([]string, 0, end-start)
		positions := make([]int, 0, end-start)
		for index := start; index < end; index++ {
			if records[index].Status == "ready" && records[index].Body != "" {
				texts = append(texts, records[index].Body)
				positions = append(positions, index)
			}
		}
		if len(texts) == 0 {
			continue
		}
		vectors, err := embedder.Embed(ctx, texts)
		if err != nil {
			return err
		}
		if len(vectors) != len(positions) {
			return fmt.Errorf("embedding count mismatch: got %d, want %d", len(vectors), len(positions))
		}
		for index, position := range positions {
			if len(vectors[index]) == 0 {
				return fmt.Errorf("empty embedding at batch position %d", index)
			}
			records[position].Embedding = vectors[index]
		}
	}
	return nil
}

func collectPaths(ctx context.Context, inputs []string) ([]string, error) {
	seen := map[string]bool{}
	var result []string
	for _, input := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		absolute, err := filepath.Abs(input)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(absolute)
		if err != nil {
			return nil, fmt.Errorf("找不到 %s", input)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("不导入符号链接 %s", input)
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("不是普通文件 %s", input)
			}
			if info.Size() > MaxSourceBytes {
				return nil, fmt.Errorf("文件超过 2 GiB 安全上限 %s", input)
			}
			if Supported(absolute) && !seen[absolute] {
				seen[absolute] = true
				result = append(result, absolute)
				if len(result) > MaxImportFiles {
					return nil, fmt.Errorf("单次导入文件数超过 %d", MaxImportFiles)
				}
			}
			continue
		}
		err = filepath.WalkDir(absolute, func(path string, entry os.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.IsDir() && entry.Type().IsRegular() && Supported(path) && !seen[path] {
				info, infoErr := entry.Info()
				if infoErr != nil {
					return infoErr
				}
				if info.Size() > MaxSourceBytes {
					return fmt.Errorf("文件超过 2 GiB 安全上限 %s", path)
				}
				seen[path] = true
				result = append(result, path)
				if len(result) > MaxImportFiles {
					return fmt.Errorf("单次导入文件数超过 %d", MaxImportFiles)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(result)
	return result, nil
}

func hashFile(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	buffer := make([]byte, 1024*1024)
	for {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		count, readErr := file.Read(buffer)
		if count > 0 {
			if _, err = hash.Write(buffer[:count]); err != nil {
				return "", err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func copyFile(ctx context.Context, source, destination string) (err error) {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		closeErr := output.Close()
		if err == nil && closeErr != nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(destination)
		}
	}()
	buffer := make([]byte, 1024*1024)
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		count, readErr := input.Read(buffer)
		if count > 0 {
			if _, err = output.Write(buffer[:count]); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err = output.Sync(); err != nil {
		return err
	}
	return nil
}

func safeFilename(value string) string {
	value = filepath.Base(value)
	value = strings.Map(func(char rune) rune {
		if strings.ContainsRune(`<>:"/\\|?*`, char) || char < 32 {
			return '_'
		}
		return char
	}, value)
	value = strings.Trim(value, " .")
	if value == "" {
		return "document"
	}
	return value
}
func mediaType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "application/pdf"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".md", ".markdown":
		return "text/markdown"
	default:
		return "text/plain"
	}
}
func documentStatus(report Report) string {
	if report.OCRRequired == report.UnitCount {
		return "ocr_required"
	}
	if report.OCRRequired > 0 {
		return "ready_with_warnings"
	}
	return "ready"
}

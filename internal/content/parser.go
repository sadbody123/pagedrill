package content

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const (
	MaxArchiveEntries = 10000
	MaxExpandedBytes  = 250 << 20
	MaxTextBytes      = 128 << 20
	MaxSourceBytes    = int64(2 << 30)
	MaxImportFiles    = 10000
	MaxUnitCharacters = 6000
	UnitOverlap       = 300
	MaxAssetsPerUnit  = 100
)

var supported = map[string]bool{
	".pdf": true, ".pptx": true, ".docx": true,
	".md": true, ".markdown": true, ".txt": true,
}

type Unit struct {
	Heading   string         `json:"heading"`
	Body      string         `json:"body"`
	UnitType  string         `json:"unit_type"`
	Locator   map[string]any `json:"locator"`
	AssetPath string         `json:"asset_path,omitempty"`
	Quality   float64        `json:"quality"`
	Status    string         `json:"status"`
}

type Report struct {
	Parser         string `json:"parser"`
	UnitCount      int    `json:"unit_count"`
	CharacterCount int    `json:"character_count"`
	OCRRequired    int    `json:"ocr_required"`
}

func Supported(path string) bool { return supported[strings.ToLower(filepath.Ext(path))] }

func Parse(ctx context.Context, path, assetDir string) ([]Unit, Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, Report{}, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !supported[ext] {
		return nil, Report{}, fmt.Errorf("unsupported_document_type: %s", ext)
	}
	var units []Unit
	var parser string
	var err error
	switch ext {
	case ".txt", ".md", ".markdown":
		parser, units = "text-v1", nil
		units, err = parseText(path)
	case ".docx":
		parser = "ooxml-docx-v1"
		units, err = parseDOCX(ctx, path, assetDir)
	case ".pptx":
		parser = "ooxml-pptx-v1"
		units, err = parsePPTX(ctx, path, assetDir)
	case ".pdf":
		parser = "go-pdf-v1"
		units, err = parsePDF(ctx, path)
	}
	if err != nil {
		return nil, Report{Parser: parser}, err
	}
	units = chunk(units)
	report := Report{Parser: parser, UnitCount: len(units)}
	for _, unit := range units {
		report.CharacterCount += utf8.RuneCountInString(unit.Body)
		if unit.Status == "ocr_required" {
			report.OCRRequired++
		}
	}
	if len(units) == 0 {
		return nil, report, errors.New("document_contains_no_extractable_units")
	}
	return units, report, nil
}

func parseText(path string) ([]Unit, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, MaxTextBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxTextBytes {
		return nil, errors.New("text_document_too_large")
	}
	if !utf8.Valid(raw) {
		return nil, errors.New("text_is_not_utf8")
	}
	parts := regexp.MustCompile(`\r?\n\s*\r?\n`).Split(string(raw), -1)
	heading := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	result := make([]Unit, 0, len(parts))
	for index, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lines := strings.Split(part, "\n")
		if strings.HasPrefix(strings.TrimSpace(lines[0]), "#") {
			heading = strings.Trim(strings.TrimSpace(lines[0]), "# ")
			part = strings.TrimSpace(strings.Join(lines[1:], "\n"))
		}
		if part != "" {
			result = append(result, readyUnit(heading, part, "text", map[string]any{"paragraph": index + 1}))
		}
	}
	return result, nil
}

func openOffice(path, required string) (*zip.ReadCloser, map[string]*zip.File, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, errors.New("invalid_office_document_archive")
	}
	if len(archive.File) > MaxArchiveEntries {
		archive.Close()
		return nil, nil, errors.New("document_archive_has_too_many_entries")
	}
	files := make(map[string]*zip.File, len(archive.File))
	var expanded uint64
	for _, file := range archive.File {
		name := filepath.ToSlash(file.Name)
		clean := filepath.ToSlash(filepath.Clean(name))
		if strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || clean != name {
			archive.Close()
			return nil, nil, errors.New("document_archive_path_traversal")
		}
		expanded += file.UncompressedSize64
		if expanded > MaxExpandedBytes {
			archive.Close()
			return nil, nil, errors.New("document_archive_expands_too_large")
		}
		files[name] = file
	}
	if files[required] == nil {
		archive.Close()
		return nil, nil, errors.New("invalid_office_document_structure")
	}
	return archive, files, nil
}

type xmlText struct {
	Style string
	Text  string
}

func readXMLText(file *zip.File) ([]xmlText, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(io.LimitReader(reader, int64(MaxExpandedBytes)))
	var result []xmlText
	var paragraph strings.Builder
	style := ""
	insideText := false
	for {
		token, decodeErr := decoder.Token()
		if errors.Is(decodeErr, io.EOF) {
			break
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		switch value := token.(type) {
		case xml.StartElement:
			if value.Name.Local == "pStyle" {
				for _, attr := range value.Attr {
					if attr.Name.Local == "val" {
						style = attr.Value
					}
				}
			}
			insideText = value.Name.Local == "t"
			if value.Name.Local == "tab" {
				paragraph.WriteByte('\t')
			}
			if value.Name.Local == "br" {
				paragraph.WriteByte('\n')
			}
		case xml.CharData:
			if insideText {
				paragraph.Write([]byte(value))
			}
		case xml.EndElement:
			if value.Name.Local == "t" {
				insideText = false
			}
			if value.Name.Local == "p" {
				text := strings.TrimSpace(paragraph.String())
				if text != "" {
					result = append(result, xmlText{Style: style, Text: text})
				}
				paragraph.Reset()
				style = ""
			}
		}
	}
	return result, nil
}

func parseDOCX(ctx context.Context, path, assetDir string) ([]Unit, error) {
	archive, files, err := openOffice(path, "word/document.xml")
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	paragraphs, err := readXMLText(files["word/document.xml"])
	if err != nil {
		return nil, err
	}
	heading := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var buffer []string
	var result []Unit
	section := 1
	flush := func() {
		if len(buffer) == 0 {
			return
		}
		result = append(result, readyUnit(heading, strings.Join(buffer, "\n"), "section", map[string]any{"section": section}))
		section++
		buffer = nil
	}
	for _, paragraph := range paragraphs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(strings.ToLower(paragraph.Style), "heading") {
			flush()
			heading = paragraph.Text
		} else {
			buffer = append(buffer, paragraph.Text)
		}
	}
	flush()
	assets, assetErr := extractLinkedAssets(files, "word/document.xml", assetDir, "document")
	if assetErr != nil {
		return nil, assetErr
	}
	if len(result) == 0 && len(assets) > 0 {
		result = append(result, Unit{Heading: heading, UnitType: "section", Locator: map[string]any{"section": 1}, Quality: 0, Status: "ocr_required"})
	}
	if len(result) > 0 && len(assets) > 0 {
		result[0].AssetPath = assets[0]
		result[0].Locator["assets"] = relativeAssetPaths(assets)
	}
	return result, nil
}

var slidePattern = regexp.MustCompile(`^ppt/slides/slide(\d+)\.xml$`)

func parsePPTX(ctx context.Context, path, assetDir string) ([]Unit, error) {
	archive, files, err := openOffice(path, "ppt/presentation.xml")
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	type slideFile struct {
		number int
		name   string
		file   *zip.File
	}
	var slides []slideFile
	for name, file := range files {
		match := slidePattern.FindStringSubmatch(name)
		if len(match) == 2 {
			number, _ := strconv.Atoi(match[1])
			slides = append(slides, slideFile{number, name, file})
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].number < slides[j].number })
	result := make([]Unit, 0, len(slides))
	for _, slide := range slides {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		paragraphs, parseErr := readXMLText(slide.file)
		if parseErr != nil {
			return nil, parseErr
		}
		var lines []string
		for _, paragraph := range paragraphs {
			lines = append(lines, paragraph.Text)
		}
		if notes := files[fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", slide.number)]; notes != nil {
			noteParagraphs, noteErr := readXMLText(notes)
			if noteErr != nil {
				return nil, fmt.Errorf("invalid_slide_notes_%d: %w", slide.number, noteErr)
			}
			for _, paragraph := range noteParagraphs {
				lines = append(lines, paragraph.Text)
			}
		}
		body := strings.TrimSpace(strings.Join(lines, "\n"))
		assets, assetErr := extractLinkedAssets(files, slide.name, assetDir, fmt.Sprintf("slide-%d", slide.number))
		if assetErr != nil {
			return nil, assetErr
		}
		if body == "" && len(assets) == 0 {
			continue
		}
		heading := fmt.Sprintf("Slide %d", slide.number)
		if len(lines) > 0 {
			heading = truncate(lines[0], 200)
		}
		locator := map[string]any{"slide": slide.number}
		if len(assets) > 0 {
			locator["assets"] = relativeAssetPaths(assets)
		}
		unit := readyUnit(heading, body, "slide", locator)
		if len(assets) > 0 {
			unit.AssetPath = assets[0]
		}
		if body == "" {
			unit.Status = "ocr_required"
		}
		result = append(result, unit)
	}
	return result, nil
}

type officeRelationship struct {
	ID         string `xml:"Id,attr"`
	Target     string `xml:"Target,attr"`
	TargetMode string `xml:"TargetMode,attr"`
}

type officeRelationships struct {
	Items []officeRelationship `xml:"Relationship"`
}

func extractLinkedAssets(files map[string]*zip.File, sourceName, assetDir, stem string) ([]string, error) {
	if assetDir == "" {
		return nil, nil
	}
	embedded, err := embeddedRelationshipIDs(files[sourceName])
	if err != nil || len(embedded) == 0 {
		return nil, err
	}
	relsName := filepath.ToSlash(filepath.Join(filepath.Dir(sourceName), "_rels", filepath.Base(sourceName)+".rels"))
	relsFile := files[relsName]
	if relsFile == nil {
		return nil, errors.New("office_asset_relationships_missing")
	}
	rels, err := readRelationships(relsFile)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]officeRelationship, len(rels))
	for _, relationship := range rels {
		byID[relationship.ID] = relationship
	}
	if len(embedded) > MaxAssetsPerUnit {
		return nil, errors.New("office_unit_has_too_many_assets")
	}
	if err = os.MkdirAll(assetDir, 0o700); err != nil {
		return nil, err
	}
	result := make([]string, 0, len(embedded))
	seen := map[string]bool{}
	for _, relationshipID := range embedded {
		relationship, ok := byID[relationshipID]
		if !ok || strings.EqualFold(relationship.TargetMode, "External") {
			continue
		}
		target := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(sourceName), filepath.FromSlash(relationship.Target))))
		if strings.HasPrefix(target, "../") || !isImage(target) || seen[target] {
			continue
		}
		asset := files[target]
		if asset == nil {
			return nil, fmt.Errorf("office_asset_missing: %s", target)
		}
		seen[target] = true
		destination := filepath.Join(assetDir, fmt.Sprintf("%s-%d%s", stem, len(result)+1, strings.ToLower(filepath.Ext(asset.Name))))
		if err = extractAsset(asset, destination); err != nil {
			return nil, err
		}
		result = append(result, destination)
	}
	return result, nil
}

func embeddedRelationshipIDs(file *zip.File) ([]string, error) {
	if file == nil {
		return nil, errors.New("office_source_missing")
	}
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(io.LimitReader(reader, int64(MaxExpandedBytes)))
	var result []string
	for {
		token, decodeErr := decoder.Token()
		if errors.Is(decodeErr, io.EOF) {
			break
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "blip" {
			continue
		}
		for _, attribute := range start.Attr {
			if attribute.Name.Local == "embed" && attribute.Value != "" {
				result = append(result, attribute.Value)
			}
		}
	}
	return result, nil
}

func readRelationships(file *zip.File) ([]officeRelationship, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var relationships officeRelationships
	decoder := xml.NewDecoder(io.LimitReader(reader, int64(MaxExpandedBytes)))
	if err = decoder.Decode(&relationships); err != nil {
		return nil, err
	}
	return relationships.Items, nil
}

func extractAsset(file *zip.File, destination string) error {
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(output, io.LimitReader(reader, (25<<20)+1))
	closeErr := output.Close()
	if copyErr != nil || closeErr != nil || written > 25<<20 {
		_ = os.Remove(destination)
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return errors.New("office_asset_too_large")
	}
	return nil
}

func relativeAssetPaths(paths []string) []string {
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		result = append(result, filepath.ToSlash(filepath.Join("assets", filepath.Base(path))))
	}
	return result
}

func isImage(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".tif", ".tiff", ".svg", ".emf", ".wmf":
		return true
	default:
		return false
	}
}

func parsePDF(ctx context.Context, path string) ([]Unit, error) {
	file, reader, err := pdf.Open(path)
	if err != nil {
		return nil, errors.New("invalid_pdf_document")
	}
	defer file.Close()
	result := make([]Unit, 0, reader.NumPage())
	for number := 1; number <= reader.NumPage(); number++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page := reader.Page(number)
		var lines []string
		if !page.V.IsNull() && page.V.Key("Contents").Kind() != pdf.Null {
			rows, rowErr := page.GetTextByRow()
			if rowErr == nil {
				for _, row := range rows {
					var line strings.Builder
					for _, word := range row.Content {
						line.WriteString(word.S)
					}
					if text := strings.TrimSpace(line.String()); text != "" {
						lines = append(lines, text)
					}
				}
			}
		}
		body := strings.TrimSpace(strings.Join(lines, "\n"))
		quality := textQuality(body)
		status := "ready"
		if utf8.RuneCountInString(body) < 40 || quality < 0.80 {
			status = "ocr_required"
		}
		heading := fmt.Sprintf("Page %d", number)
		if len(lines) > 0 {
			heading = truncate(lines[0], 200)
		}
		result = append(result, Unit{Heading: heading, Body: body, UnitType: "page", Locator: map[string]any{"page": number}, Quality: quality, Status: status})
	}
	return result, nil
}

func textQuality(value string) float64 {
	total, valid := 0, 0
	for _, char := range value {
		if unicode.IsSpace(char) {
			continue
		}
		total++
		if char != unicode.ReplacementChar && unicode.IsPrint(char) {
			valid++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(valid) / float64(total)
}

func readyUnit(heading, body, unitType string, locator map[string]any) Unit {
	return Unit{Heading: heading, Body: body, UnitType: unitType, Locator: locator, Quality: textQuality(body), Status: "ready"}
}

func chunk(units []Unit) []Unit {
	var result []Unit
	for _, unit := range units {
		runes := []rune(strings.TrimSpace(unit.Body))
		if len(runes) <= MaxUnitCharacters || unit.Status == "ocr_required" {
			result = append(result, unit)
			continue
		}
		for start, index := 0, 1; start < len(runes); index++ {
			end := start + MaxUnitCharacters
			if end > len(runes) {
				end = len(runes)
			}
			part := unit
			part.Body = strings.TrimSpace(string(runes[start:end]))
			part.Locator = cloneLocator(unit.Locator)
			part.Locator["chunk"] = index
			result = append(result, part)
			if end == len(runes) {
				break
			}
			start = end - UnitOverlap
		}
	}
	return result
}

func cloneLocator(source map[string]any) map[string]any {
	result := make(map[string]any, len(source)+1)
	for key, value := range source {
		result[key] = value
	}
	return result
}
func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) > max {
		runes = runes[:max]
	}
	return string(runes)
}

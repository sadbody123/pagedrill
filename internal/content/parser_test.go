package content

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMarkdownPreservesHeadings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lesson.md")
	if err := os.WriteFile(path, []byte("# 向量检索\n\n词法召回提供稳定基线。\n\n## 融合\n\nRRF 合并多路排名。"), 0o600); err != nil {
		t.Fatal(err)
	}
	units, report, err := Parse(context.Background(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 2 || units[0].Heading != "向量检索" || units[1].Heading != "融合" {
		t.Fatalf("unexpected units: %#v", units)
	}
	if report.CharacterCount == 0 || report.OCRRequired != 0 {
		t.Fatalf("unexpected report: %#v", report)
	}
}

func TestParsePPTXReadsSlideAndRejectsTraversal(t *testing.T) {
	valid := filepath.Join(t.TempDir(), "lesson.pptx")
	writeZip(t, valid, map[string]string{
		"ppt/presentation.xml":             "<p:presentation xmlns:p=\"p\"/>",
		"ppt/slides/slide1.xml":            `<p:sld xmlns:p="p" xmlns:a="a" xmlns:r="r"><a:p><a:r><a:t>梯度下降</a:t></a:r></a:p><a:p><a:r><a:t>沿负梯度更新参数</a:t></a:r></a:p><a:blip r:embed="rId2"/></p:sld>`,
		"ppt/slides/_rels/slide1.xml.rels": `<Relationships><Relationship Id="rId2" Target="../media/image1.png"/></Relationships>`,
		"ppt/notesSlides/notesSlide1.xml":  `<p:notes xmlns:p="p" xmlns:a="a"><a:p><a:r><a:t>讲者备注：学习率过大会震荡</a:t></a:r></a:p></p:notes>`,
		"ppt/media/image1.png":             "image-bytes",
	})
	units, _, err := Parse(context.Background(), valid, filepath.Join(t.TempDir(), "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Heading != "梯度下降" || !strings.Contains(units[0].Body, "负梯度") || !strings.Contains(units[0].Body, "讲者备注") {
		t.Fatalf("unexpected slide: %#v", units)
	}
	if units[0].AssetPath == "" {
		t.Fatalf("slide image was not preserved: %#v", units[0])
	}
	if _, err = os.Stat(units[0].AssetPath); err != nil {
		t.Fatal(err)
	}
	assets, ok := units[0].Locator["assets"].([]string)
	if !ok || len(assets) != 1 || assets[0] != "assets/slide-1-1.png" {
		t.Fatalf("unexpected asset manifest: %#v", units[0].Locator)
	}

	invalid := filepath.Join(t.TempDir(), "invalid.docx")
	writeZip(t, invalid, map[string]string{"word/document.xml": "<w:document xmlns:w=\"w\"/>", "../escape.txt": "bad"})
	if _, _, err = Parse(context.Background(), invalid, ""); err == nil || !strings.Contains(err.Error(), "path_traversal") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
}

func TestParseDOCXPreservesHeadingTableFormulaAndImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lesson.docx")
	writeZip(t, path, map[string]string{
		"word/document.xml":            `<w:document xmlns:w="w" xmlns:m="m" xmlns:a="a" xmlns:r="r"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>线性代数</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>矩阵</w:t></w:r></w:p></w:tc><w:tc><w:p><m:oMath><m:r><m:t>Ax=b</m:t></m:r></m:oMath></w:p></w:tc></w:tr></w:tbl><w:p><a:blip r:embed="rId7"/></w:p></w:body></w:document>`,
		"word/_rels/document.xml.rels": `<Relationships><Relationship Id="rId7" Target="media/diagram.png"/></Relationships>`,
		"word/media/diagram.png":       "image-bytes",
	})
	units, _, err := Parse(context.Background(), path, filepath.Join(t.TempDir(), "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Heading != "线性代数" || !strings.Contains(units[0].Body, "矩阵") || !strings.Contains(units[0].Body, "Ax=b") {
		t.Fatalf("DOCX structure was not preserved: %#v", units)
	}
	if units[0].AssetPath == "" {
		t.Fatal("DOCX image was not extracted")
	}
}

func TestBlankPDFIsKeptForOCR(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scan.pdf")
	writeBlankPDF(t, path)
	units, report, err := Parse(context.Background(), path, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Status != "ocr_required" || units[0].Locator["page"] != 1 || report.OCRRequired != 1 {
		t.Fatalf("blank PDF page was not retained for OCR: %#v %#v", units, report)
	}
}

func TestOfficeParserRejectsMalformedEntityAndExpansionMetadata(t *testing.T) {
	root := t.TempDir()
	malformed := filepath.Join(root, "entity.docx")
	writeZip(t, malformed, map[string]string{
		"word/document.xml": `<!DOCTYPE x [<!ENTITY secret SYSTEM "file:///etc/passwd">]><w:document xmlns:w="w"><w:p><w:r><w:t>&secret;</w:t></w:r></w:p></w:document>`,
	})
	if _, _, err := Parse(context.Background(), malformed, ""); err == nil {
		t.Fatal("XML entity payload was accepted")
	}

	expanded := filepath.Join(root, "expanded.docx")
	writeZip(t, expanded, map[string]string{"word/document.xml": `<w:document xmlns:w="w"/>`})
	raw, err := os.ReadFile(expanded)
	if err != nil {
		t.Fatal(err)
	}
	signature := []byte{'P', 'K', 1, 2}
	index := bytesIndex(raw, signature)
	if index < 0 || index+28 > len(raw) {
		t.Fatal("ZIP central directory not found")
	}
	binary.LittleEndian.PutUint32(raw[index+24:index+28], uint32(MaxExpandedBytes+1))
	if err = os.WriteFile(expanded, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Parse(context.Background(), expanded, ""); err == nil || !strings.Contains(err.Error(), "expands_too_large") {
		t.Fatalf("expected expansion rejection, got %v", err)
	}
}

func TestOfficeParserRejectsDamagedArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "damaged.pptx")
	if err := os.WriteFile(path, []byte("not-a-zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Parse(context.Background(), path, ""); err == nil || !strings.Contains(err.Error(), "invalid_office_document_archive") {
		t.Fatalf("expected damaged archive rejection, got %v", err)
	}
}

func FuzzParseOfficeArchive(f *testing.F) {
	f.Add([]byte("not-a-zip"), ".docx")
	f.Add([]byte("PK\x03\x04"), ".pptx")
	f.Fuzz(func(t *testing.T, raw []byte, extension string) {
		if extension != ".docx" && extension != ".pptx" {
			extension = ".docx"
		}
		path := filepath.Join(t.TempDir(), "fuzz"+extension)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, _ = Parse(context.Background(), path, filepath.Join(t.TempDir(), "assets"))
	})
}

func bytesIndex(value, pattern []byte) int {
	for start := 0; start+len(pattern) <= len(value); start++ {
		matched := true
		for offset := range pattern {
			if value[start+offset] != pattern[offset] {
				matched = false
				break
			}
		}
		if matched {
			return start
		}
	}
	return -1
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	output, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(output)
	for name, body := range files {
		writer, createErr := archive.Create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, createErr = writer.Write([]byte(body)); createErr != nil {
			t.Fatal(createErr)
		}
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err = output.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeBlankPDF(t *testing.T, path string) {
	t.Helper()
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R >>",
		"<< /Length 0 >>\nstream\n\nendstream",
	}
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = output.Len()
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for index := 1; index <= len(objects); index++ {
		fmt.Fprintf(&output, "%010d 00000 n \n", offsets[index])
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	if err := os.WriteFile(path, output.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

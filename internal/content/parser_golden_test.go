package content

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseGoldenDocumentsKeepLocatorsQualityAndHashes(t *testing.T) {
	root := t.TempDir()
	chinese := "梯度下降通过负梯度更新参数，学习率控制每一次迭代的步长、方向和最终收敛速度。请记住这一点。"
	english := "Gradient descent updates parameters along the negative gradient. Formula f(x)=x^2."
	pdfPath := filepath.Join(root, "lesson.pdf")
	writeTextPDF(t, pdfPath, []string{chinese, english, "??", ""})
	units, report, err := Parse(context.Background(), pdfPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 4 || report.OCRRequired != 2 {
		t.Fatalf("unexpected PDF units: %#v %#v", units, report)
	}
	assertReadyPage(t, units[0], 1, chinese)
	assertReadyPage(t, units[1], 2, "negative gradient")
	if !strings.Contains(units[1].Body, "f(x)=x^2") {
		t.Fatalf("formula text was dropped: %s", units[1].Body)
	}
	if units[2].Status != "ocr_required" || units[2].Locator["page"] != 3 || units[2].Quality >= 0.80 && len([]rune(units[2].Body)) >= 40 {
		t.Fatalf("garbled page was treated as readable: %#v", units[2])
	}
	if units[3].Status != "ocr_required" || units[3].Locator["page"] != 4 || units[3].Body != "" {
		t.Fatalf("scan page was not retained: %#v", units[3])
	}

	pptxPath := filepath.Join(root, "lesson.pptx")
	writeZip(t, pptxPath, map[string]string{
		"ppt/presentation.xml":             "<p:presentation xmlns:p=\"p\"/>",
		"ppt/slides/slide1.xml":            `<p:sld xmlns:a="a"><a:p><a:r><a:t>矩阵</a:t></a:r></a:p><a:p><a:r><a:t>Ax=b</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml":            `<p:sld xmlns:a="a" xmlns:r="r"><a:p><a:r><a:t>示意图</a:t></a:r></a:p><a:blip r:embed="rId2"/></p:sld>`,
		"ppt/slides/_rels/slide2.xml.rels": `<Relationships><Relationship Id="rId2" Target="../media/image1.png"/></Relationships>`,
		"ppt/notesSlides/notesSlide2.xml":  `<p:notes xmlns:a="a"><a:p><a:r><a:t>备注：看原图</a:t></a:r></a:p></p:notes>`,
		"ppt/media/image1.png":             "image-bytes",
		"ppt/slides/slide3.xml":            `<p:sld xmlns:a="a" xmlns:r="r"><a:blip r:embed="rId2"/></p:sld>`,
		"ppt/slides/_rels/slide3.xml.rels": `<Relationships><Relationship Id="rId2" Target="../media/image1.png"/></Relationships>`,
	})
	slides, _, err := Parse(context.Background(), pptxPath, filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	if len(slides) != 3 || slides[0].Locator["slide"] != 1 || !strings.Contains(slides[0].Body, "Ax=b") {
		t.Fatalf("slide table and formula were not preserved: %#v", slides)
	}
	if slides[1].Locator["slide"] != 2 || !strings.Contains(slides[1].Body, "备注") || slides[1].AssetPath == "" {
		t.Fatalf("slide notes or image missing: %#v", slides[1])
	}
	if slides[2].Status != "ocr_required" || slides[2].Locator["slide"] != 3 {
		t.Fatalf("image-only slide was discarded: %#v", slides[2])
	}

	docxPath := filepath.Join(root, "lesson.docx")
	writeZip(t, docxPath, map[string]string{
		"word/document.xml": `<w:document xmlns:w="w" xmlns:m="m"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Linear algebra</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>matrix</w:t></w:r></w:p></w:tc><w:tc><w:p><m:oMath><m:r><m:t>Ax=b</m:t></m:r></m:oMath></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
	})
	sections, _, err := Parse(context.Background(), docxPath, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(sections) != 1 || sections[0].Heading != "Linear algebra" || sections[0].Locator["section"] != 1 || !strings.Contains(sections[0].Body, "matrix") || !strings.Contains(sections[0].Body, "Ax=b") {
		t.Fatalf("DOCX golden section mismatch: %#v", sections)
	}
}

func TestParserRejectsHostileOfficeAndOversizedText(t *testing.T) {
	root := t.TempDir()
	bomb := filepath.Join(root, "bomb.docx")
	writeZip(t, bomb, map[string]string{"word/document.xml": `<w:document xmlns:w="w"><w:p><w:r><w:t>short</w:t></w:r></w:p></w:document>`})
	raw, err := os.ReadFile(bomb)
	if err != nil {
		t.Fatal(err)
	}
	signature := []byte{'P', 'K', 1, 2}
	index := bytesIndex(raw, signature)
	if index < 0 {
		t.Fatal("central directory missing")
	}
	binaryPutUint32(raw[index+24:index+28], uint32(MaxExpandedBytes+1))
	if err = os.WriteFile(bomb, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Parse(context.Background(), bomb, ""); err == nil || !strings.Contains(err.Error(), "expands_too_large") {
		t.Fatalf("compression bomb accepted: %v", err)
	}

	crowded := filepath.Join(root, "crowded.docx")
	files := map[string]string{"word/document.xml": `<w:document xmlns:w="w"><w:p><w:r><w:t>ok</w:t></w:r></w:p></w:document>`}
	for index := 0; index < MaxArchiveEntries; index++ {
		files[fmt.Sprintf("word/extra/%d.xml", index)] = "<x/>"
	}
	writeZip(t, crowded, files)
	if _, _, err = Parse(context.Background(), crowded, ""); err == nil || !strings.Contains(err.Error(), "too_many_entries") {
		t.Fatalf("entry bomb accepted: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	textPath := filepath.Join(root, "lesson.txt")
	if err = os.WriteFile(textPath, []byte("梯度下降通过负梯度更新参数，学习率控制步长。"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Parse(cancelled, textPath, ""); err == nil {
		t.Fatal("cancelled parse continued")
	}

	huge := filepath.Join(root, "huge.txt")
	file, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(bytes.Repeat([]byte("a"), 1024)); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err = file.Truncate(int64(MaxTextBytes) + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
	if _, _, err = Parse(context.Background(), huge, ""); err == nil || !strings.Contains(err.Error(), "text_document_too_large") {
		t.Fatalf("oversized text accepted: %v", err)
	}
}

func FuzzParsePDF(f *testing.F) {
	f.Add([]byte("%PDF-1.4\n"))
	f.Add([]byte("not a pdf"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 256<<10 {
			raw = raw[:256<<10]
		}
		path := filepath.Join(t.TempDir(), "fuzz.pdf")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _, _ = Parse(ctx, path, filepath.Join(t.TempDir(), "assets"))
	})
}

func assertReadyPage(t *testing.T, unit Unit, page int, fragment string) {
	t.Helper()
	if unit.Status != "ready" || unit.Locator["page"] != page || unit.Quality < 0.80 || !strings.Contains(unit.Body, fragment) {
		t.Fatalf("page %d was not extracted: %#v", page, unit)
	}
	digest := sha256.Sum256([]byte(unit.Body))
	if hex.EncodeToString(digest[:]) == "" {
		t.Fatal("excerpt hash was empty")
	}
}

func writeTextPDF(t *testing.T, path string, pages []string) {
	t.Helper()
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
	}
	kids := make([]string, 0, len(pages))
	for _, page := range pages {
		stream := "BT\n1 0 0 1 72 700 Tm\n" + pdfLiteral(page) + " Tj\nET\n"
		contentID := len(objects) + 2
		pageID := len(objects) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", pageID))
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R >>", contentID))
		objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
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

func pdfLiteral(value string) string {
	var builder strings.Builder
	builder.WriteByte('(')
	for index := 0; index < len(value); index++ {
		switch value[index] {
		case '(', ')', '\\':
			builder.WriteByte('\\')
		}
		builder.WriteByte(value[index])
	}
	builder.WriteByte(')')
	return builder.String()
}

func binaryPutUint32(target []byte, value uint32) {
	target[0] = byte(value)
	target[1] = byte(value >> 8)
	target[2] = byte(value >> 16)
	target[3] = byte(value >> 24)
}

package pptx

import (
	"archive/zip"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteCreatesEditableWidescreenDeck(t *testing.T) {
	path := os.Getenv("COURSE_GENERATOR_PPTX_FIXTURE")
	if path == "" {
		path = filepath.Join(t.TempDir(), "course.pptx")
	}
	imagePath := filepath.Join(t.TempDir(), "evidence.png")
	imageFile, err := os.Create(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	pixels := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			pixels.Set(x, y, color.RGBA{R: uint8(x * 50), G: uint8(y * 50), B: 120, A: 255})
		}
	}
	if err = png.Encode(imageFile, pixels); err != nil {
		imageFile.Close()
		t.Fatal(err)
	}
	if err = imageFile.Close(); err != nil {
		t.Fatal(err)
	}
	err = Write(path, Deck{Title: "梯度下降", Subtitle: "个性化学习路线", Slides: []Slide{{Title: "核心概念", Body: []string{"沿负梯度更新参数"}, Source: "讲义第 3 页", ImagePath: imagePath}}})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	files := map[string]bool{}
	var presentation, slide, relationships string
	for _, file := range archive.File {
		files[file.Name] = true
		reader, _ := file.Open()
		if file.Name == "ppt/presentation.xml" || file.Name == "ppt/slides/slide2.xml" || file.Name == "ppt/slides/_rels/slide2.xml.rels" {
			data, _ := io.ReadAll(reader)
			if file.Name == "ppt/presentation.xml" {
				presentation = string(data)
			} else if file.Name == "ppt/slides/slide2.xml" {
				slide = string(data)
			} else {
				relationships = string(data)
			}
		}
		reader.Close()
	}
	for _, required := range []string{"[Content_Types].xml", "ppt/presentation.xml", "ppt/slides/slide1.xml", "ppt/slides/slide2.xml", "ppt/theme/theme1.xml", "ppt/media/image1.png", "ppt/slides/_rels/slide2.xml.rels"} {
		if !files[required] {
			t.Fatalf("missing %s", required)
		}
	}
	if !strings.Contains(presentation, `type="screen16x9"`) || !strings.Contains(slide, "沿负梯度更新参数") || !strings.Contains(slide, "讲义第 3 页") || !strings.Contains(slide, `r:embed="rId2"`) || !strings.Contains(relationships, `Target="../media/image1.png"`) {
		t.Fatalf("deck content or layout missing")
	}
}

func TestWriteSeparatesLongTextFormulaImageAndSource(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "evidence.png")
	imageFile, err := os.Create(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(imageFile, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		imageFile.Close()
		t.Fatal(err)
	}
	imageFile.Close()
	body := []string{
		"梯度下降会在损失曲面上沿着负梯度方向更新参数，学习率决定每一次迭代的步长。",
		"Gradient descent follows the negative gradient. A large learning rate can overshoot the minimum.",
		"公式：f(x)=x^2，导数 f'(x)=2x。",
	}
	path := filepath.Join(t.TempDir(), "layout.pptx")
	if err = Write(path, Deck{Title: "长文本版式", Subtitle: "中英文、公式与来源", Slides: []Slide{{Title: "个性化讲解", Body: body, Source: "讲义第 12 页 · 梯度下降", ImagePath: imagePath}}}); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var slide string
	for _, file := range archive.File {
		if file.Name != "ppt/slides/slide2.xml" {
			continue
		}
		reader, openErr := file.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		data, readErr := io.ReadAll(reader)
		reader.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		slide = string(data)
	}
	for _, fragment := range []string{body[0], "negative gradient", "f(x)=x^2", "来源：讲义第 12 页", `cx="6400800"`, `cy="4572000"`, `x="7543800"`, `y="1600200"`} {
		if !strings.Contains(slide, fragment) {
			t.Fatalf("slide layout omitted %q", fragment)
		}
	}
	if !boxesSeparated(914400, 1600200, 6400800, 4572000, 7543800, 1600200, 3886200, 3657600) {
		t.Fatal("text and evidence image overlap")
	}
	if !boxesSeparated(685800, 457200, 10972800, 914400, 914400, 1600200, 6400800, 4572000) {
		t.Fatal("title and body overlap")
	}
}

func boxesSeparated(x1, y1, w1, h1, x2, y2, w2, h2 int) bool {
	return x1+w1 <= x2 || x2+w2 <= x1 || y1+h1 <= y2 || y2+h2 <= y1
}

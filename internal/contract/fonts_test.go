package contract

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestOfflineTypographyUsesSystemAndBundledFonts(t *testing.T) {
	root := filepath.Join("..", "..", "frontend", "src")
	css, err := os.ReadFile(filepath.Join(root, "styles", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	stylesheet := string(css)
	fontFaces := regexp.MustCompile(`(?is)@font-face\s*\{[^}]*\}`)
	localCodeFont := false
	for _, face := range fontFaces.FindAllString(stylesheet, -1) {
		if strings.Contains(face, "JetBrains Mono") && strings.Contains(face, "../assets/fonts/JetBrainsMono-Regular.woff2") {
			localCodeFont = true
		}
	}
	if !localCodeFont {
		t.Fatal("code typography must reference the bundled local JetBrains Mono font")
	}
	bodyFont := regexp.MustCompile(`--font-body\s*:\s*([^;]+)`).FindStringSubmatch(stylesheet)
	if len(bodyFont) != 2 || !strings.Contains(bodyFont[1], "system-ui") || !strings.Contains(bodyFont[1], "sans-serif") ||
		(!strings.Contains(bodyFont[1], "Microsoft YaHei") && !strings.Contains(bodyFont[1], "PingFang SC")) {
		t.Fatal("body typography must retain system sans-serif and Chinese font fallbacks")
	}
	styles, err := filepath.Glob(filepath.Join(root, "styles", "*.css"))
	if err != nil {
		t.Fatal(err)
	}
	fontURL := regexp.MustCompile(`(?i)url\(\s*['"]?\s*([^)'"\s]+)`)
	remoteImport := regexp.MustCompile(`(?i)@import\s+(?:url\(\s*)?['"]?\s*(?:https?:|//)`)
	for _, path := range styles {
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if remoteImport.Match(content) {
			t.Errorf("offline styles must not import a remote stylesheet: %s", path)
		}
		for _, face := range fontFaces.FindAllString(string(content), -1) {
			for _, match := range fontURL.FindAllStringSubmatch(face, -1) {
				url := strings.ToLower(match[1])
				if strings.HasPrefix(url, "http:") || strings.HasPrefix(url, "https:") || strings.HasPrefix(url, "//") {
					t.Errorf("font face must not require an external request: %s in %s", match[1], path)
				}
			}
		}
	}
	// Keep source assets and their licenses available for other export or
	// optional-font workflows without forcing the large CJK font into the UI.
	for _, name := range []string{
		filepath.Join(root, "assets", "fonts", "LXGWWenKaiScreen-Regular.ttf"),
		filepath.Join(root, "assets", "fonts", "JetBrainsMono-Regular.woff2"),
		filepath.Join(root, "assets", "fonts", "OFL-LXGWWenKaiScreen.txt"),
		filepath.Join(root, "assets", "fonts", "OFL-JetBrainsMono.txt"),
	} {
		info, statErr := os.Stat(name)
		if statErr != nil || info.Size() < 1000 {
			t.Fatalf("font asset missing: %s %v", name, statErr)
		}
	}
	for _, name := range []string{"OFL-LXGWWenKaiScreen.txt", "OFL-JetBrainsMono.txt"} {
		license, readErr := os.ReadFile(filepath.Join(root, "assets", "fonts", name))
		if readErr != nil || !strings.Contains(string(license), "SIL OPEN FONT LICENSE") {
			t.Errorf("font OFL text was not bundled: %s", name)
		}
	}
}

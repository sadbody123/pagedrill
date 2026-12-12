package learningpack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageRoundtripAndTampering(t *testing.T) {
	p := Flagship()
	b, err := Encode(p)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(b)
	if err != nil || decoded.ContentHash != p.ContentHash {
		t.Fatalf("roundtrip %v", err)
	}
	p.Skills[0].Lesson += " edited"
	if p.Validate() == nil {
		t.Fatal("unsigned modification accepted")
	}
	p.ContentHash = p.Hash()
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Skills[0].Prerequisites = []string{"having"}
	p.ContentHash = p.Hash()
	if p.Validate() == nil {
		t.Fatal("cycle accepted")
	}
	public := Flagship().Public()
	for _, q := range public.Questions {
		if q.Solution != "" || q.Hint != "" || len(q.Fixtures) > 0 {
			t.Fatal("normal API leaks scoring material")
		}
	}
}

func TestEditedMarkdownRequiresRehash(t *testing.T) {
	dir := t.TempDir()
	p := Flagship()
	b, _ := json.Marshal(p)
	os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0600)
	os.Mkdir(filepath.Join(dir, "lessons"), 0700)
	os.WriteFile(filepath.Join(dir, "lessons", "filter.md"), []byte("# Revised lesson\nA new explanation."), 0600)
	if _, err := Read(dir); err == nil {
		t.Fatal("edited Markdown silently ignored")
	}
	if err := RehashDirectory(dir); err != nil {
		t.Fatal(err)
	}
	changed, err := Read(dir)
	if err != nil || changed.Skills[0].Lesson == p.Skills[0].Lesson || changed.ContentHash == p.ContentHash {
		t.Fatal("Markdown did not update content version", err)
	}
}
func TestArchiveRejectsTraversalUnknownFieldsAndBomb(t *testing.T) {
	manifest, _ := json.Marshal(Flagship())
	for _, name := range []string{"../outside", "C:/outside", `..\outside`, "/outside"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		f, _ := z.Create("manifest.json")
		f.Write(manifest)
		f, _ = z.Create(name)
		f.Write([]byte("bad"))
		z.Close()
		if _, err := Decode(b.Bytes()); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("manifest.json")
	f.Write(manifest)
	f, _ = z.Create("huge.txt")
	f.Write(bytes.Repeat([]byte("a"), MaxArchiveSize+1))
	z.Close()
	if _, err := Decode(b.Bytes()); err == nil {
		t.Fatal("expanded archive limit missing")
	}
	modified := append([]byte(`{"personal_answers":[],`), manifest[1:]...)
	if _, err := Decode(modified); err == nil {
		t.Fatal("unknown records accepted")
	}
}

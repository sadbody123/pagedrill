package learningpack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const MaxArchiveSize = 8 << 20

func Decode(data []byte) (Package, error) {
	var p Package
	lessons := map[string][]byte{}
	if len(data) > MaxArchiveSize {
		return p, fmt.Errorf("package exceeds 8 MiB")
	}
	if bytes.HasPrefix(data, []byte("PK")) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return p, err
		}
		if len(z.File) > 100 {
			return p, fmt.Errorf("too many archive members")
		}
		var manifest []byte
		total := int64(0)
		seen := map[string]bool{}
		for _, f := range z.File {
			if strings.Contains(f.Name, "\\") || strings.Contains(f.Name, ":") || strings.HasPrefix(f.Name, "/") || strings.Contains("/"+f.Name+"/", "/../") || f.Mode()&os.ModeSymlink != 0 {
				return p, fmt.Errorf("unsafe archive member")
			}
			if seen[f.Name] {
				return p, fmt.Errorf("duplicate archive member")
			}
			seen[f.Name] = true
			r, err := f.Open()
			if err != nil {
				return p, err
			}
			b, err := io.ReadAll(io.LimitReader(r, MaxArchiveSize+1))
			r.Close()
			if err != nil {
				return p, err
			}
			total += int64(len(b))
			if total > MaxArchiveSize {
				return p, fmt.Errorf("expanded package exceeds 8 MiB")
			}
			if f.Name == "manifest.json" {
				if manifest != nil {
					return p, fmt.Errorf("duplicate manifest")
				}
				manifest = b
			}
			if strings.HasPrefix(f.Name, "lessons/") {
				lessons[f.Name] = b
			}
		}
		if manifest == nil {
			return p, fmt.Errorf("missing manifest.json")
		}
		data = manifest
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return p, err
	}
	if d.Decode(new(any)) != io.EOF {
		return p, fmt.Errorf("trailing JSON")
	}
	for _, s := range p.Skills {
		if b, ok := lessons["lessons/"+s.ID+".md"]; ok && string(b) != s.Lesson {
			return p, fmt.Errorf("lesson differs from manifest: unpack and run pack rehash DIRECTORY")
		}
	}
	return p, p.Validate()
}

func Read(path string) (Package, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Package{}, err
	}
	if info.IsDir() {
		path = filepath.Join(path, "manifest.json")
	}
	f, err := os.Open(path)
	if err != nil {
		return Package{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxArchiveSize+1))
	if err != nil {
		return Package{}, err
	}
	p, err := Decode(b)
	if err != nil {
		return p, err
	}
	if info.IsDir() {
		for _, s := range p.Skills {
			b, err := readLesson(filepath.Join(filepath.Dir(path), "lessons", s.ID+".md"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return p, err
			}
			if string(b) != s.Lesson {
				return p, fmt.Errorf("lesson differs from manifest: run pack rehash DIRECTORY")
			}
		}
	}
	return p, nil
}

func readLesson(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxArchiveSize+1))
	if len(b) > MaxArchiveSize {
		return nil, fmt.Errorf("lesson too large")
	}
	return b, err
}

// RehashDirectory folds edited Markdown into the canonical manifest. It does
// not grant trust: a new hash requires a new local review and assessment.
func RehashDirectory(path string) error {
	manifest := filepath.Join(path, "manifest.json")
	b, err := readLesson(manifest)
	if err != nil {
		return err
	}
	var p Package
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(&p); err != nil {
		return err
	}
	for i, s := range p.Skills {
		if !identifier.MatchString(s.ID) {
			return fmt.Errorf("invalid skill id")
		}
		b, err := readLesson(filepath.Join(path, "lessons", s.ID+".md"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		p.Skills[i].Lesson = string(b)
	}
	p.ContentHash = p.Hash()
	if err = p.Validate(); err != nil {
		return err
	}
	b, err = json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > MaxArchiveSize {
		return fmt.Errorf("manifest too large")
	}
	return os.WriteFile(manifest, append(b, '\n'), 0600)
}

func Encode(p Package) ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	write := func(name string, b []byte) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	if err = write("manifest.json", b); err != nil {
		return nil, err
	}
	for _, skill := range p.Skills {
		if err = write("lessons/"+skill.ID+".md", []byte(skill.Lesson)); err != nil {
			return nil, err
		}
	}
	if err = write("README.md", []byte("# "+p.Title+"\n\n"+p.Description+"\n\nLicense: "+p.License+"\n\n"+p.Attribution+"\n\nmanifest.json is canonical. Edit lessons/*.md and bump manifest version, then run pack rehash DIRECTORY and pack validate DIRECTORY. Rehash folds Markdown into the manifest. Export contains answer keys, but no learner records or review endorsements.\n")); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

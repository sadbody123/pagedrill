// Package learningpack defines portable, declarative learning content.
// Packages never contain executable setup scripts or personal learning records.
package learningpack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
)

const SchemaVersion = 1
const GraderVersion = "sqlite-result-v1"

type Source struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Locator  string `json:"locator"`
	License  string `json:"license"`
	Revision string `json:"revision"`
}
type Skill struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Lesson        string   `json:"lesson"`
	SourceIDs     []string `json:"source_ids"`
	Prerequisites []string `json:"prerequisites"`
}
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
type Table struct {
	Name    string   `json:"name"`
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
}
type Fixture struct {
	Tables []Table `json:"tables"`
}
type Question struct {
	Kind     string    `json:"kind,omitempty"`
	ID       string    `json:"id"`
	SkillID  string    `json:"skill_id"`
	Phase    string    `json:"phase"`
	Prompt   string    `json:"prompt"`
	Hint     string    `json:"hint"`
	Solution string    `json:"solution,omitempty"`
	Ordered  bool      `json:"ordered"`
	Fixtures []Fixture `json:"fixtures,omitempty"`
	Example  *Fixture  `json:"example,omitempty"`
}
type Package struct {
	SchemaVersion int        `json:"schema_version"`
	ID            string     `json:"id"`
	Version       string     `json:"version"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	License       string     `json:"license"`
	Attribution   string     `json:"attribution"`
	ContentHash   string     `json:"content_hash"`
	Sources       []Source   `json:"sources"`
	Skills        []Skill    `json:"skills"`
	Questions     []Question `json:"questions"`
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var packageID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

func (p Package) Hash() string {
	p.ContentHash = ""
	data, _ := json.Marshal(p)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func (p Package) Validate() error {
	if p.SchemaVersion != SchemaVersion || !packageID.MatchString(p.ID) || !packageID.MatchString(p.Version) || p.Title == "" || p.License == "" || p.Attribution == "" {
		return fmt.Errorf("invalid package identity, schema or attribution")
	}
	if p.ContentHash != p.Hash() {
		return fmt.Errorf("content hash mismatch; rehash an intentionally edited package")
	}
	if len(p.Skills) < 1 || len(p.Skills) > 64 || len(p.Questions) > 512 || len(p.Sources) == 0 {
		return fmt.Errorf("invalid package size")
	}
	sources := map[string]bool{}
	for _, s := range p.Sources {
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "urn") || (u.Scheme == "https" && u.Host == "") || u.User != nil || s.ID == "" || sources[s.ID] || s.License == "" || s.Locator == "" || s.Revision == "" {
			return fmt.Errorf("invalid source %q", s.ID)
		}
		sources[s.ID] = true
	}
	skills := map[string]bool{}
	for _, s := range p.Skills {
		if !identifier.MatchString(s.ID) || skills[s.ID] || s.Title == "" || s.Lesson == "" || len(s.SourceIDs) == 0 {
			return fmt.Errorf("invalid skill %q", s.ID)
		}
		skills[s.ID] = true
		for _, id := range s.SourceIDs {
			if !sources[id] {
				return fmt.Errorf("missing source %q", id)
			}
		}
	}
	visited := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if !skills[id] || visited[id] == 1 {
			return fmt.Errorf("missing or cyclic prerequisite %q", id)
		}
		if visited[id] == 2 {
			return nil
		}
		visited[id] = 1
		for _, s := range p.Skills {
			if s.ID == id {
				for _, dep := range s.Prerequisites {
					if err := visit(dep); err != nil {
						return err
					}
				}
			}
		}
		visited[id] = 2
		return nil
	}
	for id := range skills {
		if err := visit(id); err != nil {
			return err
		}
	}
	ids := map[string]bool{}
	coverage := map[string]map[string]int{}
	for _, q := range p.Questions {
		if !identifier.MatchString(q.ID) || ids[q.ID] || !skills[q.SkillID] || q.Prompt == "" || len(q.Solution) > 8192 {
			return fmt.Errorf("invalid question %q", q.ID)
		}
		if q.Kind == "" || q.Kind == "sql" {
			if q.Solution == "" || len(q.Fixtures) < 2 || len(q.Fixtures) > 8 {
				return fmt.Errorf("SQL question requires solution and multiple fixtures")
			}
		} else if q.Kind != "self_check" {
			return fmt.Errorf("unsupported question kind")
		}
		if q.Phase != "pretest" && q.Phase != "practice" && q.Phase != "posttest" && q.Phase != "review_7d" {
			return fmt.Errorf("invalid phase")
		}
		ids[q.ID] = true
		if coverage[q.SkillID] == nil {
			coverage[q.SkillID] = map[string]int{}
		}
		coverage[q.SkillID][q.Phase]++
		for _, f := range q.Fixtures {
			if err := validateFixture(f); err != nil {
				return fmt.Errorf("%s: %w", q.ID, err)
			}
		}
	}
	for id := range skills {
		for _, phase := range []string{"pretest", "practice", "posttest", "review_7d"} {
			if coverage[id][phase] == 0 {
				return fmt.Errorf("skill %s has no %s", id, phase)
			}
		}
	}
	return nil
}

func validateFixture(f Fixture) error {
	if len(f.Tables) == 0 || len(f.Tables) > 8 {
		return fmt.Errorf("invalid tables")
	}
	names := map[string]bool{}
	for _, t := range f.Tables {
		if !identifier.MatchString(t.Name) || names[t.Name] || len(t.Columns) == 0 || len(t.Columns) > 20 || len(t.Rows) > 500 {
			return fmt.Errorf("invalid table")
		}
		names[t.Name] = true
		cols := map[string]bool{}
		for _, c := range t.Columns {
			if !identifier.MatchString(c.Name) || cols[c.Name] || (c.Type != "INTEGER" && c.Type != "REAL" && c.Type != "TEXT") {
				return fmt.Errorf("invalid column")
			}
			cols[c.Name] = true
		}
		for _, row := range t.Rows {
			if len(row) != len(t.Columns) {
				return fmt.Errorf("row width mismatch")
			}
			for _, v := range row {
				switch x := v.(type) {
				case nil, float64, int:
				case string:
					if len(x) > 4096 {
						return fmt.Errorf("cell too large")
					}
				default:
					return fmt.Errorf("unsupported cell")
				}
			}
		}
	}
	return nil
}

// Public removes answer keys and scoring fixtures from the normal learning API.
// Exported packages remain fully inspectable; this is not a secure exam system.
func (p Package) Public() Package {
	p.Questions = append([]Question(nil), p.Questions...)
	for i := range p.Questions {
		q := &p.Questions[i]
		if len(q.Fixtures) > 0 {
			f := q.Fixtures[0]
			q.Example = &f
		}
		q.Fixtures = nil
		q.Solution = ""
		q.Hint = ""
	}
	return p
}

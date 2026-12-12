package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/learningpack"
)

func runPack(ctx context.Context, core *appcore.Core, args []string, out io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("pack requires an action and path or hash; see --help")
	}
	s := core.Packages()
	switch args[0] {
	case "example":
		b, err := learningpack.Encode(learningpack.Flagship())
		if err != nil {
			return err
		}
		return os.WriteFile(args[1], b, 0600)
	case "rehash":
		if info, err := os.Stat(args[1]); err == nil && info.IsDir() {
			return learningpack.RehashDirectory(args[1])
		}
		b, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		if len(b) > learningpack.MaxArchiveSize {
			return fmt.Errorf("manifest too large")
		}
		var p learningpack.Package
		if err = json.Unmarshal(b, &p); err != nil {
			return err
		}
		p.ContentHash = p.Hash()
		if err = p.Validate(); err != nil {
			return err
		}
		b, err = json.MarshalIndent(p, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(args[1], append(b, '\n'), 0600)
	case "validate", "check", "import":
		p, err := learningpack.Read(args[1])
		if err != nil {
			return err
		}
		if args[0] == "validate" {
			return writeJSON(out, map[string]any{"valid": true, "scope": "structure-and-content-hash", "hash": p.ContentHash, "questions": len(p.Questions), "human_reviewed": false})
		}
		if args[0] == "check" {
			for _, q := range p.Questions {
				if q.Kind == "self_check" {
					return fmt.Errorf("self-check drafts have no deterministic scoring rule")
				}
				grade, err := learningpack.ProcessGrader(ctx, q, q.Solution)
				if err != nil {
					return err
				}
				if !grade.Correct || grade.Status != "verified" {
					return fmt.Errorf("invalid reference for %s: %s", q.ID, grade.Feedback)
				}
			}
			return writeJSON(out, map[string]any{"reference_queries_passed": len(p.Questions), "human_reviewed": false})
		}
		v, err := s.Install(ctx, p)
		if err != nil {
			return err
		}
		return writeJSON(out, v)
	case "export":
		if len(args) != 3 {
			return fmt.Errorf("pack export HASH OUTPUT.zip")
		}
		p, _, err := s.Get(ctx, args[1])
		if err != nil {
			return err
		}
		b, err := learningpack.Encode(p)
		if err != nil {
			return err
		}
		return os.WriteFile(args[2], b, 0600)
	case "review":
		if len(args) != 3 {
			return fmt.Errorf("pack review HASH REVIEWER_NAME: run only after personally checking every prompt, answer, fixture and source")
		}
		if err := s.Review(ctx, args[1], args[2]); err != nil {
			return err
		}
		return writeJSON(out, map[string]any{"reviewed": true, "reviewer": args[2]})
	default:
		return fmt.Errorf("unknown pack action %q", args[0])
	}
}

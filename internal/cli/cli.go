package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"

	"github.com/sadbody123/pagedrill/frontend"
	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/backup"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/httpapi"
	"github.com/sadbody123/pagedrill/internal/learningpack"
)

func Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return nil
	}
	if args[0] == "sql-worker" {
		return learningpack.RunWorker(os.Stdin, stdout)
	}
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printHelp(stdout)
		return nil
	}
	core, err := appcore.New(appcore.Options{})
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = core.Close()
		}
	}()
	ctx := context.Background()
	switch args[0] {
	case "serve":
		set := flag.NewFlagSet("serve", flag.ContinueOnError)
		set.SetOutput(stderr)
		address := set.String("addr", "127.0.0.1:17373", "loopback address")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		ctx, cancel := signal.NotifyContext(ctx, os.Interrupt)
		defer cancel()
		return httpapi.Listen(ctx, core, frontend.Assets(), *address, stdout)
	case "pack":
		return runPack(ctx, core, args[1:], stdout)
	case "learn":
		return runLearning(ctx, core, args[1:], stdout)
	case "doctor":
		state, loadErr := core.Bootstrap(ctx)
		if loadErr != nil {
			return loadErr
		}
		var sqliteVersion string
		_ = core.Database().QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&sqliteVersion)
		return writeJSON(stdout, map[string]any{"ok": true, "version": state.Version, "data_directory": state.DataDirectory, "model_ready": state.ModelReady, "model": state.ModelLabel, "sqlite": sqliteVersion, "fts5": true})
	case "import":
		set := flag.NewFlagSet("import", flag.ContinueOnError)
		set.SetOutput(stderr)
		library := set.String("library", "", "library id")
		paths := set.String("paths", "", "comma-separated paths")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		allPaths := append(splitPaths(*paths), set.Args()...)
		result, importErr := core.ImportSourcesSync(ctx, domain.ImportSourcesInput{LibraryID: *library, Paths: allPaths})
		if importErr != nil {
			return importErr
		}
		return writeJSON(stdout, result)
	case "generate":
		set := flag.NewFlagSet("generate", flag.ContinueOnError)
		set.SetOutput(stderr)
		library := set.String("library", "", "library id")
		goal := set.String("goal", "", "learning goal")
		duration := set.Int("duration", 45, "minutes")
		sessionID := set.String("session", "", "completed discovery session id")
		diagnosticID := set.String("diagnostic", "", "completed diagnostic id")
		if err = set.Parse(args[1:]); err != nil {
			return err
		}
		if *sessionID != "" || *diagnosticID != "" {
			if *sessionID == "" || *diagnosticID == "" {
				return domain.NewError("INVALID_COURSE_REQUEST", "--session 和 --diagnostic 必须同时提供", true, "提供已完成的探索会话与前测 ID")
			}
			course, courseErr := core.GenerateCourse(ctx, domain.GenerateCourseInput{SessionID: *sessionID, DiagnosticID: *diagnosticID})
			if courseErr != nil {
				return courseErr
			}
			return writeJSON(stdout, course)
		}
		session, generateErr := core.StartDiscovery(ctx, domain.DiscoveryInput{Goal: *goal, LibraryID: *library, Language: "zh", Duration: *duration})
		if generateErr != nil {
			return generateErr
		}
		return writeJSON(stdout, session)
	case "catalog":
		return runCatalog(ctx, core, args[1:], stdout, stderr)
	case "backup":
		if len(args) < 2 {
			return fmt.Errorf("backup requires export or import")
		}
		set := flag.NewFlagSet("backup "+args[1], flag.ContinueOnError)
		set.SetOutput(stderr)
		file := set.String("file", "", "backup file")
		if err = set.Parse(args[2:]); err != nil {
			return err
		}
		if *file == "" {
			return fmt.Errorf("--file is required")
		}
		if args[1] == "export" {
			if err = backup.Export(ctx, core.DatabaseStore(), core.DataDir(), *file); err != nil {
				return err
			}
			return writeJSON(stdout, map[string]any{"ok": true, "file": *file})
		}
		if args[1] == "import" {
			dataDir := core.DataDir()
			if err = core.Close(); err != nil {
				return err
			}
			closed = true
			if err = backup.Restore(*file, dataDir); err != nil {
				return err
			}
			return writeJSON(stdout, map[string]any{"ok": true, "data_directory": dataDir, "restart_required": true})
		}
		return fmt.Errorf("unknown backup action %q", args[1])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runCatalog(ctx context.Context, core *appcore.Core, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "sync" {
		return fmt.Errorf("catalog requires sync")
	}
	set := flag.NewFlagSet("catalog sync", flag.ContinueOnError)
	set.SetOutput(stderr)
	manifestURL := set.String("url", "", "signed manifest URL")
	publicKey := set.String("public-key", "", "base64 Ed25519 public key")
	if err := set.Parse(args[1:]); err != nil {
		return err
	}
	result, appErr := core.SyncCatalogNow(ctx, domain.CatalogSyncInput{ManifestURL: *manifestURL, PublicKey: *publicKey}, nil)
	if appErr != nil {
		return appErr
	}
	return writeJSON(stdout, result)
}
func splitPaths(value string) []string {
	var result []string
	for _, item := range strings.Split(value, ",") {
		if clean := strings.TrimSpace(item); clean != "" {
			result = append(result, clean)
		}
	}
	return result
}
func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func WriteError(writer io.Writer, err error) error {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		return writeJSON(writer, map[string]any{"ok": false, "error": appErr})
	}
	return writeJSON(writer, map[string]any{"ok": false, "error": domain.NewError("CLI_FAILED", err.Error(), false, "检查命令参数和本地配置")})
}

func printHelp(writer io.Writer) {
	fmt.Fprintln(writer, `PageDrill CLI

Commands:
  serve [--addr 127.0.0.1:17373]
  pack example OUTPUT.zip
  pack validate PATH
  pack check PATH
  pack rehash manifest.json
  pack import PATH
  pack export HASH OUTPUT.zip
  pack review HASH REVIEWER_NAME
  learn list
  learn package HASH
  learn start HASH pretest|practice|posttest|review_7d
  learn show ASSESSMENT_ID
  learn answer ASSESSMENT_ID QUESTION_ID SQL_OR_TEXT
  learn try ASSESSMENT_ID QUESTION_ID SQL
  learn hint ASSESSMENT_ID QUESTION_ID
  learn read HASH SKILL_ID
  learn progress HASH
  learn due
  doctor
  import --library ID [--paths a.pdf,b.pptx] [files...]
  catalog sync --url HTTPS_URL --public-key BASE64
  generate --library ID --goal TEXT [--duration 45]
  generate --session ID --diagnostic ID
  backup export --file backup.cgbak
  backup import --file backup.cgbak`)
}

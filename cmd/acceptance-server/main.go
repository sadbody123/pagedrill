// Command acceptance-server runs the real local HTTP application with an
// explicitly supplied, process-only credential. It never touches the operating
// system credential store and is not a replacement for the normal server.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sadbody123/pagedrill/frontend"
	"github.com/sadbody123/pagedrill/internal/appcore"
	"github.com/sadbody123/pagedrill/internal/domain"
	"github.com/sadbody123/pagedrill/internal/httpapi"
)

type processCredential struct{ value string }

func (p processCredential) Get(name string) (string, error) {
	if name != "model-api-key" {
		return "", nil
	}
	return p.value, nil
}
func (processCredential) Set(string, string) error {
	return errors.New("验收服务使用只读进程凭据，请在启动环境中配置")
}
func (processCredential) Delete(string) error {
	return errors.New("验收服务不会修改系统凭据")
}

func run() error {
	if os.Getenv("COURSE_GENERATOR_LIVE_ACCEPTANCE") != "1" {
		return errors.New("set COURSE_GENERATOR_LIVE_ACCEPTANCE=1 to explicitly enable paid live-model acceptance")
	}
	root := strings.TrimSpace(os.Getenv("COURSE_GENERATOR_DATA_DIR"))
	base := strings.TrimSpace(os.Getenv("COURSE_GENERATOR_ACCEPTANCE_BASE_URL"))
	model := strings.TrimSpace(os.Getenv("COURSE_GENERATOR_ACCEPTANCE_MODEL"))
	key := os.Getenv("COURSE_GENERATOR_ACCEPTANCE_API_KEY")
	if root == "" || base == "" || model == "" || key == "" {
		return errors.New("an isolated DATA_DIR and ACCEPTANCE_BASE_URL, ACCEPTANCE_MODEL, ACCEPTANCE_API_KEY are required")
	}
	// The normal user profile must never be used as live-test data.
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if strings.EqualFold(filepath.Clean(abs), filepath.Join(config, "Course Generator")) {
		return errors.New("acceptance requires a separate data directory")
	}
	core, err := appcore.New(appcore.Options{DataDir: abs, LegacyDir: filepath.Join(abs, "no-legacy-import"), Credentials: processCredential{key}})
	if err != nil {
		return err
	}
	defer core.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	timeout := 0
	if raw := os.Getenv("COURSE_GENERATOR_ACCEPTANCE_TIMEOUT_SECONDS"); raw != "" {
		timeout, err = strconv.Atoi(raw)
		if err != nil {
			return errors.New("ACCEPTANCE_TIMEOUT_SECONDS must be an integer")
		}
	}
	if err = core.SaveSettings(ctx, domain.Settings{Language: "zh", ModelProvider: "openai-compatible", ChatModel: model, BaseURL: base, ReasoningEffort: os.Getenv("COURSE_GENERATOR_ACCEPTANCE_REASONING_EFFORT"), GenerationTimeoutSeconds: timeout}); err != nil {
		return err
	}
	address := os.Getenv("COURSE_GENERATOR_ACCEPTANCE_ADDR")
	if address == "" {
		address = "127.0.0.1:17378"
	}
	return httpapi.Listen(ctx, core, frontend.Assets(), address, os.Stdout)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

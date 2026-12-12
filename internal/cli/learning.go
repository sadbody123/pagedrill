package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/sadbody123/pagedrill/internal/appcore"
)

func runLearning(ctx context.Context, core *appcore.Core, args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("learn requires an action; see --help")
	}
	service := core.Packages()
	var value any
	var err error
	switch {
	case args[0] == "list" && len(args) == 1:
		value, err = service.List(ctx)
	case args[0] == "due" && len(args) == 1:
		value, err = service.Due(ctx)
	case args[0] == "package" && len(args) == 2:
		p, _, e := service.Get(ctx, args[1])
		value, err = p.Public(), e
	case args[0] == "start" && len(args) == 3:
		value, err = service.Start(ctx, args[1], args[2])
	case args[0] == "show" && len(args) == 2:
		value, err = service.Assessment(ctx, args[1])
	case args[0] == "answer" && len(args) == 4:
		value, err = service.Submit(ctx, args[1], args[2], args[3], 0)
	case args[0] == "try" && len(args) == 4:
		value, err = service.TryPractice(ctx, args[1], args[2], args[3])
	case args[0] == "hint" && len(args) == 3:
		value, err = service.Hint(ctx, args[1], args[2])
	case args[0] == "read" && len(args) == 3:
		err = service.MarkRead(ctx, args[1], args[2])
		value = map[string]bool{"recorded": err == nil}
	case args[0] == "progress" && len(args) == 2:
		value, err = service.Progress(ctx, args[1])
	default:
		return fmt.Errorf("invalid learn arguments; see --help")
	}
	if err != nil {
		return err
	}
	return writeJSON(out, value)
}

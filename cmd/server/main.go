// The web/CLI entry point has no desktop runtime dependency.
package main

import (
	"github.com/sadbody123/pagedrill/internal/cli"
	"os"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"serve"}
	}
	if err := cli.Run(args, os.Stdout, os.Stderr); err != nil {
		_ = cli.WriteError(os.Stderr, err)
		os.Exit(1)
	}
}

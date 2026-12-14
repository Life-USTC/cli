package main

import (
	"errors"
	"os"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/root"
	"github.com/Life-USTC/CLI/internal/output"
)

func main() {
	cmd, err := root.Execute(os.Args[1:])
	if err != nil {
		output.Errorf("%s", err)
		if lookup, ok := errors.AsType[*cmdutil.CatalogSearchError](err); ok && !output.IsJSON() {
			output.Hint("search with '" + lookup.Command + "'")
		} else if _, hasRecovery := errors.AsType[auth.SessionError](err); !hasRecovery {
			output.Hint("run '" + cmd.CommandPath() + " --help' for usage information")
		}
		os.Exit(1)
	}
}

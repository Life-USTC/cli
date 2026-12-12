package main

import (
	"os"

	"github.com/Life-USTC/CLI/internal/cmd/root"
	"github.com/Life-USTC/CLI/internal/output"
)

func main() {
	cmd, err := root.NewCmdRoot().ExecuteC()
	if err != nil {
		output.Errorf("%s", err)
		output.Hint("run '" + cmd.CommandPath() + " --help' for usage information")
		os.Exit(1)
	}
}

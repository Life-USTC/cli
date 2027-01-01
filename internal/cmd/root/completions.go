package root

import (
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
)

func registerCompletionMetadata(root *cobra.Command) {
	registerOutputMetadata(root)
	_ = root.RegisterFlagCompletionFunc("fields", completeJSONFields)
	_ = root.RegisterFlagCompletionFunc("json", completeJSONFields)
	_ = root.RegisterFlagCompletionFunc("jq", completeJQ)
	_ = root.RegisterFlagCompletionFunc("format", cmdutil.CompleteChoices([]string{
		"table\tHuman-readable terminal output",
		"json\tMachine-readable JSON output",
	}))

	_ = root.RegisterFlagCompletionFunc("server", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		candidates := []string{
			config.DefaultServer + "\tBuilt-in default server",
		}
		if server := config.GetDefaultServer(); server != "" && server != config.DefaultServer {
			candidates = append([]string{server + "\tConfigured default server"}, candidates...)
		}
		return cmdutil.FilterCompletions(candidates, toComplete, ""), cobra.ShellCompDirectiveNoFileComp
	})
}

func findCommand(root *cobra.Command, path ...string) *cobra.Command {
	cmd := root
	for _, segment := range path {
		var next *cobra.Command
		for _, child := range cmd.Commands() {
			if child.Name() == segment || hasAlias(child, segment) {
				next = child
				break
			}
		}
		if next == nil {
			return nil
		}
		cmd = next
	}
	return cmd
}

func hasAlias(cmd *cobra.Command, value string) bool {
	for _, alias := range cmd.Aliases {
		if alias == value {
			return true
		}
	}
	return false
}

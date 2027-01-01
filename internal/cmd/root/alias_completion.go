package root

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/config"
)

func registerAliasCompletion(root *cobra.Command) {
	help := findCommand(root, "help")
	for _, cmd := range []*cobra.Command{root, help} {
		if cmd == nil {
			continue
		}
		next := cmd.ValidArgsFunction
		cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
			aliases, directive := completeAliasNames(cmd, args, prefix)
			if next == nil {
				return aliases, directive
			}
			ordinary, dir := next(cmd, args, prefix)
			return append(ordinary, aliases...), dir | directive
		}
	}
}

func completeAliasNames(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names, _ := config.AliasNames()
	completions := make([]string, 0, len(names))
	for _, name := range names {
		if strings.HasPrefix(name, prefix) && (cmd.Name() == "delete" || findCommand(cmd.Root(), name) == nil) {
			completions = append(completions, cobra.CompletionWithDesc(name, "Saved alias"))
		}
	}
	return completions, cobra.ShellCompDirectiveNoFileComp
}

func completeAliasTarget(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	path := args[1:]
	if len(path) > 0 && path[0] == "--" {
		path = path[1:]
	}
	target := findCommand(cmd.Root(), path...)
	if target == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var completions []string
	for _, child := range visibleChildCommands(target) {
		if child.Name() != "alias" && strings.HasPrefix(child.Name(), prefix) {
			completions = append(completions, cobra.CompletionWithDesc(child.Name(), child.Short))
		}
	}
	return completions, cobra.ShellCompDirectiveNoFileComp
}

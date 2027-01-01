package root

import (
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/comment"
	"github.com/Life-USTC/CLI/internal/config"
)

var (
	commentTargetTypeCompletions = []string{
		"section\tSection comments",
		"course\tCourse comments",
		"teacher\tTeacher comments",
		"section-teacher\tSection-teacher comments",
		"homework\tHomework comments",
		"young-event\tYoung event comments",
	}
	descriptionTargetTypeCompletions = []string{
		"section\tSection descriptions",
		"course\tCourse descriptions",
		"teacher\tTeacher descriptions",
		"homework\tHomework descriptions",
	}
)

func registerCompletionMetadata(root *cobra.Command) {
	registerOutputMetadata(root)
	_ = root.RegisterFlagCompletionFunc("fields", completeJSONFields)
	_ = root.RegisterFlagCompletionFunc("json", completeJSONFields)
	_ = root.RegisterFlagCompletionFunc("jq", completeJQ)
	_ = root.RegisterFlagCompletionFunc("format", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return cmdutil.FilterCompletions([]string{
			"table\tHuman-readable terminal output",
			"json\tMachine-readable JSON output",
		}, toComplete, ""), cobra.ShellCompDirectiveNoFileComp
	})

	_ = root.RegisterFlagCompletionFunc("server", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		candidates := []string{
			config.DefaultServer + "\tBuilt-in default server",
		}
		if server := config.GetDefaultServer(); server != "" && server != config.DefaultServer {
			candidates = append([]string{server + "\tConfigured default server"}, candidates...)
		}
		return cmdutil.FilterCompletions(candidates, toComplete, ""), cobra.ShellCompDirectiveNoFileComp
	})

	priorities := []string{
		"low\tLow priority",
		"medium\tMedium priority",
		"high\tHigh priority",
	}
	for _, path := range [][]string{
		{"workspace", "todo"}, {"workspace", "todo", "list"}, {"workspace", "todo", "create"}, {"workspace", "todo", "update"},
	} {
		registerFlagCompletion(root, path, "priority", priorities)
	}
	for _, path := range [][]string{{"workspace", "todo"}, {"workspace", "todo", "list"}} {
		registerFlagCompletion(root, path, "sort", []string{"created", "due", "priority"})
	}
	for _, path := range [][]string{{"catalog", "bus"}, {"catalog", "bus", "timetable"}} {
		registerFlagCompletion(root, path, "day-type", []string{"auto", "weekday", "saturday", "sunday", "weekend", "all"})
	}
	registerFlagCompletion(root, []string{"workspace", "saved-item", "list"}, "type",
		[]string{"section", "course", "teacher", "event", "organizer", "publication", "room"})
	registerFlagCompletion(root, []string{"catalog", "weather"}, "location-key", []string{"ustc-main", "ustc-gaoxin"})

	registerFlagCompletion(root, []string{"community", "comment", "list"}, "target-type", commentTargetTypeCompletions)
	registerFlagCompletion(root, []string{"community", "comment", "create"}, "target-type", commentTargetTypeCompletions)
	registerFlagCompletion(root, []string{"community", "comment", "react"}, "type", comment.ReactionNames())
	for _, name := range []string{"create", "update"} {
		registerFlagCompletion(root, []string{"community", "comment", name}, "visibility", []string{"public", "logged_in_only"})
	}
	registerFlagCompletion(root, []string{"community", "description", "get"}, "target-type", descriptionTargetTypeCompletions)
	registerFlagCompletion(root, []string{"community", "description", "set"}, "target-type", descriptionTargetTypeCompletions)
	registerFlagCompletion(root, []string{"api"}, "method", []string{
		"GET\tFetch a resource",
		"POST\tCreate or invoke an action",
		"PUT\tReplace a resource",
		"PATCH\tPartially update a resource",
		"DELETE\tDelete a resource",
	})
	_ = markFlagFilename(root, []string{"api"}, "input")
	_ = markFlagFilename(root, []string{"workspace", "upload", "download"}, "output")
}

func registerFlagCompletion(root *cobra.Command, path []string, flag string, completions []string) {
	cmd := findCommand(root, path...)
	if cmd == nil {
		return
	}
	_ = cmd.RegisterFlagCompletionFunc(flag, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return cmdutil.FilterCompletions(completions, toComplete, ""), cobra.ShellCompDirectiveNoFileComp
	})
}

func markFlagFilename(root *cobra.Command, path []string, flag string) error {
	cmd := findCommand(root, path...)
	if cmd == nil {
		return nil
	}
	return cmd.MarkFlagFilename(flag)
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

package todo

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

func validateTodoClear(cmd *cobra.Command, name, value string, clear bool) error {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	if clear {
		return fmt.Errorf("--%s and --clear-%s cannot be used together", name, name)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("--%s cannot be blank (use --clear-%s to remove it)", name, name)
	}
	return nil
}

func validateTodoFields(cmd *cobra.Command, title, content, priority, due string) error {
	if cmd.Flags().Changed("title") && strings.TrimSpace(title) == "" {
		return fmt.Errorf("--title cannot be blank")
	}
	// Server limits are measured in UTF-16 code units after trimming.
	if cmdutil.TrimmedUTF16Length(title) > 200 {
		return fmt.Errorf("--title exceeds the 200-character limit")
	}
	if cmdutil.TrimmedUTF16Length(content) > 4000 {
		return fmt.Errorf("--content exceeds the 4000-character limit")
	}
	if (priority != "" || cmd.Flags().Changed("priority")) && !validTodoPriority(priority) {
		return fmt.Errorf("invalid --priority %q (use low, medium, or high)", priority)
	}
	if due != "" || cmd.Flags().Changed("due") {
		if _, err := timeutil.ParseWriteDate(due); err != nil {
			return fmt.Errorf("invalid --due date (use YYYY-MM-DD, Shanghai local time, or RFC3339)")
		}
	}
	return nil
}

func reportTodoWrite(data any, message string) error {
	success, _ := cmdutil.AsMap(data)["success"].(bool)
	if !success {
		return fmt.Errorf("the server did not confirm this change. Check your list before retrying")
	}
	return cmdutil.WriteResult(data, message)
}

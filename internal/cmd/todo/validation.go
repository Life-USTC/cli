package todo

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

func validateTodoPriority(cmd *cobra.Command, priority string) error {
	if (priority != "" || cmd.Flags().Changed("priority")) && !slices.Contains(todoPriorities, priority) {
		return fmt.Errorf("invalid --priority %q (choose from %s)", priority, strings.Join(todoPriorities, ", "))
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
	if err := validateTodoPriority(cmd, priority); err != nil {
		return err
	}
	if due != "" || cmd.Flags().Changed("due") {
		if _, err := timeutil.ParseWriteDate(due); err != nil {
			return fmt.Errorf("invalid --due date (use YYYY-MM-DD, Shanghai local time, or RFC3339)")
		}
	}
	return nil
}

func unconfirmedTodo() error {
	return fmt.Errorf("the server did not confirm this change. Check your list before retrying")
}

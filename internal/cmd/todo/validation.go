package todo

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

// The service accepts a calendar date, a Shanghai wall time, or an instant
// with an explicit offset. Preserve the original precision in the request.
var todoDeadline = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}([T ]([01][0-9]|2[0-3]):[0-5][0-9](:[0-5][0-9](\.[0-9]{1,3})?)?([Zz]|[+-]([01][0-9]|2[0-3]):[0-5][0-9])?)?$`)

func validateTodoFields(cmd *cobra.Command, title, content, priority, due string) error {
	if cmd.Flags().Changed("title") && strings.TrimSpace(title) == "" {
		return fmt.Errorf("--title cannot be blank")
	}
	// Server limits are measured in UTF-16 code units after trimming.
	if utf16Length(title) > 200 {
		return fmt.Errorf("--title exceeds the 200-character limit")
	}
	if utf16Length(content) > 4000 {
		return fmt.Errorf("--content exceeds the 4000-character limit")
	}
	if (priority != "" || cmd.Flags().Changed("priority")) && !validTodoPriority(priority) {
		return fmt.Errorf("invalid --priority %q (use low, medium, or high)", priority)
	}
	if due != "" || cmd.Flags().Changed("due") {
		raw := strings.TrimSpace(due)
		if _, err := time.Parse(time.DateOnly, timeutil.DateOnlyString(raw)); err != nil || !todoDeadline.MatchString(raw) {
			return fmt.Errorf("invalid --due date (use YYYY-MM-DD, Shanghai local time, or RFC3339)")
		}
	}
	return nil
}

func utf16Length(value string) int {
	n := 0
	for _, r := range strings.TrimSpace(value) {
		n += utf16.RuneLen(r)
	}
	return n
}

func validateTodoIDs(ids []string) error {
	if len(ids) == 0 || len(ids) > 100 {
		return fmt.Errorf("provide between 1 and 100 todo IDs")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			return fmt.Errorf("todo ID cannot be blank")
		}
		if seen[id] {
			return fmt.Errorf("duplicate todo ID %q", id)
		}
		seen[id] = true
	}
	return nil
}

func validateBatchResults(ids []string, results []any) error {
	pending := make(map[string]bool, len(ids))
	for _, id := range ids {
		pending[id] = true
	}
	for _, raw := range results {
		result, _ := raw.(map[string]any)
		id, _ := result["todoId"].(string)
		_, ok := result["success"].(bool)
		if !pending[id] || !ok {
			return fmt.Errorf("unexpected todo result. Check your list before retrying")
		}
		delete(pending, id)
	}
	if len(pending) > 0 {
		return fmt.Errorf("missing %d todo result(s). Check your list before retrying", len(pending))
	}
	return nil
}

func reportTodoWrite(data any, message string) error {
	success, _ := cmdutil.AsMap(data)["success"].(bool)
	if !success {
		return fmt.Errorf("the server did not confirm this change. Check your list before retrying")
	}
	if output.IsJSON() {
		return writeTodoResult(data)
	}
	output.Success(message)
	return nil
}

func writeTodoResult(data any) error {
	if err := output.JSON(data); err != nil {
		return fmt.Errorf("could not display the returned todo result (%w). Check your list before retrying", err)
	}
	return nil
}

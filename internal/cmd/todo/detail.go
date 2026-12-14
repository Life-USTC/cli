package todo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
	"github.com/Life-USTC/client-core/server/openapi"
)

func newCmdGet() *cobra.Command {
	return &cobra.Command{
		Use:   "get <id>",
		Short: "Read one todo with its notes and deadline",
		Long:  "Use the ID from workspace todo list. Reads only that todo. JSON and jq receive the item directly.",
		Example: `  life-ustc workspace todo get "$id"
  life-ustc workspace todo get "$id" --jq '.content'`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			if strings.TrimSpace(id) == "" || id == "." || id == ".." || strings.ContainsFunc(id, unicode.IsControl) {
				return errors.New("use a todo ID from life-ustc workspace todo list")
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			item, raw, err := api.ReadTypedDocument[openapi.TodoItemSchema](client.GetTodo(cmd.Context(), id))
			if err != nil {
				if status, ok := errors.AsType[*api.ResponseStatusError](err); ok && status.StatusCode == http.StatusNotFound {
					return errors.New("todo unavailable. Check the current account and the ID in life-ustc workspace todo list")
				}
				return fmt.Errorf("could not read todo: %w", api.SafeResponseError(err))
			}
			return showTodo(id, item, raw)
		},
	}
}

func showTodo(id string, item *openapi.TodoItemSchema, raw json.RawMessage) error {
	// The model alone would turn omitted fields into an unfinished task
	// with no deadline or notes. Preserve the wire timestamps for scripts.
	var fields struct {
		Completed *bool           `json:"completed"`
		Content   json.RawMessage `json:"content"`
		DueAt     json.RawMessage `json:"dueAt"`
	}
	if item.Id != id || item.Title == "" || !item.Priority.Valid() ||
		item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() || json.Unmarshal(raw, &fields) != nil ||
		fields.Completed == nil || fields.Content == nil || fields.DueAt == nil {
		return errors.New("invalid todo response. Check the ID in life-ustc workspace todo list")
	}
	if output.IsJSON() {
		return output.JSON(raw)
	}
	status := "Pending"
	if item.Completed {
		status = "Completed"
	}
	due := "No deadline"
	if item.DueAt != nil {
		due = timeutil.FormatDeadline(*item.DueAt) + " (Shanghai)"
	}
	output.Bold(output.Literal(item.Title).String())
	output.WrappedKV([]output.KVPair{
		{Key: "Status", Value: status},
		{Key: "Priority", Value: item.Priority},
		{Key: "Due", Value: due},
	}, "")
	fmt.Printf("  ID: %s\n", output.Literal(item.Id))
	if item.Content != nil && *item.Content != "" {
		output.Bold("\n  Notes")
		for line := range strings.SplitSeq(strings.ReplaceAll(*item.Content, "\r\n", "\n"), "\n") {
			fmt.Printf("  %s\n", output.Literal(line))
		}
	}
	return nil
}

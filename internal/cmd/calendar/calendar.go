package calendar

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdSubscription() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "subscription [command]",
		Short: "Manage section subscriptions",
		Long: `Use preview to find the right section. Preview, add and remove treat
positional numbers as internal section IDs. Use --code for numeric course
codes. Import treats every argument as a code. Kind accepts a section JW ID.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCalendarGet(cmd)
		},
	}
	list := newCmdGet()
	list.Use = "list"
	cmd.AddCommand(list)
	cmd.AddCommand(newSelectionCommand("preview", "Review sections without changing subscriptions", ""))
	cmd.AddCommand(newSelectionCommand("add", "Subscribe to sections", openapi.CalendarSubscriptionBatchRequestSchemaActionAdd))
	cmd.AddCommand(newSelectionCommand("remove", "Unsubscribe from sections", openapi.CalendarSubscriptionBatchRequestSchemaActionRemove))
	cmd.AddCommand(newSelectionCommand("import", "Subscribe by section or course code", openapi.CalendarSubscriptionBatchRequestSchemaActionAdd))
	cmd.AddCommand(newCmdKind())
	return cmd
}

func NewCmdCalendar() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "calendar [command]",
		Short: "View calendar events and iCal feeds",
		Args:  cobra.NoArgs,
	}
	feed := newCmdGet()
	feed.Use = "feed"
	feed.Short = "Show your iCal feed"
	export := newCmdGet()
	export.Use = "export"
	export.Short = "Export your iCal feed URL"
	cmd.AddCommand(feed, export)
	return cmd
}

func runCalendarGet(cmd *cobra.Command) error {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.CurrentCalendarSubscriptionResponseSchema](c.GetCurrentCalendarSubscription(cmd.Context()))
	if err != nil {
		return err
	}
	if output.IsJSON() {
		return output.JSON(data)
	}

	// API returns {"subscription": {...}} — unwrap
	m := cmdutil.AsMap(data)
	sub, _ := m["subscription"].(map[string]any)
	if sub == nil {
		output.Dim("  No calendar subscription found.")
		return nil
	}

	output.KVWithTitle(calendarSubscriptionDetails(sub), "Calendar subscription")

	if sections, ok := sub["sections"].([]any); ok && len(sections) > 0 {
		fmt.Println()
		output.Bold("  Sections")
		rows := cmdutil.RowsFromAny(sections)
		output.Table(rows, subscriptionSectionColumns())
	}
	return nil
}

func subscriptionSectionColumns() []output.Column {
	return []output.Column{
		{Header: "JW ID", Key: "jwId"},
		{Header: "Code", Key: "code"},
		{Header: "Course", Key: "course.namePrimary"},
		{Header: "Semester", Key: "semester.nameCn"},
		{Header: "Kind", Key: "kind"},
	}
}

func newCmdKind() *cobra.Command {
	return &cobra.Command{
		Use:       "kind <section-jw-id> <regular|teaching_assistant|auditor>",
		Short:     "Set the identity of a subscribed section",
		ValidArgs: []string{"regular", "teaching_assistant", "auditor"},
		Args:      cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			jwID, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil || jwID <= 0 {
				return fmt.Errorf("invalid section JW ID %q", args[0])
			}
			kind := openapi.SubscriptionKindUpdateRequestSchemaKind(args[1])
			if !kind.Valid() {
				return fmt.Errorf("kind must be regular, teaching_assistant, or auditor")
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := setSubscriptionKind(cmd.Context(), client, jwID, kind)
			if err != nil {
				return err
			}
			return output.OutputDetail(data, []output.FieldDef{
				{Key: "sectionJwId", Label: "Section JW ID"},
				{Key: "kind", Label: "Kind"},
			}, "Subscription identity")
		},
	}
}

func setSubscriptionKind(ctx context.Context, client *api.TypedClient, jwID int64, kind openapi.SubscriptionKindUpdateRequestSchemaKind) (any, error) {
	return api.ParseResponse[openapi.SubscriptionKindUpdateResponseSchema](client.PatchApiWorkspaceSubscriptionsJwId(
		ctx, jwID,
		openapi.PatchApiWorkspaceSubscriptionsJwIdJSONRequestBody{Kind: kind},
	))
}

func calendarSubscriptionDetails(sub map[string]any) []output.KVPair {
	calendarFeed := "Unavailable (log in again to grant workspace.calendar-feed:read)"
	if calendarURL, ok := sub["calendarUrl"].(string); ok && strings.TrimSpace(calendarURL) != "" {
		calendarFeed = output.Hyperlink(calendarURL, calendarURL)
	}
	note, _ := sub["note"].(string)
	return []output.KVPair{
		{Key: "URL", Value: calendarFeed},
		{Key: "Note", Value: note},
	}
}

func newCmdGet() *cobra.Command {
	return &cobra.Command{
		Use:   "get",
		Short: "Show your calendar subscription",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCalendarGet(cmd)
		},
	}
}

func outputCalendarBatchResult(data any) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.KVWithTitle([]output.KVPair{
		{Key: "Action", Value: m["action"]},
		{Key: "Added", Value: m["addedCount"]},
		{Key: "Removed", Value: m["removedCount"]},
		{Key: "Unchanged", Value: m["unchangedCount"]},
	}, "Subscription changes")
	fmt.Println()
	return outputCalendarMatchResult(data)
}

func outputCalendarMatchResult(data any) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	unmatchedCodes, _ := m["unmatchedCodes"].([]any)
	unmatchedSectionIds, _ := m["unmatchedSectionIds"].([]any)
	if len(unmatchedCodes) > 0 || len(unmatchedSectionIds) > 0 {
		output.Warning(fmt.Sprintf("Unmatched: %d code(s), %d section ID(s)", len(unmatchedCodes), len(unmatchedSectionIds)))
	}
	list := cmdutil.NewListResult(data, "sections")
	if len(list.Rows) == 0 {
		output.Dim("  No sections matched.")
		return nil
	}
	return cmdutil.OutputCatalogRows(list, cmdutil.RelatedSectionColumns(
		output.Column{Header: "Course", Key: "course.namePrimary"},
		output.Column{Header: "Semester", Key: "semester.nameCn"},
	))
}

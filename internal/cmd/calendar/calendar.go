package calendar

import (
	"context"
	"errors"
	"fmt"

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
		Short: "Manage saved sections and your roles",
		Long: `Saving a section adds its timetable, exams and assignments to your personal
schedule with default reminders. It does not enroll you at the university.
Removing a section also removes the favorite.

Use preview to find the right section. Preview, add and remove treat
positional numbers as internal section IDs. Use --code for numeric course
codes. Import treats every argument as a code. Kind accepts a section JW ID.

Use workspace calendar feed for the private iCal URL. The full JSON response
can contain this link. Choose only the fields you need when sharing output.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCalendarGet(cmd, false)
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List saved sections and your roles",
		Long:  "List saved sections and your roles. The full JSON response can include your private iCal URL.",
		Args:  cobra.NoArgs,
		RunE:  cmd.RunE,
	})
	cmd.AddCommand(newSelectionCommand("preview", "Review sections without changing your schedule", ""))
	cmd.AddCommand(newSelectionCommand("add", "Save sections to your schedule", openapi.CalendarSubscriptionBatchRequestSchemaActionAdd))
	cmd.AddCommand(newSelectionCommand("remove", "Remove saved sections from your schedule", openapi.CalendarSubscriptionBatchRequestSchemaActionRemove))
	cmd.AddCommand(newSelectionCommand("import", "Save sections by section or course code", openapi.CalendarSubscriptionBatchRequestSchemaActionAdd))
	cmd.AddCommand(newCmdKind())
	return cmd
}

func NewCmdCalendar() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "calendar [command]",
		Short: "View calendar events and iCal feeds",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(
		newFeedCommand("feed", "Show your private iCal feed URL"),
		newFeedCommand("export", "Export your private iCal feed URL"),
	)
	return cmd
}

func newFeedCommand(name, description string) *cobra.Command {
	return &cobra.Command{
		Use:   name,
		Short: description,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCalendarGet(cmd, true)
		},
	}
}

func runCalendarGet(cmd *cobra.Command, showFeed bool) error {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.CurrentCalendarSubscriptionResponseSchema](c.GetCurrentCalendarSubscription(cmd.Context()))
	if err != nil {
		return fmt.Errorf("could not read your scheduled sections: %w", api.SafeResponseError(err))
	}
	if output.IsJSON() {
		// A jq runtime error can echo the entire input, including the feed URL.
		if err := output.JSON(data); err != nil {
			if output.Current.JQ != "" {
				return errors.New("could not produce the requested section membership output. Check the --jq filter")
			}
			return err
		}
		return nil
	}

	// API returns {"subscription": {...}} — unwrap
	m := cmdutil.AsMap(data)
	sub, _ := m["subscription"].(map[string]any)
	if sub == nil {
		output.Dim("  No calendar subscription found.")
		return nil
	}

	if showFeed {
		output.KVWithTitle(calendarSubscriptionDetails(sub), "Calendar subscription")
	} else {
		note, _ := sub["note"].(string)
		output.WrappedKV([]output.KVPair{{Key: "Note", Value: output.Literal(note), SkipEmpty: true}}, "Sections in your schedule")
		output.Info("For your private feed URL, run")
		output.Info("life-ustc workspace calendar feed")
	}

	list := cmdutil.NewListResult(sub, "sections")
	if len(list.Rows) == 0 {
		output.Info("No sections in your schedule.")
		return nil
	}
	fmt.Println()
	output.Bold("  Sections")
	return cmdutil.OutputCatalogRows(list, subscriptionSectionColumns())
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
		Use:   "kind <section-jw-id> <regular|teaching_assistant|auditor>",
		Short: "Change your role in a section on your schedule",
		Long:  "Use the section JW ID shown by workspace subscription list to set your role.",
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 1 {
				return []string{"regular", "teaching_assistant", "auditor"}, cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveNoFileComp
		},
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			jwID, err := cmdutil.ParseCatalogID("section JW ID", args[0])
			if err != nil {
				return err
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
			}, "Section role")
		},
	}
}

func setSubscriptionKind(ctx context.Context, client *api.TypedClient, jwID int64, kind openapi.SubscriptionKindUpdateRequestSchemaKind) (any, error) {
	saved, err := api.ReadTypedResponse[openapi.SubscriptionKindUpdateResponseSchema](client.PatchApiWorkspaceSubscriptionsJwId(
		ctx, jwID,
		openapi.PatchApiWorkspaceSubscriptionsJwIdJSONRequestBody{Kind: kind},
	))
	if err != nil {
		if api.WriteRejected(err) {
			return nil, fmt.Errorf("role change rejected: %w", api.SafeResponseError(err))
		}
		return nil, fmt.Errorf("could not confirm the role change (%w).\n%s", api.SafeResponseError(err), checkSubscriptions)
	}
	if int64(saved.SectionJwId) != jwID || string(saved.Kind) != string(kind) {
		return nil, errors.New("could not confirm the role change.\n" + checkSubscriptions)
	}
	return api.PresentationData(saved)
}

const checkSubscriptions = "Check on the same server before retrying\nlife-ustc workspace subscription list"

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
	}, "Section membership changes")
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

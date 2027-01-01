package young_workspace

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

// NewCmdYoungEventSubscription manages personal Young event subscriptions.
func NewCmdYoungEventSubscription() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "young-event-subscription <command>",
		Aliases: []string{"young-event-subscriptions"},
		Short:   "Manage saved activities and their reminders",
		Args:    cobra.NoArgs,
	}
	cmd.AddCommand(newEventSubscriptionList(), newEventSubscriptionGet(), newEventSubscriptionSet())
	return cmd
}

func newEventSubscriptionList() *cobra.Command {
	var page, limit int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your saved Young activities",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cmdutil.ValidatePaginate(cmd, limit); err != nil {
				return err
			}
			params, err := listParams(page, limit)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchList(
				cmd,
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchEventSubscriptionPage(ctx, client, query)
				},
				params,
				cmdutil.PageOptions{
					Path: youngutil.YoungEventSubscriptionsPath, Key: "data", IdentityKey: "youngId",
					PageSize: 100, MaxPage: 100000, Limit: limit,
				},
			)
			if err != nil {
				return err
			}
			list := subscriptionListWithTimeZone(data)
			return youngutil.OutputNamedList(list, "Young ID", []output.Column{
				{Header: "Start", Key: "start"},
				{Header: "Reminders", Key: "reminders"},
			}, func(row map[string]any) map[string]any {
				return map[string]any{
					"name":  output.Resolve(row, "event.name"),
					"id":    row["youngId"],
					"start": campusTime(output.Resolve(row, "event.startAt")),
					"reminders": fmt.Sprintf("Signup %s, Deadline %s, Start %s",
						output.FormatCell(row["remindSignup"]), output.FormatCell(row["remindDeadline"]), output.FormatCell(row["remindStart"])),
				}
			})
		},
	}
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of activities per page")
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func newEventSubscriptionGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <young-id>",
		Aliases: []string{"show"},
		Short:   "Check whether a Young activity is saved",
		Long:    "Check activity reminders. The JSON field subscribed reports whether you saved this activity directly. Removing it disables its reminders.",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			youngID, err := youngutil.RequireID(args[0], "<young-id>")
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			state, err := api.ReadTypedResponse[openapi.YoungEventSubscriptionStateSchema](client.GetApiWorkspaceYoungEventSubscriptionsYoungId(cmd.Context(), youngID))
			return showEventSubscription(state, err, youngID, nil)
		},
	}
}

func newEventSubscriptionSet() *cobra.Command {
	var subscribed, remindSignup, remindDeadline, remindStart string
	cmd := &cobra.Command{
		Use:   "set <young-id>",
		Short: "Save or remove a Young activity, or adjust its reminders",
		Long:  "Saving an activity adds it to your calendar when timed and enables all reminders by default. On a saved activity, omitted reminder flags keep their current values. Removing it turns off all reminders.",
		Example: "  life-ustc workspace young-event-subscription set \"$young_id\" --subscribed true --remind-deadline false\n" +
			"  life-ustc workspace young-event-subscription get \"$young_id\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			youngID, err := youngutil.RequireID(args[0], "<young-id>")
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("subscribed") {
				return fmt.Errorf("--subscribed is required (true or false)")
			}
			subscribedValue, err := parseBoolValue("--subscribed", subscribed)
			if err != nil {
				return err
			}
			body := openapi.PutApiWorkspaceYoungEventSubscriptionsYoungIdJSONRequestBody{Subscribed: subscribedValue}
			if cmd.Flags().Changed("remind-signup") {
				value, err := parseBoolValue("--remind-signup", remindSignup)
				if err != nil {
					return err
				}
				body.RemindSignup = &value
			}
			if cmd.Flags().Changed("remind-deadline") {
				value, err := parseBoolValue("--remind-deadline", remindDeadline)
				if err != nil {
					return err
				}
				body.RemindDeadline = &value
			}
			if cmd.Flags().Changed("remind-start") {
				value, err := parseBoolValue("--remind-start", remindStart)
				if err != nil {
					return err
				}
				body.RemindStart = &value
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			state, err := api.ReadTypedResponse[openapi.YoungEventSubscriptionStateSchema](client.PutApiWorkspaceYoungEventSubscriptionsYoungId(cmd.Context(), youngID, body))
			return showEventSubscription(state, err, youngID, &body)
		},
	}
	cmd.Flags().StringVar(&subscribed, "subscribed", "", "Save the activity (true) or remove it (false)")
	cmd.Flags().StringVar(&remindSignup, "remind-signup", "", "Notify when signup opens (true or false)")
	cmd.Flags().StringVar(&remindDeadline, "remind-deadline", "", "Notify 24 hours before signup closes (true or false)")
	cmd.Flags().StringVar(&remindStart, "remind-start", "", "Notify one hour before the event starts (true or false)")
	return cmd
}

// NewCmdYoungOrganizerSubscription manages saved Young organizers.
func NewCmdYoungOrganizerSubscription() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "young-organizer-subscription <command>",
		Aliases: []string{"young-organizer-subscriptions"},
		Short:   "Manage saved Young organizers",
		Args:    cobra.NoArgs,
	}
	cmd.AddCommand(newOrganizerSubscriptionList(), newOrganizerSubscriptionGet(), newOrganizerSubscriptionSet())
	return cmd
}

func newOrganizerSubscriptionList() *cobra.Command {
	var page, limit int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your saved Young organizers",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cmdutil.ValidatePaginate(cmd, limit); err != nil {
				return err
			}
			params, err := listParams(page, limit)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchList(
				cmd,
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchOrganizerSubscriptionPage(ctx, client, query)
				},
				params,
				cmdutil.PageOptions{
					Path: youngutil.YoungOrganizerSubscriptionsPath, Key: "data", IdentityKey: "organizerId",
					PageSize: 100, MaxPage: 100000, Limit: limit,
				},
			)
			if err != nil {
				return err
			}
			list := subscriptionListWithTimeZone(data)
			return youngutil.OutputNamedList(list, "Organizer ID", []output.Column{
				{Header: "Saved", Key: "saved"},
			}, func(row map[string]any) map[string]any {
				return map[string]any{
					"name":  output.Resolve(row, "organizer.name"),
					"id":    row["organizerId"],
					"saved": campusTime(row["createdAt"]),
				}
			})
		},
	}
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of organizers per page")
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func newOrganizerSubscriptionGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <organizer-id>",
		Aliases: []string{"show"},
		Short:   "Check whether a Young organizer is saved",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			organizerID, err := youngutil.RequireID(args[0], "<organizer-id>")
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			state, err := api.ReadTypedResponse[openapi.YoungOrganizerSubscriptionStateSchema](client.GetApiWorkspaceYoungOrganizerSubscriptionsOrganizerId(cmd.Context(), organizerID))
			return showOrganizerSubscription(state, err, organizerID, nil)
		},
	}
}

func newOrganizerSubscriptionSet() *cobra.Command {
	var subscribed string
	cmd := &cobra.Command{
		Use:   "set <organizer-id>",
		Short: "Save or remove a Young organizer",
		Long:  "Save an organizer for new activities and updates. Save individual activities to add them to your calendar and enable their reminders.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			organizerID, err := youngutil.RequireID(args[0], "<organizer-id>")
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("subscribed") {
				return fmt.Errorf("--subscribed is required (true or false)")
			}
			subscribedValue, err := parseBoolValue("--subscribed", subscribed)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			body := openapi.YoungOrganizerSubscriptionRequestSchema{Subscribed: subscribedValue}
			state, err := api.ReadTypedResponse[openapi.YoungOrganizerSubscriptionStateSchema](client.PutApiWorkspaceYoungOrganizerSubscriptionsOrganizerId(cmd.Context(), organizerID, body))
			return showOrganizerSubscription(state, err, organizerID, &body)
		},
	}
	cmd.Flags().StringVar(&subscribed, "subscribed", "", "Save the organizer (true) or remove it (false)")
	return cmd
}

// NewCmdYoungNotification manages personal Young activity notifications.
func NewCmdYoungNotification() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "young-notification <command>",
		Aliases: []string{"young-notifications"},
		Short:   "Read Young activity notifications",
		Args:    cobra.NoArgs,
	}
	cmd.AddCommand(newNotificationList(), newNotificationRead())
	return cmd
}

func newNotificationList() *cobra.Command {
	var page, limit int
	var unread bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your Young notifications",
		Example: "  life-ustc workspace young-notification list --unread --limit 10",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cmdutil.ValidatePaginate(cmd, limit); err != nil {
				return err
			}
			params, err := listParams(page, limit)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("unread") {
				params.Set("unread", strconv.FormatBool(unread))
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchList(
				cmd,
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchNotificationPage(ctx, client, query)
				},
				params,
				cmdutil.PageOptions{
					Path: youngutil.YoungNotificationsPath, Key: "data", IdentityKey: "id",
					PageSize: 100, MaxPage: 100000, Limit: limit,
				},
			)
			if err != nil {
				return err
			}
			return outputNotifications(cmdutil.NewListResult(data, "data"))
		},
	}
	cmd.Flags().BoolVar(&unread, "unread", false, "Show unread notifications only (default: all notifications)")
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of notifications per page")
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func subscriptionListWithTimeZone(data any) cmdutil.ListResult {
	list := cmdutil.NewListResult(data, "data")
	if !output.IsJSON() && len(list.Rows) > 0 {
		output.Dim("  Times in Asia/Shanghai")
	}
	return list
}

func campusTime(value any) string {
	raw, _ := value.(string)
	if at, ok := timeutil.ParseAPI(raw); ok && !at.IsZero() {
		return timeutil.FormatDeadline(at)
	}
	return "-"
}

func outputNotifications(list cmdutil.ListResult) error {
	if output.IsJSON() {
		return output.JSON(list.Raw)
	}
	rows := make([]map[string]any, len(list.Rows))
	for i, alert := range list.Rows {
		read := "Unread"
		if alert["readAt"] != nil {
			read = campusTime(alert["readAt"])
		}
		rows[i] = map[string]any{
			"id": alert["id"], "title": alert["title"], "kind": alert["kind"],
			"created": campusTime(alert["createdAt"]), "read": read,
			"youngId": alert["youngId"], "organizerId": alert["organizerId"],
		}
	}
	columns := []output.Column{
		{Header: "Created (Shanghai)", Key: "created"},
		{Header: "Title", Key: "title"},
		{Header: "Kind", Key: "kind"},
		{Header: "Read (Shanghai)", Key: "read"},
		{Header: "Notification ID", Key: "id"},
		{Header: "Young ID", Key: "youngId"},
		{Header: "Organizer ID", Key: "organizerId"},
	}
	return output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		output.Dim("Times in Asia/Shanghai")
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(output.FormatCellPlain(row["title"]) + " · " + output.FormatCellPlain(row["kind"]))
			read := row["read"].(string)
			if read != "Unread" {
				read = "Read " + read
			}
			fmt.Printf("%s · %s\n", row["created"], read)
			fmt.Printf("Notification ID %s\n", output.FormatCellPlain(row["id"]))
			var refs []string
			if id := row["youngId"]; id != nil {
				refs = append(refs, "Young ID "+output.FormatCellPlain(id))
			}
			if id := row["organizerId"]; id != nil {
				refs = append(refs, "Organizer ID "+output.FormatCellPlain(id))
			}
			if len(refs) != 0 {
				output.Dim(strings.Join(refs, " · "))
			}
		}
	})
}

func newNotificationRead() *cobra.Command {
	return &cobra.Command{
		Use:   "read <notification-id>",
		Short: "Mark a Young notification as read",
		Long:  "Copy the Notification ID from the list to mark one alert as read. Young ID and Organizer ID identify different records.",
		Example: "  life-ustc workspace young-notification list --unread --limit 10\n" +
			"  life-ustc workspace young-notification read \"$notification_id\"",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			notificationID, err := youngutil.RequireID(args[0], "<notification-id>")
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			receipt, err := api.ReadTypedResponse[openapi.YoungNotificationReadSchema](client.PostApiWorkspaceYoungNotificationsIdRead(cmd.Context(), notificationID))
			const check = "Check 'life-ustc workspace young-notification list' before retrying"
			if err != nil {
				return fmt.Errorf("could not confirm read status (%w). %s", err, check)
			}
			if receipt.Id != notificationID || !receipt.Success {
				return fmt.Errorf("could not confirm read status for this notification. %s", check)
			}
			return cmdutil.WriteResult(receipt, "Marked notification "+notificationID+" as read.")
		},
	}
}

func listParams(page, limit int) (url.Values, error) {
	return youngutil.PageParams(page, limit)
}

func parseBoolValue(flag, value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value != "true" && value != "false" {
		return false, fmt.Errorf("%s must be true or false", flag)
	}
	return value == "true", nil
}

func fetchEventSubscriptionPage(ctx context.Context, client *api.TypedClient, query url.Values) (any, error) {
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	var paramUnread *openapi.GetApiWorkspaceYoungEventSubscriptionsParamsUnread
	if value := query.Get("unread"); value != "" {
		converted := openapi.GetApiWorkspaceYoungEventSubscriptionsParamsUnread(value)
		paramUnread = &converted
	}
	params := openapi.GetApiWorkspaceYoungEventSubscriptionsParams{Page: paramPage,
		PageSize: paramPageSize,
		Unread:   paramUnread}
	return api.ParseResponse[openapi.YoungEventSubscriptionListSchema](client.GetApiWorkspaceYoungEventSubscriptions(ctx, &params))
}

func fetchOrganizerSubscriptionPage(ctx context.Context, client *api.TypedClient, query url.Values) (any, error) {
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	var paramUnread *openapi.GetApiWorkspaceYoungOrganizerSubscriptionsParamsUnread
	if value := query.Get("unread"); value != "" {
		converted := openapi.GetApiWorkspaceYoungOrganizerSubscriptionsParamsUnread(value)
		paramUnread = &converted
	}
	params := openapi.GetApiWorkspaceYoungOrganizerSubscriptionsParams{Page: paramPage,
		PageSize: paramPageSize,
		Unread:   paramUnread}
	return api.ParseResponse[openapi.YoungOrganizerSubscriptionListSchema](client.GetApiWorkspaceYoungOrganizerSubscriptions(ctx, &params))
}

func fetchNotificationPage(ctx context.Context, client *api.TypedClient, query url.Values) (any, error) {
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	var paramUnread *openapi.GetApiWorkspaceYoungNotificationsParamsUnread
	if value := query.Get("unread"); value != "" {
		converted := openapi.GetApiWorkspaceYoungNotificationsParamsUnread(value)
		paramUnread = &converted
	}
	params := openapi.GetApiWorkspaceYoungNotificationsParams{Page: paramPage,
		PageSize: paramPageSize,
		Unread:   paramUnread}
	return api.ParseResponse[openapi.YoungNotificationListSchema](client.GetApiWorkspaceYoungNotifications(ctx, &params))
}

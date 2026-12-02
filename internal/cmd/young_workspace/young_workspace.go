package young_workspace

import (
	"context"
	"fmt"
	"github.com/Life-USTC/client-core/server/openapi"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
)

// NewCmdYoungEventSubscription manages personal Young event subscriptions.
func NewCmdYoungEventSubscription() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "young-event-subscription <command>",
		Aliases: []string{"young-event-subscriptions"},
		Short:   "Manage Young event subscriptions",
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
		Short:   "List your Young event subscriptions",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			params, err := listParams(page, limit)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchAllIfUnpaged(
				cmd.Context(),
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchEventSubscriptionPage(ctx, client, query)
				},
				youngutil.YoungEventSubscriptionsPath,
				params,
				"data",
				100,
				"youngId",
			)
			if err != nil {
				return err
			}
			list := cmdutil.NewListResult(data, "data")
			return output.OutputList(list.Raw, list.Rows, []output.Column{
				{Header: "Young ID", Key: "youngId"},
				{Header: "Name", Key: "event.name"},
				{Header: "Start", Key: "event.startAt"},
				{Header: "Signup", Key: "remindSignup"},
				{Header: "Deadline", Key: "remindDeadline"},
				{Header: "Start reminder", Key: "remindStart"},
			}, list.Total, list.Page)
		},
	}
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of subscriptions per page")
	return cmd
}

func newEventSubscriptionGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <young-id>",
		Aliases: []string{"show"},
		Short:   "Read one Young event subscription state",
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
			data, err := api.ParseResponse[openapi.YoungEventSubscriptionStateSchema](client.GetApiWorkspaceYoungEventSubscriptionsYoungId(cmd.Context(), youngID))
			if err != nil {
				return err
			}
			return output.OutputDetail(data, eventSubscriptionFields(), "Young event subscription")
		},
	}
}

func newEventSubscriptionSet() *cobra.Command {
	var subscribed, remindSignup, remindDeadline, remindStart string
	cmd := &cobra.Command{
		Use:   "set <young-id>",
		Short: "Set a Young event subscription and reminder flags",
		Args:  cobra.ExactArgs(1),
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
			data, err := api.ParseResponse[openapi.YoungEventSubscriptionStateSchema](client.PutApiWorkspaceYoungEventSubscriptionsYoungId(cmd.Context(), youngID, body))
			if err != nil {
				return err
			}
			return output.OutputDetail(data, eventSubscriptionFields(), "Young event subscription")
		},
	}
	cmd.Flags().StringVar(&subscribed, "subscribed", "", "Subscribe (true) or unsubscribe (false)")
	cmd.Flags().StringVar(&remindSignup, "remind-signup", "", "Notify when signup opens (true or false)")
	cmd.Flags().StringVar(&remindDeadline, "remind-deadline", "", "Notify 24 hours before signup closes (true or false)")
	cmd.Flags().StringVar(&remindStart, "remind-start", "", "Notify one hour before the event starts (true or false)")
	return cmd
}

func eventSubscriptionFields() []output.FieldDef {
	return []output.FieldDef{
		{Key: "youngId", Label: "Young ID"},
		{Key: "subscribed", Label: "Subscribed"},
		{Key: "remindSignup", Label: "Signup reminder"},
		{Key: "remindDeadline", Label: "Deadline reminder"},
		{Key: "remindStart", Label: "Start reminder"},
	}
}

// NewCmdYoungOrganizerSubscription manages personal Young organizer follows.
func NewCmdYoungOrganizerSubscription() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "young-organizer-subscription <command>",
		Aliases: []string{"young-organizer-subscriptions"},
		Short:   "Manage Young organizer subscriptions",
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
		Short:   "List your Young organizer subscriptions",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			params, err := listParams(page, limit)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchAllIfUnpaged(
				cmd.Context(),
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchOrganizerSubscriptionPage(ctx, client, query)
				},
				youngutil.YoungOrganizerSubscriptionsPath,
				params,
				"data",
				100,
				"organizerId",
			)
			if err != nil {
				return err
			}
			list := cmdutil.NewListResult(data, "data")
			return output.OutputList(list.Raw, list.Rows, []output.Column{
				{Header: "Organizer ID", Key: "organizerId"},
				{Header: "Name", Key: "organizer.name"},
				{Header: "Created", Key: "createdAt"},
			}, list.Total, list.Page)
		},
	}
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of subscriptions per page")
	return cmd
}

func newOrganizerSubscriptionGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <organizer-id>",
		Aliases: []string{"show"},
		Short:   "Read one Young organizer subscription state",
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
			data, err := api.ParseResponse[openapi.YoungOrganizerSubscriptionStateSchema](client.GetApiWorkspaceYoungOrganizerSubscriptionsOrganizerId(cmd.Context(), organizerID))
			if err != nil {
				return err
			}
			return output.OutputDetail(data, organizerSubscriptionFields(), "Young organizer subscription")
		},
	}
}

func newOrganizerSubscriptionSet() *cobra.Command {
	var subscribed string
	cmd := &cobra.Command{
		Use:   "set <organizer-id>",
		Short: "Set a Young organizer subscription",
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
			data, err := api.ParseResponse[openapi.YoungOrganizerSubscriptionStateSchema](client.PutApiWorkspaceYoungOrganizerSubscriptionsOrganizerId(cmd.Context(), organizerID, openapi.PutApiWorkspaceYoungOrganizerSubscriptionsOrganizerIdJSONRequestBody{Subscribed: subscribedValue}))
			if err != nil {
				return err
			}
			return output.OutputDetail(data, organizerSubscriptionFields(), "Young organizer subscription")
		},
	}
	cmd.Flags().StringVar(&subscribed, "subscribed", "", "Follow (true) or unfollow (false)")
	return cmd
}

func organizerSubscriptionFields() []output.FieldDef {
	return []output.FieldDef{
		{Key: "organizerId", Label: "Organizer ID"},
		{Key: "subscribed", Label: "Subscribed"},
	}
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
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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
			data, err := youngutil.FetchAllIfUnpaged(
				cmd.Context(),
				func(ctx context.Context, query url.Values) (any, error) {
					return fetchNotificationPage(ctx, client, query)
				},
				youngutil.YoungNotificationsPath,
				params,
				"data",
				100,
				"id",
			)
			if err != nil {
				return err
			}
			list := cmdutil.NewListResult(data, "data")
			return output.OutputList(list.Raw, list.Rows, []output.Column{
				{Header: "Created", Key: "createdAt"},
				{Header: "Title", Key: "title"},
				{Header: "Kind", Key: "kind"},
				{Header: "Read", Key: "readAt"},
				{Header: "Young ID", Key: "youngId"},
				{Header: "Organizer ID", Key: "organizerId"},
			}, list.Total, list.Page)
		},
	}
	cmd.Flags().BoolVar(&unread, "unread", false, "Show only unread notifications (or false for read notifications)")
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Number of notifications per page")
	return cmd
}

func newNotificationRead() *cobra.Command {
	return &cobra.Command{
		Use:   "read <notification-id>",
		Short: "Mark a Young notification as read",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			notificationID, err := youngutil.RequireID(args[0], "<notification-id>")
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.YoungNotificationReadSchema](client.PostApiWorkspaceYoungNotificationsIdRead(cmd.Context(), notificationID))
			if err != nil {
				return err
			}
			return output.OutputDetail(data, []output.FieldDef{
				{Key: "id", Label: "Notification ID"},
				{Key: "success", Label: "Success"},
			}, "Young notification")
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

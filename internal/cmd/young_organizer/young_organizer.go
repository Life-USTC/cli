package young_organizer

import (
	"context"
	"maps"
	"net/url"
	"strings"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
)

type listOpts struct {
	search   string
	page     int
	pageSize int
}

// NewCmdYoungOrganizer exposes the public organizer view for Young events.
func NewCmdYoungOrganizer() *cobra.Command {
	opts := listOpts{}
	cmd := &cobra.Command{
		Use:     "young-organizer [command]",
		Aliases: []string{"young-organizers"},
		Short:   "Browse second-classroom organizers",
		Long:    "List and view normalized Young (second-classroom) organizers.",
		Example: `  # List organizers
  life-ustc catalog young-organizer list

  # View organizer metadata and activity counts
  life-ustc catalog young-organizer get <organizer-id>

  # List the organizer's activities
  life-ustc catalog young-event --organizer-id <organizer-id>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd, opts)
		},
	}
	addListFlags(cmd, &opts)
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdGet())
	return cmd
}

func addListFlags(cmd *cobra.Command, opts *listOpts) {
	cmd.Flags().StringVarP(&opts.search, "search", "s", "", "Search organizer names")
	cmd.Flags().IntVarP(&opts.page, "page", "p", 0, "Page number")
	cmd.Flags().IntVarP(&opts.pageSize, "limit", "L", 0, "Number of organizers per page")
	cmdutil.AddPaginateFlag(cmd)
}

func newCmdList() *cobra.Command {
	opts := listOpts{}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List Young organizers",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd, opts)
		},
	}
	addListFlags(cmd, &opts)
	return cmd
}

func buildListParams(opts listOpts) (url.Values, error) {
	params, err := youngutil.PageParams(opts.page, opts.pageSize)
	if err != nil {
		return nil, err
	}
	if search := strings.TrimSpace(opts.search); search != "" {
		params.Set("search", search)
	}
	return params, nil
}

func runList(cmd *cobra.Command, opts listOpts) error {
	if err := cmdutil.ValidatePaginate(cmd, opts.pageSize); err != nil {
		return err
	}
	params, err := buildListParams(opts)
	if err != nil {
		return err
	}
	client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := youngutil.FetchList(
		cmd,
		func(ctx context.Context, query url.Values) (any, error) {
			return fetchOrganizerPage(ctx, client, query)
		},
		params,
		cmdutil.PageOptions{
			Path: youngutil.OrganizersPath, Key: "data", IdentityKey: "id",
			PageSize: 100, MaxPage: 1000, Limit: opts.pageSize,
		},
	)
	if err != nil {
		return err
	}
	list := cmdutil.NewListResult(data, "data")
	return youngutil.OutputNamedList(list, "Organizer ID", []output.Column{
		{Header: "Total", Key: "totalCount"},
		{Header: "Signup list", Key: "activeCount"},
		{Header: "Upcoming", Key: "upcomingCount"},
		{Header: "History", Key: "historyCount"},
	}, maps.Clone[map[string]any])
}

func newCmdGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <organizer-id>",
		Aliases: []string{"show"},
		Short:   "View a Young organizer",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			organizerID, err := youngutil.RequireID(args[0], "<organizer-id>")
			if err != nil {
				return err
			}
			return runGet(cmd, organizerID)
		},
	}
}

func runGet(cmd *cobra.Command, organizerID string) error {
	client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.YoungOrganizerSummarySchema](client.GetApiCatalogYoungOrganizersOrganizerId(cmd.Context(), organizerID))
	if err != nil {
		return err
	}

	return output.OutputDetail(data, []output.FieldDef{
		{Key: "id", Label: "ID"},
		{Key: "name", Label: "Name"},
		{Key: "normalizedName", Label: "Normalized name", SkipEmpty: true},
		{Key: "totalCount", Label: "Total events"},
		{Key: "activeCount", Label: "On signup list"},
		{Key: "upcomingCount", Label: "Upcoming events"},
		{Key: "historyCount", Label: "Historical events"},
	}, "Young organizer")
}

func fetchOrganizerPage(ctx context.Context, client *api.TypedClient, query url.Values) (any, error) {
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	params := openapi.GetApiCatalogYoungOrganizersParams{Search: cmdutil.StringPtrIfSet(query.Get("search")),
		Page:     paramPage,
		PageSize: paramPageSize}
	return api.ParseResponse[openapi.PaginatedYoungOrganizerResponseSchema](client.GetApiCatalogYoungOrganizers(ctx, &params))
}

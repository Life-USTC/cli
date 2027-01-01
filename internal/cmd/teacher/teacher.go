package teacher

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/tui"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdTeacher() *cobra.Command {
	var opts teacherListOpts
	cmd := &cobra.Command{
		Use:   "teacher [command]",
		Short: "Browse teachers",
		Long:  "List and view teacher profiles and their associated sections.",
		Example: `  # List all teachers
  life-ustc catalog teacher

  # Search teachers by name
  life-ustc catalog teacher -s "zhang" --locale en-us
  life-ustc catalog teacher -s 张 --limit 5

  # Open teacher search TUI in an interactive terminal
  life-ustc catalog teacher

  # View a specific teacher
  life-ustc catalog teacher get <teacher-id>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTeacherList(cmd, opts)
		},
	}
	addTeacherListFlags(cmd, &opts)
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdView())
	return cmd
}

type teacherListOpts struct {
	cmdutil.CatalogListOptions
	locale       *openapi.ListTeachersParamsLocale
	departmentID cmdutil.CatalogID
}

func runTeacherList(cmd *cobra.Command, opts teacherListOpts) error {
	locale, err := cmdutil.SelectedLocale[openapi.ListTeachersParamsLocale](cmd)
	if err != nil {
		return err
	}
	opts.locale = locale
	opts.Paginate = cmdutil.Paginating(cmd)
	useInteractive, err := opts.UseInteractive(cmd)
	if err != nil {
		return err
	}
	if useInteractive {
		c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
		if err != nil {
			return err
		}
		return tui.RunSearchTable(tui.SearchTable{
			Form: tui.SearchForm{
				Title:       "Teacher Search",
				Description: "Search by teacher name, code, department, or leave blank for recent results.",
				SearchLabel: "Teacher",
				Search:      opts.Search,
				Limit:       opts.Limit,
			},
			Columns: teacherListColumns(),
			Fetch: func(result tui.SearchResult) (tui.TableResult, error) {
				next := opts
				next.Search = result.Search
				next.Limit = result.Limit
				next.Page = result.Page
				list, err := fetchTeacherList(cmd.Context(), c, next)
				if err != nil {
					return tui.TableResult{}, err
				}
				return tui.TableResult{Rows: list.Rows, Total: list.Total, Page: list.Page}, nil
			},
			OnSelect:     cmdutil.OpenCatalogSelection(cmd, "id", runTeacherView),
			EmptyMessage: "No teachers found. Try a broader search.",
		})
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	list, err := fetchTeacherList(cmd.Context(), c, opts)
	if err != nil {
		return err
	}
	return cmdutil.OutputCatalogRows(list, teacherListColumns())
}

func fetchTeacherList(ctx context.Context, c *api.TypedClient, opts teacherListOpts) (cmdutil.ListResult, error) {
	params := openapi.ListTeachersParams{Locale: opts.locale}
	params.DepartmentId = opts.departmentID.Optional()
	params.Search, params.Name = opts.SearchFilters()
	read := func(ctx context.Context, page, limit int) (any, error) {
		params.Page = cmdutil.Int64PtrIfPositive(page)
		params.PageSize = cmdutil.Int64PtrIfPositive(limit)
		return api.ParseResponse[openapi.PaginatedTeacherResponseSchema](c.ListTeachers(ctx, &params))
	}
	return cmdutil.ReadCatalogList(ctx, read, "/api/catalog/teachers", opts.Paginate, opts.Page, opts.Limit)
}

func teacherListColumns() []output.Column {
	return []output.Column{
		{Header: "Name", Key: "namePrimary"},
		{Header: "Department", Key: "department.namePrimary"},
		{Header: "Code", Key: "code"},
		{Header: "ID", Key: "id"},
	}
}

func addTeacherListFlags(cmd *cobra.Command, opts *teacherListOpts) {
	cmdutil.AddLocaleFlag(cmd)
	cmd.Flags().Var(&opts.departmentID, "department-id", "Department ID")
	opts.AddFlags(cmd)
}

func newCmdList() *cobra.Command {
	var opts teacherListOpts
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Args:    cobra.NoArgs,
		Short:   "List teachers",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTeacherList(cmd, opts)
		},
	}
	addTeacherListFlags(cmd, &opts)
	return cmd
}

func newCmdView() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "get <teacher-id>",
		Aliases: []string{"show"},
		Short:   "View teacher details",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTeacherView(cmd, args[0])
		},
	}
	cmdutil.AddLocaleFlag(cmd)
	return cmd
}

func runTeacherView(cmd *cobra.Command, id string) error {
	teacherID, err := cmdutil.ParseCatalogID("teacher ID", id)
	if err != nil {
		return err
	}
	locale, err := cmdutil.SelectedLocale[openapi.GetTeacherParamsLocale](cmd)
	if err != nil {
		return err
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.TeacherDetailSchema](c.GetTeacher(cmd.Context(), teacherID, &openapi.GetTeacherParams{Locale: locale}))
	if err != nil {
		return cmdutil.WithCatalogSearchHint(err, `life-ustc catalog teacher list --search "teacher name or code"`)
	}
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.WrappedKV([]output.KVPair{
		{Key: "ID", Value: output.Resolve(m, "id")},
		{Key: "Code", Value: output.Resolve(m, "code")},
		{Key: "Name", Value: output.Resolve(m, "namePrimary")},
		{Key: "Other name", Value: output.Resolve(m, "nameSecondary")},
		{Key: "Department", Value: output.Resolve(m, "department.namePrimary")},
		{Key: "Title", Value: output.Resolve(m, "teacherTitle.namePrimary")},
	}, "Teacher")

	if sections, ok := m["sections"].([]any); ok && len(sections) > 0 {
		fmt.Println()
		output.Bold("  Sections")
		rows := cmdutil.RowsFromAny(sections)
		return cmdutil.OutputCatalogRows(cmdutil.ListResult{Rows: rows}, cmdutil.RelatedSectionColumns(
			output.Column{Header: "Course", Key: "course.namePrimary"},
			output.Column{Header: "Semester", Key: "semester.name"},
		))
	}
	return nil
}

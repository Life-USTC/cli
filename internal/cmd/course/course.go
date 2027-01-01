package course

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

func NewCmdCourse() *cobra.Command {
	var opts courseListOpts
	cmd := &cobra.Command{
		Use:   "course [command]",
		Short: "Browse courses",
		Long:  "List and view courses offered at USTC.",
		Example: `  # List all courses
  life-ustc catalog course

  # Search courses by keyword
  life-ustc catalog course -s "linear algebra" --locale en-us

  # Open course search TUI in an interactive terminal
  life-ustc catalog course

  # View a specific course
  life-ustc catalog course get <jw-id>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCourseList(cmd, opts)
		},
	}
	addCourseListFlags(cmd, &opts)
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdView())
	return cmd
}

type courseListOpts struct {
	cmdutil.CatalogListOptions
	locale           *openapi.ListCoursesParamsLocale
	educationLevelID cmdutil.CatalogID
	categoryID       cmdutil.CatalogID
	classTypeID      cmdutil.CatalogID
}

func runCourseList(cmd *cobra.Command, opts courseListOpts) error {
	locale, err := cmdutil.SelectedLocale[openapi.ListCoursesParamsLocale](cmd)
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
				Title:       "Course Search",
				Description: "Search by course name, code, category, or leave blank for recent results.",
				SearchLabel: "Course",
				Search:      opts.Search,
				Limit:       opts.Limit,
			},
			Columns: courseListColumns(),
			Fetch: func(result tui.SearchResult) (tui.TableResult, error) {
				next := opts
				next.Search = result.Search
				next.Limit = result.Limit
				next.Page = result.Page
				list, err := fetchCourseList(cmd.Context(), c, next)
				if err != nil {
					return tui.TableResult{}, err
				}
				return tui.TableResult{Rows: list.Rows, Total: list.Total, Page: list.Page}, nil
			},
			OnSelect:     cmdutil.OpenCatalogSelection(cmd, "jwId", runCourseView),
			EmptyMessage: "No courses found. Try a broader search.",
		})
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	list, err := fetchCourseList(cmd.Context(), c, opts)
	if err != nil {
		return err
	}
	return cmdutil.OutputCatalogRows(list, courseListColumns())
}

func fetchCourseList(ctx context.Context, c *api.TypedClient, opts courseListOpts) (cmdutil.ListResult, error) {
	params := openapi.ListCoursesParams{Locale: opts.locale}
	params.Search, params.Name = opts.SearchFilters()
	params.EducationLevelId = opts.educationLevelID.Optional()
	params.CategoryId = opts.categoryID.Optional()
	params.ClassTypeId = opts.classTypeID.Optional()
	read := func(ctx context.Context, page, limit int) (any, error) {
		params.Page = cmdutil.Int64PtrIfPositive(page)
		params.PageSize = cmdutil.Int64PtrIfPositive(limit)
		return api.ParseResponse[openapi.PaginatedCourseResponseSchema](c.ListCourses(ctx, &params))
	}
	return cmdutil.ReadCatalogList(ctx, read, "/api/catalog/courses", opts.Paginate, opts.Page, opts.Limit)
}

func courseListColumns() []output.Column {
	return []output.Column{
		{Header: "Code", Key: "code"},
		{Header: "Name", Key: "namePrimary"},
		{Header: "Level", Key: "educationLevel.namePrimary"},
		{Header: "JW ID", Key: "jwId"},
	}
}

func addCourseListFlags(cmd *cobra.Command, opts *courseListOpts) {
	cmdutil.AddLocaleFlag(cmd)
	cmd.Flags().Var(&opts.educationLevelID, "education-level-id", "Education level ID")
	cmd.Flags().Var(&opts.categoryID, "category-id", "Category ID")
	cmd.Flags().Var(&opts.classTypeID, "class-type-id", "Class type ID")
	opts.AddFlags(cmd)
}

func newCmdList() *cobra.Command {
	var opts courseListOpts
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Args:    cobra.NoArgs,
		Short:   "List courses",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCourseList(cmd, opts)
		},
	}
	addCourseListFlags(cmd, &opts)
	return cmd
}

func newCmdView() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "get <jw-id>",
		Aliases: []string{"show"},
		Short:   "View course details",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCourseView(cmd, args[0])
		},
	}
	cmdutil.AddLocaleFlag(cmd)
	return cmd
}

func runCourseView(cmd *cobra.Command, id string) error {
	jwID, err := cmdutil.ParseCatalogID("JW ID", id)
	if err != nil {
		return err
	}
	locale, err := cmdutil.SelectedLocale[openapi.GetCourseParamsLocale](cmd)
	if err != nil {
		return err
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.CourseDetailSchema](c.GetCourse(cmd.Context(), jwID, &openapi.GetCourseParams{Locale: locale}))
	if err != nil {
		return cmdutil.WithCatalogSearchHint(err, `life-ustc catalog course list --search "course name or code"`)
	}
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.WrappedKV([]output.KVPair{
		{Key: "JW ID", Value: output.Resolve(m, "jwId")},
		{Key: "Internal ID", Value: output.Resolve(m, "id")},
		{Key: "Code", Value: output.Resolve(m, "code")},
		{Key: "Name", Value: output.Resolve(m, "namePrimary")},
		{Key: "Other name", Value: output.Resolve(m, "nameSecondary")},
		{Key: "Level", Value: output.Resolve(m, "educationLevel.namePrimary")},
		{Key: "Category", Value: output.Resolve(m, "category.namePrimary")},
		{Key: "Class type", Value: output.Resolve(m, "classType.namePrimary")},
		{Key: "Gradation", Value: output.Resolve(m, "gradation.namePrimary")},
		{Key: "Course type", Value: output.Resolve(m, "type.namePrimary")},
	}, "Course")

	if sections, ok := m["sections"].([]any); ok && len(sections) > 0 {
		fmt.Println()
		output.Bold("  Sections")
		rows := cmdutil.RowsFromAny(sections)
		return cmdutil.OutputCatalogRows(cmdutil.ListResult{Rows: rows}, cmdutil.RelatedSectionColumns(
			output.Column{Header: "Semester", Key: "semester.name"},
			output.Column{Header: "Campus", Key: "campus.namePrimary"},
		))
	}
	return nil
}

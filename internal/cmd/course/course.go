package course

import (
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
  life-ustc catalog course -s "linear algebra"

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
	educationLevelID cmdutil.CatalogID
	categoryID       cmdutil.CatalogID
	classTypeID      cmdutil.CatalogID
}

func runCourseList(cmd *cobra.Command, opts courseListOpts) error {
	useInteractive, err := opts.UseInteractive(cmd)
	if err != nil {
		return err
	}
	if useInteractive {
		c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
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
				list, err := fetchCourseList(c, next)
				if err != nil {
					return tui.TableResult{}, err
				}
				return tui.TableResult{Rows: list.Rows, Total: list.Total, Page: list.Page}, nil
			},
			OnSelect: func(row map[string]any) error {
				return runCourseView(cmd, fmt.Sprint(row["jwId"]))
			},
			EmptyMessage: "No courses found. Try a broader search.",
		})
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
	if err != nil {
		return err
	}
	list, err := fetchCourseList(c, opts)
	if err != nil {
		return err
	}
	return output.OutputList(list.Raw, list.Rows, courseListColumns(), list.Total, list.Page)
}

func fetchCourseList(c *api.TypedClient, opts courseListOpts) (cmdutil.ListResult, error) {
	params := openapi.ListCoursesParams{}
	params.Search, params.Name = opts.SearchFilters()
	params.EducationLevelId = opts.educationLevelID.Optional()
	params.CategoryId = opts.categoryID.Optional()
	params.ClassTypeId = opts.classTypeID.Optional()
	params.Page = cmdutil.Int64PtrIfPositive(opts.Page)
	params.PageSize = cmdutil.Int64PtrIfPositive(opts.Limit)
	data, err := api.ParseResponse[openapi.PaginatedCourseResponseSchema](c.ListCourses(api.Ctx(), &params))
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	return cmdutil.NewListResult(data, "data").FinalizeServerSide(opts.Limit), nil
}

func courseListColumns() []output.Column {
	return []output.Column{
		{Header: "Code", Key: "code"},
		{Header: "Name", Key: "namePrimary"},
		{Header: "Level", Key: "educationLevel.name"},
		{Header: "JW ID", Key: "jwId"},
	}
}

func addCourseListFlags(cmd *cobra.Command, opts *courseListOpts) {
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
	return &cobra.Command{
		Use:     "get <jw-id>",
		Aliases: []string{"show"},
		Short:   "View course details",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCourseView(cmd, args[0])
		},
	}
}

func runCourseView(cmd *cobra.Command, id string) error {
	jwID, err := cmdutil.ParseCatalogID("JW ID", id)
	if err != nil {
		return err
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.CourseDetailSchema](c.GetCourse(api.Ctx(), jwID, nil))
	if err != nil {
		return err
	}
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.KVWithTitle([]output.KVPair{
		{Key: "JW ID", Value: output.Resolve(m, "jwId")},
		{Key: "Internal ID", Value: output.Resolve(m, "id")},
		{Key: "Code", Value: output.Resolve(m, "code")},
		{Key: "Name", Value: output.Resolve(m, "namePrimary")},
		{Key: "Name (EN)", Value: output.Resolve(m, "nameSecondary")},
		{Key: "Level", Value: output.Resolve(m, "educationLevel.name")},
		{Key: "Category", Value: output.Resolve(m, "category.name")},
		{Key: "Class type", Value: output.Resolve(m, "classType.name")},
		{Key: "Gradation", Value: output.Resolve(m, "gradation.name")},
		{Key: "Course type", Value: output.Resolve(m, "type.name")},
	}, "Course")

	if sections, ok := m["sections"].([]any); ok && len(sections) > 0 {
		fmt.Println()
		output.Bold("  Sections")
		rows := cmdutil.RowsFromAny(sections)
		output.Table(rows, cmdutil.RelatedSectionColumns(
			output.Column{Header: "Semester", Key: "semester.name"},
			output.Column{Header: "Campus", Key: "campus.name"},
		))
	}
	return nil
}

package section

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/tui"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

// normalizeScheduleRow converts raw integer fields to display-friendly strings.
func normalizeScheduleRow(row map[string]any) {
	if name, ok := cmdutil.FormatWeekday(row["weekday"]); ok {
		row["weekday"] = name
	}
	for _, k := range []string{"startTime", "endTime"} {
		if formatted, ok := cmdutil.FormatHHMM(row[k]); ok {
			row[k] = formatted
		}
	}
}

func NewCmdSection() *cobra.Command {
	var opts sectionListOpts
	cmd := &cobra.Command{
		Use:   "section [command]",
		Short: "Browse class sections",
		Long:  "List, view, and manage class sections including schedules and calendars.",
		Example: `  # List all sections
  life-ustc catalog section

  # Search sections by keyword
  life-ustc catalog section -s "calculus"

  # Open section search TUI in an interactive terminal
  life-ustc catalog section

  # View a specific section
  life-ustc catalog section get <jw-id>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSectionList(cmd, opts)
		},
	}
	addSectionListFlags(cmd, &opts)
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdView())
	cmd.AddCommand(newCmdSchedules())
	cmd.AddCommand(newCmdCalendar())
	cmd.AddCommand(newCmdMatchCodes())
	return cmd
}

type sectionListOpts struct {
	cmdutil.CatalogListOptions
	courseID     cmdutil.CatalogID
	semesterID   cmdutil.CatalogID
	campusID     cmdutil.CatalogID
	departmentID cmdutil.CatalogID
	teacherID    cmdutil.CatalogID
	ids          string
}

func runSectionList(cmd *cobra.Command, opts sectionListOpts) error {
	if cmd.Flags().Changed("ids") {
		ids := strings.Split(opts.ids, ",")
		if len(ids) > 100 {
			return fmt.Errorf("--ids accepts at most 100 section IDs")
		}
		for _, id := range ids {
			if _, err := cmdutil.ParseCatalogID("each section ID in --ids", id); err != nil {
				return err
			}
		}
	}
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
				Title:       "Section Search",
				Description: "Search by course name, section code, teacher, or leave blank for recent results.",
				SearchLabel: "Section",
				Search:      opts.Search,
				Limit:       opts.Limit,
			},
			Columns: sectionListColumns(),
			Fetch: func(result tui.SearchResult) (tui.TableResult, error) {
				next := opts
				next.Search = result.Search
				next.Limit = result.Limit
				next.Page = result.Page
				list, err := fetchSectionList(c, next)
				if err != nil {
					return tui.TableResult{}, err
				}
				return tui.TableResult{Rows: list.Rows, Total: list.Total, Page: list.Page}, nil
			},
			OnSelect: func(row map[string]any) error {
				return runSectionView(cmd, fmt.Sprint(row["jwId"]))
			},
			EmptyMessage: "No sections found. Try a broader search.",
		})
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
	if err != nil {
		return err
	}
	list, err := fetchSectionList(c, opts)
	if err != nil {
		return err
	}
	return output.OutputList(list.Raw, list.Rows, sectionListColumns(), list.Total, list.Page)
}

func fetchSectionList(c *api.TypedClient, opts sectionListOpts) (cmdutil.ListResult, error) {
	params := openapi.ListSectionsParams{}
	params.CourseId = opts.courseID.Optional()
	params.SemesterId = opts.semesterID.Optional()
	params.CampusId = opts.campusID.Optional()
	params.DepartmentId = opts.departmentID.Optional()
	params.TeacherId = opts.teacherID.Optional()
	params.Search, params.CourseName = opts.SearchFilters()
	params.Ids = cmdutil.StringPtrIfSet(opts.ids)
	params.Page = cmdutil.Int64PtrIfPositive(opts.Page)
	params.PageSize = cmdutil.Int64PtrIfPositive(opts.Limit)
	data, err := api.ParseResponse[openapi.PaginatedSectionResponseSchema](c.ListSections(api.Ctx(), &params))
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	return cmdutil.NewListResult(data, "data").FinalizeServerSide(opts.Limit), nil
}

func sectionListColumns() []output.Column {
	return []output.Column{
		{Header: "Code", Key: "code"},
		{Header: "Course", Key: "course.namePrimary"},
		{Header: "Semester", Key: "semester.name"},
		{Header: "Campus", Key: "campus.name"},
		{Header: "JW ID", Key: "jwId"},
	}
}

func addSectionListFlags(cmd *cobra.Command, opts *sectionListOpts) {
	cmd.Flags().Var(&opts.courseID, "course-id", "Course ID")
	cmd.Flags().Var(&opts.semesterID, "semester-id", "Semester ID")
	cmd.Flags().Var(&opts.campusID, "campus-id", "Campus ID")
	cmd.Flags().Var(&opts.departmentID, "department-id", "Department ID")
	cmd.Flags().Var(&opts.teacherID, "teacher-id", "Teacher ID")
	cmd.Flags().StringVar(&opts.ids, "ids", "", "Comma-separated section IDs (up to 100)")
	opts.AddFlags(cmd)
}

func newCmdList() *cobra.Command {
	var opts sectionListOpts
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Args:    cobra.NoArgs,
		Short:   "List sections",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSectionList(cmd, opts)
		},
	}
	addSectionListFlags(cmd, &opts)
	return cmd
}

func newCmdView() *cobra.Command {
	return &cobra.Command{
		Use:     "get <jw-id>",
		Aliases: []string{"show"},
		Short:   "View section details",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSectionView(cmd, args[0])
		},
	}
}

func runSectionView(cmd *cobra.Command, id string) error {
	jwID, err := cmdutil.ParseCatalogID("JW ID", id)
	if err != nil {
		return err
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.SectionDetailSchema](c.GetSection(api.Ctx(), jwID, nil))
	if err != nil {
		return err
	}
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.KVWithTitle([]output.KVPair{
		{Key: "ID", Value: output.Resolve(m, "id")},
		{Key: "Code", Value: output.Resolve(m, "code")},
		{Key: "Course", Value: output.Resolve(m, "course.namePrimary")},
		{Key: "Semester", Value: output.Resolve(m, "semester.name")},
		{Key: "Campus", Value: output.Resolve(m, "campus.name")},
	}, "Section")

	if teachers, ok := m["teachers"].([]any); ok && len(teachers) > 0 {
		fmt.Println()
		output.Bold("  Teachers")
		rows := cmdutil.RowsFromAny(teachers)
		output.Table(rows, []output.Column{
			{Header: "ID", Key: "id"},
			{Header: "Name", Key: "namePrimary"},
			{Header: "Name (EN)", Key: "nameSecondary"},
			{Header: "Department", Key: "department.name"},
		})
	}

	if schedules, ok := m["schedules"].([]any); ok && len(schedules) > 0 {
		fmt.Println()
		output.Bold("  Schedules")
		rows := cmdutil.RowsFromAny(schedules)
		for _, row := range rows {
			normalizeScheduleRow(row)
		}
		output.Table(rows, []output.Column{
			{Header: "ID", Key: "id"},
			{Header: "Day", Key: "weekday"},
			{Header: "Start", Key: "startTime"},
			{Header: "End", Key: "endTime"},
			{Header: "Place", Key: "customPlace"},
		})
	}
	return nil
}

func newCmdSchedules() *cobra.Command {
	return &cobra.Command{
		Use:   "schedules <jw-id>",
		Short: "List schedules for a section",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jwID, err := cmdutil.ParseCatalogID("JW ID", args[0])
			if err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.SectionSchedulesReadResponseSchema](c.GetSectionSchedules(api.Ctx(), jwID, &openapi.GetSectionSchedulesParams{}))
			if err != nil {
				return err
			}
			_, rows, total, pg := cmdutil.ExtractList(data)
			for _, row := range rows {
				normalizeScheduleRow(row)
			}
			return output.OutputList(data, rows, []output.Column{
				{Header: "ID", Key: "id"},
				{Header: "Day", Key: "weekday"},
				{Header: "Start", Key: "startTime"},
				{Header: "End", Key: "endTime"},
				{Header: "Place", Key: "customPlace"},
			}, total, pg)
		},
	}
}

func newCmdCalendar() *cobra.Command {
	var download cmdutil.DownloadOptions
	cmd := &cobra.Command{
		Use:   "calendar <jw-id>",
		Short: "Download ICS calendar for a section",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jwID, err := cmdutil.ParseCatalogID("JW ID", args[0])
			if err != nil {
				return err
			}
			if err := download.Validate(cmd); err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			resp, err := c.GetSectionCalendar(cmd.Context(), jwID)
			if err != nil {
				return err
			}
			return download.Save(resp, validateCalendar)
		},
	}
	download.AddFlags(cmd)
	return cmd
}

// Check the outer calendar envelope without changing its original line endings.
func validateCalendar(body []byte) error {
	body = bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	first, _, found := bytes.Cut(body, []byte("\n"))
	last := bytes.LastIndexByte(body, '\n')
	if !found || !bytes.EqualFold(bytes.TrimSpace(first), []byte("BEGIN:VCALENDAR")) ||
		!bytes.EqualFold(bytes.TrimSpace(body[last+1:]), []byte("END:VCALENDAR")) {
		return fmt.Errorf("download failed: expected a complete iCalendar file")
	}
	return nil
}

func newCmdMatchCodes() *cobra.Command {
	var semesterID string
	cmd := &cobra.Command{
		Use:   "match <code>...",
		Short: "Match section codes",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			body := openapi.MatchSectionCodesJSONRequestBody{
				Codes: args,
			}
			if semesterID != "" {
				semesterIDUnion := openapi.MatchSectionCodesRequestSchema_SemesterId{}
				_ = semesterIDUnion.FromMatchSectionCodesRequestSchemaSemesterId0(semesterID)
				body.SemesterId = &semesterIDUnion
			}
			data, err := api.ParseResponse[openapi.MatchSectionCodesResponseSchema](c.MatchSectionCodes(api.Ctx(), body))
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			_, rows, total, pg := cmdutil.ExtractList(data, "sections")
			if err := output.OutputList(data, rows, []output.Column{
				{Header: "ID", Key: "id"},
				{Header: "Code", Key: "code"},
				{Header: "Course", Key: "course.nameCn"},
				{Header: "Semester", Key: "semester.nameCn"},
			}, total, pg); err != nil {
				return err
			}
			m := cmdutil.AsMap(data)
			if unmatched, ok := m["unmatchedCodes"].([]any); ok && len(unmatched) > 0 {
				fmt.Println()
				output.Warning(fmt.Sprintf("%d code(s) not found: %v", len(unmatched), unmatched))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&semesterID, "semester-id", "", "Semester ID filter")
	return cmd
}

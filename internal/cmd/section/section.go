package section

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/schedule"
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
		Example: `  # Open the interactive browser in a terminal
  life-ustc catalog section

  # Find up to three sections and use their JW IDs for details
  life-ustc catalog section list -s "计算机视觉" --limit 3
  life-ustc catalog section get <jw-id>

  # Filter by JW IDs from a catalog or MCP result
  life-ustc catalog section list --jw-ids 173702,160888
  life-ustc catalog section list --course-jw-id 143129`,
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
	locale       *openapi.ListSectionsParamsLocale
	courseID     cmdutil.CatalogID
	courseJWID   cmdutil.CatalogID
	semesterID   cmdutil.CatalogID
	semesterJWID cmdutil.CatalogID
	campusID     cmdutil.CatalogID
	departmentID cmdutil.CatalogID
	teacherID    cmdutil.CatalogID
	ids          sectionIDs
	jwIDs        sectionIDs
}

type sectionIDs string

func (ids sectionIDs) Type() string   { return "string" }
func (ids sectionIDs) String() string { return string(ids) }

func (ids *sectionIDs) Set(value string) error {
	if strings.Count(value, ",") >= 100 {
		return fmt.Errorf("expected at most 100 section IDs")
	}
	parts := strings.Split(value, ",")
	for i, part := range parts {
		id, err := cmdutil.ParseCatalogID("each section ID", part)
		if err != nil {
			return err
		}
		parts[i] = strconv.FormatInt(id, 10)
	}
	*ids = sectionIDs(strings.Join(parts, ","))
	return nil
}

func runSectionList(cmd *cobra.Command, opts sectionListOpts) error {
	locale, err := cmdutil.SelectedLocale[openapi.ListSectionsParamsLocale](cmd)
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
				list, err := fetchSectionList(cmd.Context(), c, next)
				if err != nil {
					return tui.TableResult{}, err
				}
				return tui.TableResult{Rows: list.Rows, Total: list.Total, Page: list.Page}, nil
			},
			OnSelect:     cmdutil.OpenCatalogSelection(cmd, "jwId", runSectionView),
			EmptyMessage: "No sections found. Try a broader search.",
		})
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	list, err := fetchSectionList(cmd.Context(), c, opts)
	if err != nil {
		return err
	}
	return output.OutputList(list.Raw, list.Rows, sectionListColumns(), list.Total, list.Page)
}

func fetchSectionList(ctx context.Context, c *api.TypedClient, opts sectionListOpts) (cmdutil.ListResult, error) {
	params := openapi.ListSectionsParams{Locale: opts.locale}
	params.CourseId = opts.courseID.Optional()
	params.CourseJwId = opts.courseJWID.Optional()
	params.SemesterId = opts.semesterID.Optional()
	params.SemesterJwId = opts.semesterJWID.Optional()
	params.CampusId = opts.campusID.Optional()
	params.DepartmentId = opts.departmentID.Optional()
	params.TeacherId = opts.teacherID.Optional()
	params.Search, params.CourseName = opts.SearchFilters()
	params.Ids = cmdutil.StringPtrIfSet(opts.ids.String())
	params.JwIds = cmdutil.StringPtrIfSet(opts.jwIDs.String())
	read := func(ctx context.Context, page, limit int) (any, error) {
		params.Page = cmdutil.Int64PtrIfPositive(page)
		params.PageSize = cmdutil.Int64PtrIfPositive(limit)
		return api.ParseResponse[openapi.PaginatedSectionResponseSchema](c.ListSections(ctx, &params))
	}
	return cmdutil.ReadCatalogList(ctx, read, "/api/catalog/sections", opts.Paginate, opts.Page, opts.Limit)
}

func sectionListColumns() []output.Column {
	return []output.Column{
		{Header: "Code", Key: "code"},
		{Header: "Course", Key: "course.namePrimary"},
		{Header: "Semester", Key: "semester.name"},
		{Header: "Campus", Key: "campus.namePrimary"},
		{Header: "JW ID", Key: "jwId"},
	}
}

func addSectionListFlags(cmd *cobra.Command, opts *sectionListOpts) {
	cmdutil.AddLocaleFlag(cmd)
	cmd.Flags().Var(&opts.courseID, "course-id", "Internal course ID")
	cmd.Flags().Var(&opts.courseJWID, "course-jw-id", "Course JW ID from the course list")
	cmd.Flags().Var(&opts.semesterID, "semester-id", "Internal semester ID")
	cmd.Flags().Var(&opts.semesterJWID, "semester-jw-id", "Semester JW ID")
	cmd.Flags().Var(&opts.campusID, "campus-id", "Campus ID")
	cmd.Flags().Var(&opts.departmentID, "department-id", "Department ID")
	cmd.Flags().Var(&opts.teacherID, "teacher-id", "Teacher ID")
	cmd.Flags().Var(&opts.ids, "ids", "Comma-separated internal section IDs (up to 100)")
	cmd.Flags().Var(&opts.jwIDs, "jw-ids", "Comma-separated section JW IDs (up to 100)")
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
	cmd := &cobra.Command{
		Use:     "get <jw-id>",
		Aliases: []string{"show"},
		Short:   "View section details, exams, and class meetings",
		Example: "  life-ustc catalog section get 178547 --locale en-us",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSectionView(cmd, args[0])
		},
	}
	cmdutil.AddLocaleFlag(cmd)
	return cmd
}

func runSectionView(cmd *cobra.Command, id string) error {
	jwID, err := cmdutil.ParseCatalogID("JW ID", id)
	if err != nil {
		return err
	}
	locale, err := cmdutil.SelectedLocale[openapi.GetSectionParamsLocale](cmd)
	if err != nil {
		return err
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.SectionDetailSchema](c.GetSection(cmd.Context(), jwID, &openapi.GetSectionParams{Locale: locale}))
	if err != nil {
		return cmdutil.WithCatalogSearchHint(err, `life-ustc catalog section list --search "course name or section code"`)
	}
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	output.KVWithTitle([]output.KVPair{
		{Key: "JW ID", Value: output.Resolve(m, "jwId")},
		{Key: "Internal ID", Value: output.Resolve(m, "id")},
		{Key: "Code", Value: output.Resolve(m, "code")},
		{Key: "Course", Value: output.Resolve(m, "course.namePrimary")},
		{Key: "Course JW ID", Value: output.Resolve(m, "course.jwId")},
		{Key: "Semester", Value: output.Resolve(m, "semester.name")},
		{Key: "Campus", Value: output.Resolve(m, "campus.namePrimary")},
	}, "Section")

	if teachers, ok := m["teachers"].([]any); ok && len(teachers) > 0 {
		fmt.Println()
		output.Bold("  Teachers")
		if err := printSectionTeachers(cmdutil.RowsFromAny(teachers)); err != nil {
			return err
		}
	}

	if exams := cmdutil.RowsFromAny(m["exams"]); len(exams) > 0 {
		fmt.Println()
		output.Bold("  Exams (Shanghai time)")
		if err := printSectionExams(exams); err != nil {
			return err
		}
	}

	if schedules, ok := m["schedules"].([]any); ok && len(schedules) > 0 {
		fmt.Println()
		output.Bold("  Schedules")
		lookup := fmt.Sprintf("life-ustc catalog section schedules %d", jwID)
		if locale != nil {
			lookup += " --locale " + string(*locale)
		}
		return schedule.OutputSectionSchedules(cmdutil.ListResult{Rows: cmdutil.RowsFromAny(schedules)}, lookup)
	}
	return nil
}

func printSectionExams(exams []map[string]any) error {
	rows := make([]map[string]any, len(exams))
	for i, exam := range exams {
		rows[i] = map[string]any{
			"day":   cmdutil.CampusDay(exam["examDate"]),
			"time":  cmdutil.CampusTimeRange(exam["startTime"], exam["endTime"]),
			"rooms": cmp.Or(cmdutil.ExamRooms(exam["examRooms"]), "TBD"),
			"mode":  exam["examMode"],
		}
	}
	columns := []output.Column{
		{Header: "Date", Key: "day"},
		{Header: "Time", Key: "time"},
		{Header: "Rooms", Key: "rooms"},
		{Header: "Mode", Key: "mode"},
	}
	return output.OutputListWithFallback(exams, rows, columns, 0, 0, func() {
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprintf("%s  %s", row["day"], row["time"]))
			fmt.Printf("Rooms: %s\n", row["rooms"])
			if mode, _ := row["mode"].(string); mode != "" {
				fmt.Println(mode)
			}
		}
	})
}

func printSectionTeachers(rows []map[string]any) error {
	columns := []output.Column{
		{Header: "ID", Key: "id"},
		{Header: "Name", Key: "namePrimary"},
		{Header: "Other name", Key: "nameSecondary"},
		{Header: "Department", Key: "department.namePrimary"},
	}
	return output.OutputListWithFallback(rows, rows, columns, 0, 0, func() {
		for i, teacher := range rows {
			if i > 0 {
				fmt.Println()
			}
			name := output.FormatCell(output.Resolve(teacher, "namePrimary"))
			if other := output.Resolve(teacher, "nameSecondary"); other != nil {
				name += " · " + output.FormatCell(other)
			}
			fmt.Printf("%s · ID %s\n", name, output.FormatCell(teacher["id"]))
			if dept := output.Resolve(teacher, "department.namePrimary"); dept != nil {
				fmt.Println(output.FormatCell(dept))
			}
		}
	})
}

func newCmdSchedules() *cobra.Command {
	var dateFrom, dateTo string
	cmd := &cobra.Command{
		Use:     "schedules <jw-id>",
		Short:   "List schedules for a section",
		Long:    "List up to 200 class meetings with room names for a section JW ID. Dates and times use Asia/Shanghai.",
		Example: "  life-ustc catalog section schedules 178547 --date-from 2026-09-01 --date-to 2026-09-30",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jwID, err := cmdutil.ParseCatalogID("JW ID", args[0])
			if err != nil {
				return err
			}
			from, to, err := cmdutil.CampusDateBounds(cmd, dateFrom, dateTo)
			if err != nil {
				return err
			}
			locale, err := cmdutil.SelectedLocale[openapi.GetSectionSchedulesParamsLocale](cmd)
			if err != nil {
				return err
			}
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			params := &openapi.GetSectionSchedulesParams{
				Locale:   locale,
				DateFrom: cmdutil.StringPtrIfSet(from),
				DateTo:   cmdutil.StringPtrIfSet(to),
			}
			data, err := api.ParseResponse[openapi.SectionSchedulesReadResponseSchema](c.GetSectionSchedules(cmd.Context(), jwID, params))
			if err != nil {
				return err
			}
			list := cmdutil.NewListResult(data, "")
			if output.IsJSON() {
				for _, row := range list.Rows {
					normalizeScheduleRow(row)
				}
				return output.JSON(list.Raw)
			}
			return schedule.OutputSectionSchedules(list, "")
		},
	}
	cmdutil.AddCampusDateFlags(cmd, &dateFrom, &dateTo)
	cmdutil.AddLocaleFlag(cmd)
	return cmd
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
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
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

var sectionCodePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func newCmdMatchCodes() *cobra.Command {
	var semesterID cmdutil.CatalogID
	cmd := &cobra.Command{
		Use:   "match <code>...",
		Short: "Match section codes",
		Args:  cobra.RangeArgs(1, 500),
		RunE: func(cmd *cobra.Command, args []string) error {
			for i, code := range args {
				args[i] = strings.TrimSpace(code)
				if !sectionCodePattern.MatchString(args[i]) {
					return fmt.Errorf("section code %d must contain 1-64 letters, digits, dots, hyphens or underscores", i+1)
				}
			}
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			body := openapi.MatchSectionCodesJSONRequestBody{
				Codes: args,
			}
			if semesterID != 0 {
				semesterIDUnion := openapi.MatchSectionCodesRequestSchema_SemesterId{}
				if err := semesterIDUnion.FromMatchSectionCodesRequestSchemaSemesterId0(semesterID.String()); err != nil {
					return err
				}
				body.SemesterId = &semesterIDUnion
			}
			data, err := api.ParseResponse[openapi.MatchSectionCodesResponseSchema](c.MatchSectionCodes(cmd.Context(), body))
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			_, rows, total, pg := cmdutil.ExtractList(data, "sections")
			columns := cmdutil.RelatedSectionColumns(
				output.Column{Header: "Course", Key: "course.namePrimary"},
				output.Column{Header: "Semester", Key: "semester.name"},
			)
			if err := output.OutputList(data, rows, columns, total, pg); err != nil {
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
	cmd.Flags().Var(&semesterID, "semester-id", "Internal semester ID")
	return cmd
}

package workspace

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
)

type examOpts struct {
	dateFrom, dateTo           string
	semesterID, page, pageSize int
	includeDateUnknown         bool
}

func newCmdExam() *cobra.Command {
	opts := examOpts{includeDateUnknown: true}
	cmd := &cobra.Command{
		Use:   "exam",
		Short: "List exams from the sections in your schedule",
		Long: `List exams across semesters, including past exams and exams with no date.
Dates and times use Asia/Shanghai. (+1) marks a next-day end. An ellipsis (…)
marks an unpublished start or end. JSON retains the original dates and HHMM values.

By default every page is fetched. Use --page or --limit to request one page.`,
		Example: `  life-ustc workspace exam --date-from 2026-12-14 --date-to 2026-12-20
  life-ustc workspace exam --include-date-unknown=false --limit 10 --locale en-us`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			params, err := buildExamParams(cmd, opts)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := youngutil.FetchList(cmd, func(ctx context.Context, query url.Values) (any, error) {
				return fetchExamPage(ctx, client, query)
			}, params, cmdutil.PageOptions{
				Path: "/api/workspace/exams", Key: "data", IdentityKey: "id",
				PageSize: 100, MaxPage: 100000, Limit: opts.pageSize,
			})
			if err != nil {
				return err
			}
			return outputExams(cmdutil.NewListResult(data, "data"))
		},
	}
	cmd.Flags().StringVar(&opts.dateFrom, "date-from", "", "First Shanghai day, inclusive (YYYY-MM-DD or ISO date/time)")
	cmd.Flags().StringVar(&opts.dateTo, "date-to", "", "Last Shanghai day, inclusive (YYYY-MM-DD or ISO date/time)")
	cmd.Flags().IntVar(&opts.semesterID, "semester-id", 0, "Filter by semester ID")
	cmd.Flags().BoolVar(&opts.includeDateUnknown, "include-date-unknown", true, "Include exams whose dates are unknown")
	cmd.Flags().IntVarP(&opts.page, "page", "p", 0, "Fetch only this page (maximum 100000)")
	cmd.Flags().IntVarP(&opts.pageSize, "limit", "L", 0, "Fetch one page with this many exams (maximum 100)")
	cmdutil.AddLocaleFlag(cmd)
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func buildExamParams(cmd *cobra.Command, opts examOpts) (url.Values, error) {
	if cmd.Flags().Changed("semester-id") && opts.semesterID <= 0 {
		return nil, fmt.Errorf("--semester-id must be positive")
	}
	params, err := workspacePageParams(cmd, opts.page, opts.pageSize)
	if err != nil {
		return nil, err
	}
	if opts.semesterID > 0 {
		params.Set("semesterId", strconv.Itoa(opts.semesterID))
	}
	from, to, err := cmdutil.CampusDateBounds(cmd, opts.dateFrom, opts.dateTo)
	if err != nil {
		return nil, err
	}
	if from != "" {
		params.Set("dateFrom", from)
	}
	if to != "" {
		params.Set("dateTo", to)
	}
	params.Set("includeDateUnknown", strconv.FormatBool(opts.includeDateUnknown))
	locale, err := cmdutil.SelectedLocale[openapi.WorkspaceExamListParamsLocale](cmd)
	if err != nil {
		return nil, err
	}
	if locale != nil {
		params.Set("locale", string(*locale))
	}
	return params, nil
}

func outputExams(list cmdutil.ListResult) error {
	if output.IsJSON() {
		return output.JSON(list.Raw)
	}
	rows := make([]map[string]any, len(list.Rows))
	hasRooms := false
	for i, exam := range list.Rows {
		rows[i] = map[string]any{
			"day":      cmdutil.CampusDay(exam["examDate"]),
			"time":     cmdutil.CampusTimeRange(exam["startTime"], exam["endTime"]),
			"course":   output.Resolve(exam, "section.course.namePrimary"),
			"section":  output.Resolve(exam, "section.code"),
			"semester": output.Resolve(exam, "section.semester.nameCn"),
			"mode":     exam["examMode"],
		}
		if rooms := cmdutil.ExamRooms(exam["examRooms"]); rooms != "" {
			hasRooms = true
			rows[i]["rooms"] = rooms
		}
	}
	columns := []output.Column{
		{Header: "Date", Key: "day"},
		{Header: "Time", Key: "time"},
		{Header: "Course", Key: "course"},
		{Header: "Section", Key: "section"},
		{Header: "Semester", Key: "semester"},
		{Header: "Mode", Key: "mode"},
	}
	if hasRooms {
		columns = append(columns, output.Column{Header: "Rooms", Key: "rooms"})
	}
	return output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprintf("%s  %s", row["day"], row["time"]))
			fmt.Printf("%s · %s\n", output.FormatCell(row["course"]), output.FormatCell(row["mode"]))
			fmt.Printf("%s · %s\n", output.FormatCell(row["section"]), output.FormatCell(row["semester"]))
			if rooms, ok := row["rooms"].(string); ok {
				fmt.Println(rooms)
			}
		}
	})
}

func fetchExamPage(ctx context.Context, client *api.TypedClient, query url.Values) (any, error) {
	var paramIncludeDateUnknown *openapi.WorkspaceExamListParamsIncludeDateUnknown
	if value := query.Get("includeDateUnknown"); value != "" {
		converted := openapi.WorkspaceExamListParamsIncludeDateUnknown(value)
		paramIncludeDateUnknown = &converted
	}
	paramSemesterId, err := cmdutil.Int64PtrIfSet(query.Get("semesterId"))
	if err != nil {
		return nil, err
	}
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	var paramLocale *openapi.WorkspaceExamListParamsLocale
	if value := query.Get("locale"); value != "" {
		converted := openapi.WorkspaceExamListParamsLocale(value)
		paramLocale = &converted
	}
	params := openapi.WorkspaceExamListParams{
		DateFrom:           cmdutil.StringPtrIfSet(query.Get("dateFrom")),
		DateTo:             cmdutil.StringPtrIfSet(query.Get("dateTo")),
		IncludeDateUnknown: paramIncludeDateUnknown,
		SemesterId:         paramSemesterId,
		Page:               paramPage,
		PageSize:           paramPageSize,
		Locale:             paramLocale}
	page, err := api.ReadTypedResponse[openapi.SubscribedExamsResponseSchema](client.WorkspaceExamList(ctx, &params))
	if err != nil {
		return nil, err
	}
	number := int64(1)
	if paramPage != nil {
		number = *paramPage
	}
	if !validWorkspacePage(page.Pagination, len(page.Data), number, paramPageSize) {
		return nil, fmt.Errorf("exam page %d is incomplete or has changed. Retry the request", number)
	}
	return api.PresentationData(page)
}

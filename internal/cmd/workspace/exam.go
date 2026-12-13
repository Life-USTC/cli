package workspace

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/Life-USTC/client-core/calendar"
	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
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
		Short: "List exams from your subscribed sections",
		Long: `List exams across semesters, including past exams and exams with no date.
Dates and times use Asia/Shanghai. (+1) marks a next-day end. An ellipsis (…)
marks an unpublished start or end. JSON retains the original dates and HHMM values.

By default every page is fetched. Use --page or --limit to request one page.`,
		Example: `  life-ustc workspace exam --date-from 2026-12-14 --date-to 2026-12-20
  life-ustc workspace exam --include-date-unknown=false --limit 10`,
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
			data, err := youngutil.FetchAllIfUnpaged(cmd.Context(), func(ctx context.Context, query url.Values) (any, error) {
				return fetchExamPage(ctx, client, query)
			}, "/api/workspace/exams", params, "data", 100, "id")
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
	return cmd
}

func buildExamParams(cmd *cobra.Command, opts examOpts) (url.Values, error) {
	if cmd.Flags().Changed("semester-id") && opts.semesterID <= 0 {
		return nil, fmt.Errorf("--semester-id must be positive")
	}
	if cmd.Flags().Changed("page") && opts.page <= 0 {
		return nil, fmt.Errorf("--page must be positive")
	}
	if cmd.Flags().Changed("limit") && opts.pageSize <= 0 {
		return nil, fmt.Errorf("--limit must be positive")
	}
	params, err := youngutil.PageParams(opts.page, opts.pageSize)
	if err != nil {
		return nil, err
	}
	if opts.pageSize > 100 {
		return nil, fmt.Errorf("--limit must not exceed 100")
	}
	if opts.page > 100000 {
		return nil, fmt.Errorf("--page must not exceed 100000")
	}
	if opts.semesterID > 0 {
		params.Set("semesterId", strconv.Itoa(opts.semesterID))
	}
	bound := func(flag, key, value string) (string, error) {
		if !cmd.Flags().Changed(flag) {
			return "", nil
		}
		value = strings.TrimSpace(value)
		parsed, err := timeutil.ParseWriteDate(value)
		if err != nil {
			return "", fmt.Errorf("--%s requires YYYY-MM-DD or an ISO date/time", flag)
		}
		params.Set(key, value)
		return calendar.ShanghaiDate(parsed), nil
	}
	from, err := bound("date-from", "dateFrom", opts.dateFrom)
	if err != nil {
		return nil, err
	}
	to, err := bound("date-to", "dateTo", opts.dateTo)
	if err != nil {
		return nil, err
	}
	if to != "" && from > to {
		return nil, fmt.Errorf("--date-from must not follow --date-to in Asia/Shanghai")
	}
	params.Set("includeDateUnknown", strconv.FormatBool(opts.includeDateUnknown))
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
			"day":      examDay(exam["examDate"]),
			"time":     examTimeRange(exam["startTime"], exam["endTime"]),
			"course":   output.Resolve(exam, "section.course.namePrimary"),
			"section":  output.Resolve(exam, "section.code"),
			"semester": output.Resolve(exam, "section.semester.nameCn"),
			"mode":     exam["examMode"],
		}
		var rooms []string
		for _, room := range cmdutil.RowsFromAny(exam["examRooms"]) {
			if name, ok := room["room"].(string); ok && strings.TrimSpace(name) != "" {
				rooms = append(rooms, strings.TrimSpace(name))
			}
		}
		if len(rooms) > 0 {
			hasRooms = true
			rows[i]["rooms"] = strings.Join(rooms, ", ")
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

func examDay(value any) string {
	raw, _ := value.(string)
	if instant, ok := timeutil.ParseAPI(raw); ok {
		return calendar.ShanghaiDate(instant)
	}
	if _, err := calendar.ParseDate(raw); err == nil {
		return raw
	}
	return "TBD"
}

func examTimeRange(startTime, endTime any) string {
	start, hasStart := cmdutil.FormatHHMM(startTime)
	end, hasEnd := cmdutil.FormatHHMM(endTime)
	switch {
	case !hasStart && !hasEnd:
		return "TBD"
	case !hasStart:
		return "…–" + end
	case !hasEnd:
		return start + "–…"
	case end < start:
		return start + "–" + end + " (+1)"
	default:
		return start + "–" + end
	}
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
	return api.ParseResponse[openapi.SubscribedExamsResponseSchema](client.WorkspaceExamList(ctx, &params))
}

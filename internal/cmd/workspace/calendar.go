package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Life-USTC/client-core/calendar"
	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	calendarcmd "github.com/Life-USTC/CLI/internal/cmd/calendar"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

type calendarEventOpts struct {
	dateFrom, dateTo string
	page, pageSize   int
}

func newCmdCalendar() *cobra.Command {
	cmd := calendarcmd.NewCmdCalendar()
	var opts calendarEventOpts
	events := &cobra.Command{
		Use:   "events",
		Short: "List your personal calendar events in Shanghai time",
		Long: `List classes, exams, deadlines and activities that overlap your date range.
The default is seven days starting today in Asia/Shanghai. Supply both bounds
for a custom range of up to 366 days. Dates include the entire day. Times
without an offset use Shanghai time.

TBD means the clock is unpublished. An ellipsis (…) marks an unknown exam
start or end. Open a Todo deadline link while signed in to the same account
to see that task. JSON retains the original timestamps, hasTime and target.

By default every page is fetched. Use --page or --limit for a single page.`,
		Example: `  life-ustc workspace calendar events --date-from 2027-01-01 --date-to 2027-01-01
  life-ustc workspace calendar events --date-from 2026-12-31T23:00 --date-to 2027-01-01T01:00`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCalendarEvents(cmd, opts)
		},
	}
	events.Flags().StringVar(&opts.dateFrom, "date-from", "", "Inclusive start (YYYY-MM-DD or ISO date/time)")
	events.Flags().StringVar(&opts.dateTo, "date-to", "", "Inclusive end (YYYY-MM-DD or ISO date/time)")
	events.Flags().IntVarP(&opts.page, "page", "p", 0, "Fetch only this page (maximum 100000)")
	events.Flags().IntVarP(&opts.pageSize, "limit", "L", 0, "Fetch one page with this many events (maximum 100)")
	cmd.AddCommand(events)
	return cmd
}

func runCalendarEvents(cmd *cobra.Command, opts calendarEventOpts) error {
	params, err := buildCalendarEventParams(cmd, opts)
	if err != nil {
		return err
	}
	client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	// Check IDs here for both explicit pages and full reads, without printing private IDs in errors.
	reader := calendarReader{client: client, seen: make(map[string]bool)}
	data, err := youngutil.FetchAllIfUnpaged(cmd.Context(), reader.fetch, youngutil.PersonalCalendarEventsPath, params, "data", 100, "")
	if err != nil {
		return err
	}
	return outputCalendarEvents(client.Server, cmdutil.NewListResult(data, "data"))
}

func buildCalendarEventParams(cmd *cobra.Command, opts calendarEventOpts) (url.Values, error) {
	params, err := workspacePageParams(cmd, opts.page, opts.pageSize)
	if err != nil {
		return nil, err
	}
	from, to := strings.TrimSpace(opts.dateFrom), strings.TrimSpace(opts.dateTo)
	if from == "" && to == "" && !cmd.Flags().Changed("date-from") && !cmd.Flags().Changed("date-to") {
		return params, nil
	}
	if from == "" || to == "" {
		return nil, fmt.Errorf("--date-from and --date-to must be provided together and cannot be empty")
	}
	start, _, err := calendarBound(from, false)
	if err != nil {
		return nil, fmt.Errorf("--date-from requires YYYY-MM-DD or an ISO date/time")
	}
	end, exclusive, err := calendarBound(to, true)
	if err != nil {
		return nil, fmt.Errorf("--date-to requires YYYY-MM-DD or an ISO date/time")
	}
	if end.Before(start) || (exclusive && end.Equal(start)) {
		return nil, fmt.Errorf("--date-from must not follow --date-to in Asia/Shanghai")
	}
	if end.Sub(start) > 366*24*time.Hour {
		return nil, fmt.Errorf("--date-from and --date-to must span at most 366 days")
	}
	params.Set("dateFrom", from)
	params.Set("dateTo", to)
	return params, nil
}

// A date-only upper bound includes the whole day and ends just before the
// following Shanghai midnight. Explicit instants include the exact endpoint.
func calendarBound(raw string, upper bool) (instant time.Time, exclusive bool, err error) {
	if len(raw) == len(time.DateOnly) {
		instant, err = calendar.ParseDate(raw)
		if err == nil && upper {
			instant = instant.AddDate(0, 0, 1)
		}
		return instant, upper, err
	}
	instant, err = timeutil.ParseWriteDate(raw)
	return instant, false, err
}

type calendarReader struct {
	client   *api.TypedClient
	pageSize int
	seen     map[string]bool
}

func (r *calendarReader) fetch(ctx context.Context, query url.Values) (any, error) {
	paramPage, err := cmdutil.Int64PtrIfSet(query.Get("page"))
	if err != nil {
		return nil, err
	}
	paramPageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
	if err != nil {
		return nil, err
	}
	params := openapi.GetApiWorkspaceCalendarEventsParams{
		Page:     paramPage,
		PageSize: paramPageSize,
		DateFrom: cmdutil.StringPtrIfSet(query.Get("dateFrom")),
		DateTo:   cmdutil.StringPtrIfSet(query.Get("dateTo")),
	}
	page, raw, err := api.ReadTypedDocument[openapi.PersonalCalendarPageSchema](r.client.GetApiWorkspaceCalendarEvents(ctx, &params))
	if err != nil {
		return nil, fmt.Errorf("could not read calendar: %w", api.SafeResponseError(err))
	}
	var number int64 = 1
	if paramPage != nil {
		number = *paramPage
	}
	if !r.accept(page, raw, number, paramPageSize) {
		return nil, fmt.Errorf("calendar page %d is incomplete or has changed. Retry the request", number)
	}
	return api.PresentationData(page)
}

func (r *calendarReader) accept(page *openapi.PersonalCalendarPageSchema, raw json.RawMessage, number int64, limit *int64) bool {
	p, count := page.Pagination, len(page.Data)
	if page.Data == nil || int64(p.Page) != number || p.PageSize < 1 || p.PageSize > 100 || count > p.PageSize ||
		(limit != nil && int64(p.PageSize) > *limit) || (r.pageSize != 0 && p.PageSize != r.pageSize) {
		return false
	}
	r.pageSize = p.PageSize
	if p.Total == 0 {
		// Missing counts also decode as zero. Only accept an explicitly empty result.
		var fields struct {
			Pagination struct{ Total, TotalPages *int }
		}
		return count == 0 && (p.TotalPages == 0 || p.TotalPages == 1) && json.Unmarshal(raw, &fields) == nil &&
			fields.Pagination.Total != nil && fields.Pagination.TotalPages != nil
	}
	if p.TotalPages < 1 || p.TotalPages > 100_000 || p.Total < p.TotalPages || p.Total > p.TotalPages*p.PageSize {
		return false
	}
	if p.Page > p.TotalPages {
		return count == 0
	}
	// The collection reader accepts short pages and verifies the final count.
	// Each other page must still be able to hold between 1 and pageSize rows.
	others, remaining := p.TotalPages-1, p.Total-count
	if count == 0 || remaining < others || remaining > others*p.PageSize {
		return false
	}
	for _, event := range page.Data {
		if strings.TrimSpace(event.Id) == "" || r.seen[event.Id] {
			return false
		}
		r.seen[event.Id] = true
	}
	return true
}

func outputCalendarEvents(server string, list cmdutil.ListResult) error {
	if output.IsJSON() {
		return output.JSON(list.Raw)
	}
	rows := make([]map[string]any, len(list.Rows))
	for i, event := range list.Rows {
		rows[i] = map[string]any{
			"when":  calendarWhen(event),
			"type":  calendarEventLabel(event["type"]),
			"title": event["title"],
			"place": event["location"],
			"url":   calendarEventURL(server, event),
			"ref":   calendarReference(event),
		}
	}
	columns := []output.Column{
		{Header: "When (Shanghai)", Key: "when"},
		{Header: "Type", Key: "type"},
		{Header: "Title", Key: "title"},
		{Header: "Section / ID", Key: "ref"},
		{Header: "Location", Key: "place"},
		{Header: "URL", Key: "url"},
	}
	return output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		output.Dim("Times in Asia/Shanghai")
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(output.FormatCell(row["when"]))
			details := []string{output.FormatCell(row["type"]), output.FormatCell(row["title"])}
			for _, key := range []string{"ref", "place"} {
				if v, ok := row[key].(string); ok && v != "" {
					details = append(details, v)
				}
			}
			fmt.Println(strings.Join(details, " · "))
			if link, ok := row["url"].(string); ok && link != "" {
				output.Dim(link)
			}
		}
	})
}

func calendarEventURL(server string, event map[string]any) string {
	link, _ := event["url"].(string)
	target := cmdutil.AsMap(event["target"])
	id, _ := target["id"].(string)
	if strings.TrimSpace(id) == "" {
		return link
	}
	var path, separator, key string
	switch {
	case event["type"] == "todo_due" && target["kind"] == "todo":
		path, separator, key = "/workspace/todos", "#", "todo"
	case event["type"] == "homework_due" && target["kind"] == "homework":
		// Presentation rows contain the decoded JSON number from the typed SDK.
		sectionJWID, _ := event["sectionJwId"].(float64)
		idNumber := int64(sectionJWID)
		if idNumber <= 0 || float64(idNumber) != sectionJWID {
			return link
		}
		path = "/catalog/sections/" + strconv.FormatInt(idNumber, 10)
		separator, key = "?", "homeworkId"
	default:
		return link
	}
	// Older servers publish a Todo target with the bare workspace path.
	// Both forms keep the private selection in the fragment.
	if link != path || key != "todo" {
		actualPath, selection, _ := strings.Cut(link, separator)
		fields, err := url.ParseQuery(selection)
		values := fields[key]
		if actualPath != path || err != nil || len(fields) != 1 || len(values) != 1 || values[0] != id {
			return link
		}
	}
	return strings.TrimRight(server, "/") + path + separator + key + "=" + url.QueryEscape(id)
}

func calendarEventLabel(value any) string {
	kind, _ := value.(string)
	switch kind {
	case "schedule":
		return "Class"
	case "exam":
		return "Exam"
	case "homework_due":
		return "Homework due"
	case "todo_due":
		return "Todo due"
	case "young_event":
		return "Young event"
	default:
		return kind
	}
}

func calendarReference(event map[string]any) string {
	if id, ok := event["youngId"].(string); ok && id != "" {
		return "Young " + id
	}
	section, _ := event["sectionCode"].(string)
	switch event["subscriptionKind"] {
	case "teaching_assistant":
		return strings.TrimSpace(section + " (TA)")
	case "auditor":
		return strings.TrimSpace(section + " (Auditor)")
	default:
		return section
	}
}

func calendarStamp(value any) (string, string) {
	raw, _ := value.(string)
	at, ok := timeutil.ParseAPI(raw)
	if !ok {
		return "", ""
	}
	day, clock, _ := strings.Cut(timeutil.FormatDeadline(at), " ")
	return day, clock
}

func calendarWhen(event map[string]any) string {
	day, start := calendarStamp(event["at"])
	endDay, end := calendarStamp(event["endsAt"])
	// An untimed exam still carries a day anchor. A published 00:00 is valid.
	if event["hasTime"] == false {
		start = ""
	}
	if endDay != "" && endDay != day {
		end = endDay + " " + end
	}
	var clock string
	switch {
	case start == "" && end == "":
		clock = "TBD"
	case start == "":
		clock = "…–" + end
	case end != "":
		clock = start + "–" + end
	case event["type"] == "exam":
		clock = start + "–…"
	default:
		clock = start
	}
	return strings.TrimSpace(day + " " + clock)
}

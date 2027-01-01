package schedule

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

type scheduleFilters struct {
	dateFrom, dateTo string
	weekday, limit   int
}

func (f *scheduleFilters) addFlags(cmd *cobra.Command) {
	cmdutil.AddLocaleFlag(cmd)
	cmdutil.AddCampusDateFlags(cmd, &f.dateFrom, &f.dateTo)
	optionalInt(cmd, &f.weekday, "weekday", "", "Day of the week (1=Mon through 7=Sun)")
}

func optionalInt(cmd *cobra.Command, dst *int, name, shorthand, usage string) {
	cmd.Flags().IntVarP(dst, name, shorthand, 0, usage)
	// Zero means omitted in Go. It isn't a valid value to copy from --help.
	cmd.Flags().Lookup(name).DefValue = ""
}

func (f scheduleFilters) dates(cmd *cobra.Command) (from, to *string, err error) {
	if cmd.Flags().Changed("weekday") && (f.weekday < 1 || f.weekday > 7) {
		return nil, nil, fmt.Errorf("--weekday must be between 1 (Mon) and 7 (Sun)")
	}
	start, end, err := cmdutil.CampusDateBounds(cmd, f.dateFrom, f.dateTo)
	return cmdutil.StringPtrIfSet(start), cmdutil.StringPtrIfSet(end), err
}

const scheduleHelp = `Dates and times use Asia/Shanghai. An ellipsis (…) marks a missing start or end.
(+1) marks a next-day end. To open the section, use its Section JW ID.
  life-ustc catalog section get 178547`

func NewCmdSchedule() *cobra.Command {
	cmd := newCatalogSchedule("schedule [command]")
	cmd.Short = "Browse schedules"
	list := newCatalogSchedule("list")
	list.Aliases = []string{"ls"}
	cmd.AddCommand(list)
	return cmd
}

func newCatalogSchedule(use string) *cobra.Command {
	var filters scheduleFilters
	var page int
	var sectionID, sectionJWID, teacherID, roomID, roomJWID cmdutil.CatalogID
	var sectionCode, teacherCode string
	cmd := &cobra.Command{
		Use:   use,
		Short: "List schedules",
		Long:  "List class meetings. A Meeting ID refers to one session.\nSection codes can repeat across terms, so pair them with a date range.\n" + scheduleHelp,
		Example: `  life-ustc catalog schedule --section-jw-id 178547 --limit 5
  life-ustc catalog schedule list --section-code 210710.01 --date-from 2026-09-01 --date-to 2026-09-30
  life-ustc catalog schedule --date-from 2026-09-04 --date-to 2026-09-04 --room-id 4570`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			from, to, err := filters.dates(cmd)
			if err != nil {
				return err
			}
			if err := cmdutil.ValidateCatalogPage(cmd, page, filters.limit); err != nil {
				return err
			}
			sectionCode, teacherCode := strings.TrimSpace(sectionCode), strings.TrimSpace(teacherCode)
			if cmd.Flags().Changed("section-code") && sectionCode == "" {
				return fmt.Errorf("--section-code cannot be blank")
			}
			if cmd.Flags().Changed("teacher-code") && teacherCode == "" {
				return fmt.Errorf("--teacher-code cannot be blank")
			}
			locale, err := cmdutil.SelectedLocale[openapi.ListSchedulesParamsLocale](cmd)
			if err != nil {
				return err
			}
			params := &openapi.ListSchedulesParams{
				Locale:      locale,
				SectionId:   sectionID.Optional(),
				SectionJwId: sectionJWID.Optional(),
				SectionCode: cmdutil.StringPtrIfSet(sectionCode),
				TeacherId:   teacherID.Optional(),
				TeacherCode: cmdutil.StringPtrIfSet(teacherCode),
				RoomId:      roomID.Optional(),
				RoomJwId:    roomJWID.Optional(),
				DateFrom:    from,
				DateTo:      to,
				Weekday:     cmdutil.Int64PtrIfPositive(filters.weekday),
			}
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			read := func(ctx context.Context, page, limit int) (any, error) {
				params.Page = cmdutil.Int64PtrIfPositive(page)
				params.PageSize = cmdutil.Int64PtrIfPositive(limit)
				return api.ParseResponse[openapi.PaginatedScheduleResponseSchema](c.ListSchedules(ctx, params))
			}
			list, err := cmdutil.ReadCatalogList(cmd.Context(), read, "/api/catalog/schedules", cmdutil.Paginating(cmd), page, filters.limit)
			if err != nil {
				return err
			}
			return outputScheduleList(list, true)
		},
	}
	filters.addFlags(cmd)
	flags := cmd.Flags()
	flags.Var(&sectionID, "section-id", "Internal section ID")
	flags.Var(&sectionJWID, "section-jw-id", "Section JW ID accepted by catalog section get")
	flags.StringVar(&sectionCode, "section-code", "", "Teaching section code, e.g. 210710.01")
	flags.Var(&teacherID, "teacher-id", "Internal teacher ID")
	flags.StringVar(&teacherCode, "teacher-code", "", "Teacher code")
	flags.Var(&roomID, "room-id", "Internal room ID")
	flags.Var(&roomJWID, "room-jw-id", "Room JW ID")
	cmdutil.AddPaginateFlag(cmd)
	optionalInt(cmd, &page, "page", "p", fmt.Sprintf("Page number (1-%d)", cmdutil.CatalogMaxPage))
	optionalInt(cmd, &filters.limit, "limit", "L", fmt.Sprintf("Results per page (1-%d)", cmdutil.CatalogMaxPageSize))
	return cmd
}

func NewCmdWorkspaceSchedule() *cobra.Command {
	var filters scheduleFilters
	var startFrom, startTo string
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: "List schedules from the sections in your schedule",
		Long:  "List class meetings from the sections in your schedule. Filter by day or class start time.\n" + scheduleHelp,
		Example: `  life-ustc workspace schedule --date-from 2026-12-14 --date-to 2026-12-20
  life-ustc workspace schedule --weekday 1 --start-from 08:00 --start-to 11:59`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			from, to, err := filters.dates(cmd)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("limit") && (filters.limit < 1 || filters.limit > 300) {
				return fmt.Errorf("--limit must be between 1 and 300")
			}
			earliest, err := startMinute(cmd, "start-from", startFrom)
			if err != nil {
				return err
			}
			latest, err := startMinute(cmd, "start-to", startTo)
			if err != nil {
				return err
			}
			if earliest != nil && latest != nil && *earliest > *latest {
				return fmt.Errorf("--start-from must not follow --start-to within a day")
			}
			locale, err := cmdutil.SelectedLocale[openapi.WorkspaceScheduleListParamsLocale](cmd)
			if err != nil {
				return err
			}
			params := &openapi.WorkspaceScheduleListParams{
				Locale:          locale,
				DateFrom:        from,
				DateTo:          to,
				Weekday:         cmdutil.Int64PtrIfPositive(filters.weekday),
				StartMinuteFrom: earliest,
				StartMinuteTo:   latest,
				Limit:           cmdutil.Int64PtrIfPositive(filters.limit),
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.SubscribedSchedulesResponseSchema](c.WorkspaceScheduleList(cmd.Context(), params))
			if err != nil {
				return err
			}
			return outputScheduleList(cmdutil.NewListResult(data, "schedules").FinalizeServerSide(filters.limit), false)
		},
	}
	filters.addFlags(cmd)
	cmd.Flags().StringVar(&startFrom, "start-from", "", "Earliest class start, inclusive (HH:MM)")
	cmd.Flags().StringVar(&startTo, "start-to", "", "Latest class start, inclusive (HH:MM)")
	optionalInt(cmd, &filters.limit, "limit", "L", "Maximum meetings to return (1-300, default 150)")
	return cmd
}

func startMinute(cmd *cobra.Command, flag, raw string) (*int64, error) {
	if !cmd.Flags().Changed(flag) {
		return nil, nil
	}
	raw = strings.TrimSpace(raw)
	t, err := time.Parse("15:04", raw)
	if err != nil || len(raw) != len("15:04") {
		return nil, fmt.Errorf("--%s requires a Shanghai start time from 00:00 to 23:59 (HH:MM)", flag)
	}
	minute := int64(t.Hour()*60 + t.Minute())
	return &minute, nil
}

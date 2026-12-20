package bus

import (
	"cmp"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdBus() *cobra.Command {
	cmd := timetableCommand("bus [command]")
	cmd.Short = "Shuttle bus schedules"
	cmd.Example = `  # Find shuttle stops and their IDs
  life-ustc catalog bus campuses

  # Find the next bus, even after the last departure today
  life-ustc catalog bus next --from 1 --to 2

  # Browse today's timetable
  life-ustc catalog bus timetable --day-type auto

  # Check a travel date, including holiday changes
  life-ustc catalog bus timetable --date 2026-12-21 --from 7 --to 1

  # Browse both weekend schedules, including earlier trips
  life-ustc catalog bus --day-type weekend --all`
	timetable := timetableCommand("timetable")
	timetable.Aliases = []string{"q"}
	cmd.AddCommand(timetable, newCmdNext(), newCmdCampuses())
	return cmd
}

type routeOptions struct {
	from, to int
	now      string
}

func (o *routeOptions) addFlags(cmd *cobra.Command) {
	cmd.Flags().IntVar(&o.from, "from", 0, "Origin campus ID")
	cmd.Flags().IntVar(&o.to, "to", 0, "Destination campus ID")
	cmd.Flags().StringVar(&o.now, "now", "", "RFC 3339 instant or YYYY-MM-DD at midnight in Asia/Shanghai")
}

func (o routeOptions) validate(cmd *cobra.Command) error {
	if cmd.Flags().Changed("from") && o.from <= 0 {
		return fmt.Errorf("--from must be a positive campus ID")
	}
	if cmd.Flags().Changed("to") && o.to <= 0 {
		return fmt.Errorf("--to must be a positive campus ID")
	}
	if o.from != 0 && o.from == o.to {
		return fmt.Errorf("--from and --to must be different campuses")
	}
	return nil
}

func campusTime(value string, now time.Time) (time.Time, error) {
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Time{}, err
	}
	if value == "" {
		return now.In(shanghai), nil
	}
	if date, err := time.ParseInLocation(time.DateOnly, value, shanghai); err == nil {
		return date, nil
	}
	instant, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid --now %q (use RFC 3339 or YYYY-MM-DD)", value)
	}
	return instant.In(shanghai), nil
}

func loadTimetable(cmd *cobra.Command, serviceDate string) (*openapi.BusCalendarResponseSchema, error) {
	client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return nil, err
	}
	return api.ReadTypedResponse[openapi.BusCalendarResponseSchema](
		client.ShuttleTimetable(cmd.Context(), serviceDate),
	)
}

func newCmdCampuses() *cobra.Command {
	return &cobra.Command{
		Use:   "campuses",
		Short: "List shuttle campus IDs for --from and --to",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Bus stop IDs are independent of the academic campus directory.
			data, err := loadTimetable(cmd, "")
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data.Campuses)
			}
			rows := make([]map[string]any, 0, len(data.Campuses))
			for _, campus := range data.Campuses {
				rows = append(rows, map[string]any{
					"id":   campus.Id,
					"name": cmp.Or(campus.NamePrimary, campus.NameCn),
				})
			}
			output.Table(rows, []output.Column{{Header: "ID", Key: "id"}, {Header: "Campus", Key: "name"}})
			return nil
		},
	}
}

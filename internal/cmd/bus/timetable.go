package bus

import (
	"cmp"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

type timetableOptions struct {
	routeOptions
	day   string
	all   bool
	limit int
}

func timetableCommand(use string) *cobra.Command {
	var opts timetableOptions
	cmd := &cobra.Command{
		Use:   use,
		Short: "Browse full routes in the public shuttle timetable",
		Long:  "Browse the full route timetable across service days. Use --day-type auto for the Shanghai service day, or bus next for a dated trip between stops.",
		Example: `  life-ustc catalog bus timetable --from 1 --to 2 --day-type auto
  life-ustc catalog bus timetable --day-type saturday --show-departed`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opts.validate(cmd); err != nil {
				return err
			}
			if opts.limit < 0 {
				return fmt.Errorf("--limit cannot be negative")
			}
			now, err := campusTime(opts.now, time.Now())
			if err != nil {
				return err
			}
			if err := opts.resolveDay(now); err != nil {
				return err
			}
			data, err := loadTimetable(cmd)
			if err != nil {
				return err
			}
			opts.filter(data, now)
			if output.IsJSON() {
				return output.JSON(data)
			}
			renderBus(data)
			return nil
		},
	}
	opts.addFlags(cmd)
	cmd.Flags().StringVar(&opts.day, "day-type", "all", "Service day: auto, weekday, saturday, sunday, weekend, all")
	cmd.Flags().BoolVar(&opts.all, "show-departed", false, "Include trips that have already departed")
	cmd.Flags().BoolVar(&opts.all, "all", false, "Alias for --show-departed")
	cmd.Flags().IntVar(&opts.limit, "limit", 0, "Maximum trips in departure order (0 for all)")
	return cmd
}

func (o *timetableOptions) resolveDay(now time.Time) error {
	switch o.day {
	case "auto":
		switch now.Weekday() {
		case time.Saturday:
			o.day = "saturday"
		case time.Sunday:
			o.day = "sunday"
		default:
			o.day = "weekday"
		}
	case "all", "weekday", "saturday", "sunday", "weekend":
	default:
		return fmt.Errorf("invalid --day-type %q (use auto, weekday, saturday, sunday, weekend or all)", o.day)
	}
	return nil
}

func (o timetableOptions) filter(data *openapi.BusQueryResponseSchema, now time.Time) {
	routes := make(map[int]bool)
	for _, route := range data.Routes {
		from, to := -1, -1
		for _, stop := range route.Stops {
			switch stop.Campus.Id {
			case o.from:
				from = stop.StopOrder
			case o.to:
				to = stop.StopOrder
			}
		}
		routes[route.Id] = (o.from == 0 || from >= 0) && (o.to == 0 || to >= 0) &&
			(o.from == 0 || o.to == 0 || from < to)
	}

	// The server groups timetable rows by route. Apply the limit only after
	// sorting all matching trips by the selected boarding stop.
	minutes := make(map[int]int, len(data.Trips))
	trips := data.Trips[:0]
	cutoff := now.Hour()*60 + now.Minute()
	if now.Second() != 0 || now.Nanosecond() != 0 {
		cutoff++
	}
	for _, trip := range data.Trips {
		day := string(trip.DayType)
		weekend := o.day == "weekend" && (day == "saturday" || day == "sunday")
		if !routes[trip.RouteId] || (o.day != "all" && day != o.day && !weekend) {
			continue
		}
		departure := trip.DepartureMinutes
		if o.from != 0 {
			for _, stop := range trip.StopTimes {
				if stop.CampusId == o.from {
					departure = stop.MinutesSinceMidnight
					break
				}
			}
		}
		minutes[trip.Id] = math.MaxInt
		if departure != nil {
			if !o.all && *departure < cutoff {
				continue
			}
			minutes[trip.Id] = *departure
		}
		trips = append(trips, trip)
	}
	sort.SliceStable(trips, func(i, j int) bool {
		return minutes[trips[i].Id] < minutes[trips[j].Id]
	})
	if o.limit > 0 && len(trips) > o.limit {
		trips = trips[:o.limit]
	}
	data.Trips = trips
}

func renderBus(data *openapi.BusQueryResponseSchema) {
	if len(data.Trips) == 0 {
		output.Dim("  No bus schedules found.")
	}
	names := make(map[int]string)
	for _, route := range data.Routes {
		name := cmp.Or(route.NameCn, route.DescriptionPrimary)
		names[route.Id] = strings.ReplaceAll(name, " -> ", " → ")
	}

	var order []int
	groups := make(map[int][]int)
	for i, trip := range data.Trips {
		if _, ok := groups[trip.RouteId]; !ok {
			order = append(order, trip.RouteId)
		}
		groups[trip.RouteId] = append(groups[trip.RouteId], i)
	}
	for _, id := range order {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf("Route %d", id)
		}
		output.Bold("  " + name)
		for _, index := range groups[id] {
			trip := data.Trips[index]
			var stops []string
			for _, stop := range trip.StopTimes {
				if !stop.IsPassThrough && stop.CampusName != "" {
					stops = append(stops, stop.CampusName)
				}
			}
			line := fmt.Sprintf("    %-8s  %s → %s", trip.DayType, stopTime(trip.DepartureTime, false), stopTime(trip.ArrivalTime, false))
			if len(stops) > 0 {
				line += "  (" + strings.Join(stops, " → ") + ")"
			}
			fmt.Println(line)
		}
	}
	if notice := data.Notice; notice != nil && notice.Message != nil && *notice.Message != "" {
		fmt.Println()
		output.Dim("  Notice: " + *notice.Message)
	}
}

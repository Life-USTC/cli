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
	"github.com/Life-USTC/client-core/bus"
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
		Long: "Browse the full route timetable across service days. With --from or --to, times shown are for the selected stops. Estimates are marked, and JSON keeps the original stop times.\n\n" +
			"By default, the Shanghai clock hides departed trips on the reference service day. Other day types retain their full timetable. Use --day-type auto for the reference day, or bus next for a dated trip between stops.",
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
			routes := opts.matchingRoutes(data)
			times := opts.filter(data, routes, now)
			if output.IsJSON() {
				return output.JSON(data)
			}
			renderBus(data, routes, times)
			return nil
		},
	}
	opts.addFlags(cmd)
	cmd.Flags().StringVar(&opts.day, "day-type", "all", "Service day: auto, weekday, saturday, sunday, weekend, all")
	cmd.Flags().BoolVar(&opts.all, "show-departed", false, "Include departed trips on the reference service day")
	cmd.Flags().BoolVar(&opts.all, "all", false, "Alias for --show-departed")
	cmd.Flags().IntVar(&opts.limit, "limit", 0, "Maximum trips in departure order (0 for all)")
	return cmd
}

func (o *timetableOptions) resolveDay(now time.Time) error {
	switch o.day {
	case "auto":
		o.day = string(timetableServiceDay(now))
	case "all", "weekday", "saturday", "sunday", "weekend":
	default:
		return fmt.Errorf("invalid --day-type %q (use auto, weekday, saturday, sunday, weekend or all)", o.day)
	}
	return nil
}

func timetableServiceDay(now time.Time) openapi.BusQueryResponseSchemaTripsDayType {
	switch now.Weekday() {
	case time.Saturday:
		return openapi.BusQueryResponseSchemaTripsDayTypeSaturday
	case time.Sunday:
		return openapi.BusQueryResponseSchemaTripsDayTypeSunday
	default:
		return openapi.BusQueryResponseSchemaTripsDayTypeWeekday
	}
}

type timetableRoute struct {
	name, segment string
	// Zero keeps the published first or last stop of the route.
	from, to int
}

func (o timetableOptions) matchingRoutes(data *openapi.BusQueryResponseSchema) map[int]timetableRoute {
	routes := make(map[int]timetableRoute, len(data.Routes))
	for _, route := range data.Routes {
		name := cmp.Or(route.NameCn, route.DescriptionPrimary)
		selected := timetableRoute{name: strings.ReplaceAll(name, " -> ", " → ")}
		if o.from != 0 || o.to != 0 {
			from, to := -1, -1
			for i, stop := range route.Stops {
				if stop.Campus.Id == o.from || (o.from == 0 && i == 0) {
					from = i
				}
				if stop.Campus.Id == o.to || (o.to == 0 && i == len(route.Stops)-1) {
					to = i
				}
			}
			if from < 0 || from >= to {
				continue
			}
			label := func(i int) string {
				c := route.Stops[i].Campus
				return cmp.Or(c.NamePrimary, c.NameCn, fmt.Sprintf("Stop %d", c.Id))
			}
			selected.segment = label(from) + " → " + label(to)
			if from > 0 {
				selected.from = o.from
			}
			if to < len(route.Stops)-1 {
				selected.to = o.to
			}
		}
		routes[route.Id] = selected
	}
	return routes
}

type timetableTimes struct {
	boarding   int
	start, end string
}

// Keep the original route times and unpublished stop values intact for JSON.
func (r timetableRoute) times(data *openapi.BusQueryResponseSchema, index int) timetableTimes {
	trip := data.Trips[index]
	times := timetableTimes{
		boarding: math.MaxInt,
		start:    stopTime(trip.DepartureTime, false),
		end:      stopTime(trip.ArrivalTime, false),
	}
	if trip.DepartureMinutes != nil {
		times.boarding = *trip.DepartureMinutes
	}
	if r.from == 0 && r.to == 0 {
		return times
	}
	minutes := make([]*int, len(trip.StopTimes))
	from, to := -1, -1
	for i, stop := range trip.StopTimes {
		minutes[i] = stop.MinutesSinceMidnight
		if stop.CampusId == r.from {
			from = i
		}
		if stop.CampusId == r.to {
			to = i
		}
	}
	if r.from != 0 {
		times.start, times.boarding = timetableClock(minutes, from)
	}
	if r.to != 0 {
		times.end, _ = timetableClock(minutes, to)
	}
	return times
}

func timetableClock(minutes []*int, index int) (string, int) {
	clock, ok := bus.TimeAt(minutes, index)
	if !ok {
		return "—", math.MaxInt
	}
	value := fmt.Sprintf("%02d:%02d", clock.Minutes/60, clock.Minutes%60)
	return stopTime(&value, clock.Estimated), clock.Minutes
}

func (o timetableOptions) filter(data *openapi.BusQueryResponseSchema, routes map[int]timetableRoute, now time.Time) map[int]timetableTimes {
	// The server groups timetable rows by route. Apply the limit only after
	// sorting all matching trips by the selected boarding stop.
	times := make(map[int]timetableTimes, len(data.Trips))
	trips := data.Trips[:0]
	referenceDay := timetableServiceDay(now)
	cutoff := now.Hour()*60 + now.Minute()
	if now.Second() != 0 || now.Nanosecond() != 0 {
		cutoff++
	}
	for i, trip := range data.Trips {
		day := string(trip.DayType)
		weekend := o.day == "weekend" && (day == "saturday" || day == "sunday")
		route, ok := routes[trip.RouteId]
		if !ok || (o.day != "all" && day != o.day && !weekend) {
			continue
		}
		segment := route.times(data, i)
		// Legacy rows without a known day type use the reference clock.
		usesReferenceClock := trip.DayType == referenceDay || !trip.DayType.Valid()
		if !o.all && usesReferenceClock && segment.boarding < cutoff {
			continue
		}
		times[trip.Id] = segment
		trips = append(trips, trip)
	}
	sort.SliceStable(trips, func(i, j int) bool {
		return times[trips[i].Id].boarding < times[trips[j].Id].boarding
	})
	if o.limit > 0 && len(trips) > o.limit {
		trips = trips[:o.limit]
	}
	data.Trips = trips
	return times
}

func renderBus(data *openapi.BusQueryResponseSchema, routes map[int]timetableRoute, times map[int]timetableTimes) {
	if len(data.Trips) == 0 {
		output.Dim("  No bus schedules found.")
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
		route := routes[id]
		output.Bold("  " + cmp.Or(route.segment, route.name, fmt.Sprintf("Route %d", id)))
		if route.segment != "" && route.name != "" && route.name != route.segment {
			output.Dim("  Route: " + route.name)
		}
		for _, index := range groups[id] {
			trip := data.Trips[index]
			segment := times[trip.Id]
			line := fmt.Sprintf("    %-8s  %s → %s", trip.DayType, segment.start, segment.end)
			if route.segment != "" {
				fmt.Println(line)
				continue
			}
			var stops []string
			for _, stop := range trip.StopTimes {
				if !stop.IsPassThrough && stop.CampusName != "" {
					stops = append(stops, stop.CampusName)
				}
			}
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

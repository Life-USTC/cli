package bus

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/bus"
	"github.com/Life-USTC/client-core/calendar"
	"github.com/Life-USTC/client-core/server/openapi"
)

const (
	dayAuto     = "auto"
	dayWeekday  = string(openapi.BusCalendarResponseSchemaTripsDayTypeWeekday)
	daySaturday = string(openapi.BusCalendarResponseSchemaTripsDayTypeSaturday)
	daySunday   = string(openapi.BusCalendarResponseSchemaTripsDayTypeSunday)
	dayWeekend  = "weekend"
	dayAll      = "all"
)

var dayTypes = []string{dayAuto, dayWeekday, daySaturday, daySunday, dayWeekend, dayAll}

type timetableOptions struct {
	routeOptions
	day   string
	date  string
	all   bool
	limit int
}

func timetableCommand(use string) *cobra.Command {
	var opts timetableOptions
	cmd := &cobra.Command{
		Use:   use,
		Short: "Browse full routes in the public shuttle timetable",
		Long: "Browse the full route timetable across service days. With --from or --to, times shown are for the selected stops. Estimates are marked, and JSON keeps the original stop times.\n\n" +
			"Use --date for a full Shanghai service date or --day-type auto for upcoming trips at the reference time. These include published holiday and extra service. Other day types preview recurring patterns, hiding departed trips on the reference day.",
		Example: `  life-ustc catalog bus timetable --from 1 --to 2 --day-type auto
  life-ustc catalog bus timetable --date 2026-12-21 --from 7 --to 1
  life-ustc catalog bus timetable --day-type saturday --show-departed`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opts.validate(cmd); err != nil {
				return err
			}
			if opts.limit < 0 {
				return fmt.Errorf("--limit cannot be negative")
			}
			current := opts
			now, day, err := current.reference(cmd)
			if err != nil {
				return err
			}
			data, err := loadTimetable(cmd, day)
			if err != nil {
				return err
			}
			if day != "" && data.Service != nil && data.Service.Date.Format(time.DateOnly) != day {
				return fmt.Errorf("the server returned a timetable for a different date")
			}
			if current.date != "" && data.Service == nil {
				return fmt.Errorf("the server does not support dated timetables")
			}
			routes := current.matchingRoutes(data)
			times := current.filter(data, routes, now)
			if output.IsJSON() {
				return output.JSON(data)
			}
			renderBus(data, routes, times)
			return nil
		},
	}
	opts.addFlags(cmd)
	cmd.Flags().StringVar(&opts.date, "date", "", "Full Shanghai service date (YYYY-MM-DD), including temporary changes")
	cmd.MarkFlagsMutuallyExclusive("date", "now")
	cmd.Flags().StringVar(&opts.day, "day-type", dayAll, "Service day: "+strings.Join(dayTypes, ", "))
	_ = cmd.RegisterFlagCompletionFunc("day-type", cmdutil.CompleteChoices(dayTypes))
	cmd.Flags().BoolVar(&opts.all, "show-departed", false, "Include departed trips on the reference service day")
	cmd.Flags().BoolVar(&opts.all, "all", false, "Alias for --show-departed")
	cmd.Flags().IntVar(&opts.limit, "limit", 0, "Maximum trips in departure order (0 for all)")
	return cmd
}

func (o *timetableOptions) reference(cmd *cobra.Command) (time.Time, string, error) {
	if cmd.Flags().Changed("date") {
		if cmd.Flags().Changed("day-type") && o.day != dayAuto {
			return time.Time{}, "", fmt.Errorf("--date cannot be combined with a recurring --day-type")
		}
		midnight, err := calendar.ParseDate(o.date)
		if err != nil {
			return time.Time{}, "", fmt.Errorf("invalid --date %q (use YYYY-MM-DD)", o.date)
		}
		o.day = string(timetableServiceDay(midnight))
		return midnight, o.date, nil
	}
	now, err := campusTime(o.now, time.Now())
	if err != nil {
		return time.Time{}, "", err
	}
	date := ""
	if o.day == dayAuto {
		date = calendar.ShanghaiDate(now)
	}
	return now, date, o.resolveDay(now)
}

func (o *timetableOptions) resolveDay(now time.Time) error {
	if !slices.Contains(dayTypes, o.day) {
		return fmt.Errorf("invalid --day-type %q (choose from %s)", o.day, strings.Join(dayTypes, ", "))
	}
	if o.day == dayAuto {
		o.day = string(timetableServiceDay(now))
	}
	return nil
}

func timetableServiceDay(now time.Time) openapi.BusCalendarResponseSchemaTripsDayType {
	switch now.Weekday() {
	case time.Saturday:
		return openapi.BusCalendarResponseSchemaTripsDayTypeSaturday
	case time.Sunday:
		return openapi.BusCalendarResponseSchemaTripsDayTypeSunday
	default:
		return openapi.BusCalendarResponseSchemaTripsDayTypeWeekday
	}
}

type timetableRoute struct {
	name, segment string
	// Zero keeps the published first or last stop of the route.
	from, to int
}

func (o timetableOptions) matchingRoutes(data *openapi.BusCalendarResponseSchema) map[int]timetableRoute {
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
func (r timetableRoute) times(data *openapi.BusCalendarResponseSchema, index int) timetableTimes {
	trip := data.Trips[index]
	estimated := func(i int) bool {
		return i >= 0 && i < len(trip.StopTimes) && trip.StopTimes[i].Estimated != nil && *trip.StopTimes[i].Estimated
	}
	times := timetableTimes{
		boarding: math.MaxInt,
		start:    stopTime(trip.DepartureTime, estimated(0)),
		end:      stopTime(trip.ArrivalTime, estimated(len(trip.StopTimes)-1)),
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
		times.start, times.boarding = timetableClock(minutes, from, estimated(from))
	}
	if r.to != 0 {
		times.end, _ = timetableClock(minutes, to, estimated(to))
	}
	return times
}

func timetableClock(minutes []*int, index int, estimated bool) (string, int) {
	clock, ok := bus.TimeAt(minutes, index)
	if !ok {
		return "—", math.MaxInt
	}
	value := fmt.Sprintf("%02d:%02d", clock.Minutes/60, clock.Minutes%60)
	return stopTime(&value, clock.Estimated || estimated), clock.Minutes
}

func (o timetableOptions) filter(data *openapi.BusCalendarResponseSchema, routes map[int]timetableRoute, now time.Time) map[int]timetableTimes {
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
		weekend := o.day == dayWeekend && (day == daySaturday || day == daySunday)
		route, ok := routes[trip.RouteId]
		if !ok || (o.day != dayAll && day != o.day && !weekend) {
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

func renderBus(data *openapi.BusCalendarResponseSchema, routes map[int]timetableRoute, times map[int]timetableTimes) {
	if service := data.Service; service != nil {
		output.Bold("  " + service.Date.Format(time.DateOnly) + " · " + serviceLabel(service))
		if service.Status == "unpublished" {
			output.Dim("  The timetable for this date has not been published.")
			return
		}
		if service.Status == "suspended" || allRoutesSuspended(service, routes) {
			output.Dim("  Service is suspended on this date.")
			renderServiceSources(service, routes)
			return
		}
	}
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
			line := fmt.Sprintf("    %-8s  %s → %s", trip.DayType, segment.start, segment.end) + tripNotes(trip.ServiceInfo)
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
	if data.Service != nil {
		renderServiceSources(data.Service, routes)
		return
	}
	if notice := data.Notice; notice != nil && notice.Message != nil && *notice.Message != "" {
		fmt.Println()
		output.Dim("  Notice: " + *notice.Message)
	}
}

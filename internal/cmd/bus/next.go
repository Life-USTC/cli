package bus

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

func newCmdNext() *cobra.Command {
	var opts routeOptions
	cmd := &cobra.Command{
		Use:   "next",
		Short: "Find the next departure between two campuses, including later service dates",
		Example: `  life-ustc catalog bus campuses
  life-ustc catalog bus next --from 1 --to 2
  life-ustc catalog bus next --from 1 --to 2 --now 2026-12-12T23:50:00+08:00 --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opts.validate(cmd); err != nil {
				return err
			}
			var at *string
			if opts.now != "" {
				if _, err := campusTime(opts.now, time.Now()); err != nil {
					return err
				}
				at = &opts.now
			}
			client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			data, err := api.ReadTypedResponse[openapi.BusCalendarNextResponseSchema](
				client.NextShuttle(cmd.Context(), int64(opts.from), int64(opts.to), at),
			)
			if err != nil {
				return err
			}
			if !data.TimeZone.Valid() || (data.NextDeparture != nil && data.NextDeparture.ServiceDate.IsZero()) {
				return fmt.Errorf("server did not return a dated bus schedule")
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			renderNext(data)
			return nil
		},
	}
	opts.addFlags(cmd)
	_ = cmd.MarkFlagRequired("from")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func renderNext(data *openapi.BusCalendarNextResponseSchema) {
	trip := data.NextDeparture
	if service := data.Service; service != nil {
		switch service.Status {
		case "unpublished":
			output.Dim("  " + service.Date.Format(time.DateOnly) + " · Timetable not yet published.")
			if trip == nil {
				return
			}
		case "suspended":
			output.Dim("  " + service.Date.Format(time.DateOnly) + " · Service suspended.")
			if trip == nil {
				return
			}
		}
	}
	if trip == nil {
		if data.Message != nil && *data.Message != "" {
			output.Dim("  " + *data.Message)
		} else {
			output.Dim("  No upcoming bus found for these campuses.")
		}
		return
	}

	origin, destination := "", ""
	if trip.OriginCampus != nil {
		origin = cmp.Or(trip.OriginCampus.NamePrimary, trip.OriginCampus.NameCn)
	}
	if trip.DestinationCampus != nil {
		destination = cmp.Or(trip.DestinationCampus.NamePrimary, trip.DestinationCampus.NameCn)
	}
	route := strings.ReplaceAll(trip.Route.NameCn, " -> ", " → ")
	heading := route
	if origin != "" && destination != "" {
		heading = origin + " → " + destination
	}
	if heading != "" {
		output.Bold("  " + heading)
	}
	serviceDate := trip.ServiceDate.Format(time.DateOnly)
	departure := stopTime(trip.DepartureTime, trip.DepartureEstimated)
	arrival := stopTime(trip.ArrivalTime, trip.ArrivalEstimated)
	line := fmt.Sprintf("  %s  %s → %s  (%s)", serviceDate, departure, arrival, data.TimeZone)
	if trip.ArrivalAtMs != nil && trip.ArrivalTime != nil && *trip.ArrivalTime != "" {
		arrivalTime, err := campusTime("", time.UnixMilli(*trip.ArrivalAtMs))
		if arrivalDate := arrivalTime.Format(time.DateOnly); err == nil && arrivalDate > serviceDate {
			line = fmt.Sprintf("  Depart  %s  %s\n  Arrive  %s  %s\n  (%s)", serviceDate, departure, arrivalDate, arrival, data.TimeZone)
		}
	}
	if minutes := trip.MinutesUntilDeparture; minutes != nil {
		line += fmt.Sprintf("  in %d min", *minutes)
	}
	fmt.Println(line + tripNotes(trip.ServiceInfo))
	service := data.Service
	if data.NextService != nil {
		service = data.NextService
	}
	if service != nil && service.Date.Format(time.DateOnly) == serviceDate {
		output.Dim("  " + serviceLabel(service))
	}
	if info := trip.ServiceInfo; info != nil {
		renderSource(info.Title, info.Boarding, info.SourceUrl)
	}
	if route != "" && route != heading {
		output.Dim("  Route: " + route)
	}
}

func stopTime(clock *string, estimated bool) string {
	if clock == nil || *clock == "" {
		return "—"
	}
	if estimated {
		return *clock + " (estimated)"
	}
	return *clock
}

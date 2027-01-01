package weather

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

const (
	defaultLocationKey = string(openapi.CatalogWeatherGetParamsLocationKeyUstcMain)
	gaoxinLocationKey  = string(openapi.CatalogWeatherGetParamsLocationKeyUstcGaoxin)
)

// NewCmdWeather queries the server's canonical campus weather locations.
func NewCmdWeather() *cobra.Command {
	locationKey := defaultLocationKey
	cmd := &cobra.Command{
		Use:   "weather",
		Short: "Show campus weather",
		Long:  "Query current conditions and forecasts for a USTC weather location.",
		Example: `  # Main campus (the default)
  life-ustc catalog weather

  # Gaoxin campus
  life-ustc catalog weather --location-key ustc-gaoxin

  # Get the complete response for scripts
  life-ustc catalog weather --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateLocationKey(locationKey); err != nil {
				return err
			}
			client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			key := openapi.CatalogWeatherGetParamsLocationKey(locationKey)
			data, err := fetchWeather(cmd.Context(), client, &openapi.CatalogWeatherGetParams{LocationKey: &key})
			if err != nil {
				return err
			}
			return render(data)
		},
	}
	cmd.Flags().StringVar(&locationKey, "location-key", defaultLocationKey, "Weather location ("+defaultLocationKey+" or "+gaoxinLocationKey+")")
	_ = cmd.RegisterFlagCompletionFunc("location-key", cmdutil.CompleteChoices([]string{defaultLocationKey, gaoxinLocationKey}))
	return cmd
}

func fetchWeather(ctx context.Context, client *api.TypedClient, params *openapi.CatalogWeatherGetParams) (any, error) {
	return api.ParseResponse[openapi.WeatherSnapshotResponseSchema](client.CatalogWeatherGet(ctx, params))
}

func validateLocationKey(value string) error {
	if !openapi.CatalogWeatherGetParamsLocationKey(value).Valid() {
		return fmt.Errorf("--location-key must be %s or %s", defaultLocationKey, gaoxinLocationKey)
	}
	return nil
}

func render(data any) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	current := cmdutil.AsMap(m["current"])
	temperature := measurement(current["temperature"], "°C")
	condition := output.Resolve(current, "condition.text")
	if temperature == "" {
		temperature = "No reading"
		if condition == "未知" {
			condition = nil
		}
	}
	// Keep labels short enough for a full date even in a 24-column terminal.
	output.WrappedKV([]output.KVPair{
		{Key: "Location", Value: output.Resolve(m, "location.name")},
		{Key: "Key", Value: output.Resolve(m, "location.key")},
		{Key: "Temp", Value: temperature},
		{Key: "Condition", Value: condition, SkipEmpty: true},
		{Key: "Feels", Value: measurement(current["feelsLike"], "°C"), SkipEmpty: true},
		{Key: "Humidity", Value: measurement(current["humidity"], "%"), SkipEmpty: true},
		{Key: "Pressure", Value: current["pressure"], SkipEmpty: true},
		{Key: "Wind dir", Value: current["windDirection"], SkipEmpty: true},
		{Key: "Wind", Value: current["windSpeed"], SkipEmpty: true},
		{Key: "Observed", Value: weatherTime(current["observedAt"]), SkipEmpty: true},
		{Key: "Source", Value: current["source"], SkipEmpty: true},
		{Key: "Fetched", Value: weatherTime(m["fetchedAt"])},
		{Key: "Providers", Value: providerList(m["providers"]), SkipEmpty: true},
	}, "Weather (UTC+8)")

	for _, alert := range cmdutil.RowsFromAny(m["alerts"]) {
		output.WrappedKV([]output.KVPair{
			{Key: "Title", Value: alert["title"]},
			{Key: "Level", Value: alert["level"], SkipEmpty: true},
			{Key: "Issued", Value: weatherTime(alert["issuedAt"]), SkipEmpty: true},
			{Key: "Details", Value: alert["content"], SkipEmpty: true},
		}, "Weather alert")
	}
	return renderForecast(m)
}

func renderForecast(snapshot map[string]any) error {
	days := cmdutil.RowsFromAny(snapshot["daily"])
	if len(days) == 0 {
		return nil
	}
	fmt.Println()
	output.Bold("  Forecast (°C)")
	return output.OutputListWithFallback(snapshot, days, []output.Column{
		{Header: "Date", Key: "date"},
		{Header: "Low", Key: "temperatureLow"},
		{Header: "High", Key: "temperatureHigh"},
		{Header: "Condition", Key: "condition.text"},
	}, 0, 0, func() {
		rows := make([]output.KVPair, 0, len(days))
		for _, day := range days {
			value := fmt.Sprintf("%v to %v", day["temperatureLow"], day["temperatureHigh"])
			if label, _ := output.Resolve(day, "condition.text").(string); label != "" {
				value += " · " + label
			}
			rows = append(rows, output.KVPair{Key: cmdutil.CampusDay(day["date"]), Value: value})
		}
		output.WrappedKV(rows, "")
	})
}

func providerList(value any) string {
	sources, _ := value.([]any)
	names := make([]string, 0, len(sources))
	for _, source := range sources {
		names = append(names, fmt.Sprint(source))
	}
	return strings.Join(names, ", ")
}

func measurement(value any, unit string) string {
	if value == nil {
		return ""
	}
	return output.FormatCellPlain(value) + unit
}

func weatherTime(value any) string {
	raw, _ := value.(string)
	if t, ok := timeutil.ParseAPI(raw); ok {
		return timeutil.FormatDeadline(t)
	}
	return raw
}

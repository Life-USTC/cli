package bus

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdBusPreferences() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "bus-preferences [command]",
		Short: "Manage your shuttle bus preferences",
		Args:  cobra.NoArgs,
	}
	get := newCmdPreferences()
	get.Use = "get"
	set := newCmdSetPreferences()
	set.Use = "set"
	cmd.AddCommand(get, set)
	return cmd
}

func newCmdPreferences() *cobra.Command {
	return &cobra.Command{
		Use:     "preferences",
		Aliases: []string{"prefs"},
		Short:   "Show your bus preferences",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			rawData, err := api.ParseResponse[openapi.BusPreferenceResponseSchema](
				c.WorkspaceBusPreferencesGet(api.Ctx()),
			)
			if err != nil {
				return err
			}
			data := cmdutil.AsMap(rawData)
			// API returns {"preference": {...}}; unwrap before display
			if pref := cmdutil.AsMap(data["preference"]); pref != nil {
				data = pref
			}
			return output.OutputDetail(data, []output.FieldDef{
				{Key: "preferredOriginCampusId", Label: "Preferred origin"},
				{Key: "preferredDestinationCampusId", Label: "Preferred destination"},
				{Key: "showDepartedTrips", Label: "Show departed"},
			}, "Bus preferences")
		},
	}
}

func newCmdSetPreferences() *cobra.Command {
	var (
		origin, destination int
		showDeparted        bool
		rawJSON             string
	)
	cmd := &cobra.Command{
		Use:   "set-preferences",
		Short: "Update bus preferences",
		Example: `  # Set preferred origin and destination
  life-ustc workspace bus-preferences set --origin 1 --destination 2

  # Enable showing departed trips
  life-ustc workspace bus-preferences set --show-departed

  # Set from raw JSON
  life-ustc workspace bus-preferences set --raw-json '{"showDepartedTrips":true}'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			var body openapi.WorkspaceBusPreferencesSetJSONRequestBody
			if rawJSON != "" {
				decoder := json.NewDecoder(strings.NewReader(rawJSON))
				decoder.DisallowUnknownFields()
				var parsed *openapi.WorkspaceBusPreferencesSetJSONRequestBody
				if err := decoder.Decode(&parsed); err != nil {
					return fmt.Errorf("invalid JSON: %w", err)
				}
				if parsed == nil {
					return fmt.Errorf("bus preferences must be a JSON object")
				}
				if err := decoder.Decode(new(any)); err != io.EOF {
					return fmt.Errorf("bus preferences must contain exactly one JSON object")
				}
				body = *parsed
			} else {
				if !cmd.Flags().Changed("origin") && !cmd.Flags().Changed("destination") && !cmd.Flags().Changed("show-departed") {
					return fmt.Errorf("specify at least one flag (--origin, --destination, --show-departed) or use --raw-json")
				}
				existing, err := api.ReadTypedResponse[openapi.BusPreferenceResponseSchema](c.WorkspaceBusPreferencesGet(api.Ctx()))
				if err != nil {
					return err
				}

				body.PreferredOriginCampusId = existing.Preference.PreferredOriginCampusId
				body.PreferredDestinationCampusId = existing.Preference.PreferredDestinationCampusId
				body.ShowDepartedTrips = existing.Preference.ShowDepartedTrips
				if cmd.Flags().Changed("origin") {
					body.PreferredOriginCampusId = &origin
				}
				if cmd.Flags().Changed("destination") {
					body.PreferredDestinationCampusId = &destination
				}
				if cmd.Flags().Changed("show-departed") {
					body.ShowDepartedTrips = showDeparted
				}
			}
			_, err = api.ParseResponse[openapi.BusPreferenceResponseSchema](c.WorkspaceBusPreferencesSet(api.Ctx(), body))
			if err != nil {
				return err
			}
			output.Success("Bus preferences updated.")
			return nil
		},
	}
	cmd.Flags().IntVar(&origin, "origin", 0, "Preferred origin campus ID")
	cmd.Flags().IntVar(&destination, "destination", 0, "Preferred destination campus ID")
	cmd.Flags().BoolVar(&showDeparted, "show-departed", false, "Show departed trips by default")
	cmd.Flags().StringVar(&rawJSON, "raw-json", "", "Set preferences from raw JSON body")
	return cmd
}

package bus

import (
	"fmt"
	"reflect"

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
	cmd.AddCommand(newCmdPreferences(), newCmdSetPreferences())
	return cmd
}

func newCmdPreferences() *cobra.Command {
	return &cobra.Command{
		Use:     "get",
		Aliases: []string{"prefs"},
		Short:   "Show your bus preferences",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			rawData, err := api.ParseResponse[openapi.BusPreferenceResponseSchema](
				c.WorkspaceBusPreferencesGet(cmd.Context()),
			)
			if err != nil {
				return err
			}
			preference := cmdutil.AsMap(rawData)["preference"]
			return output.OutputDetail(preference, []output.FieldDef{
				{Key: "preferredOriginCampusId", Label: "Preferred origin"},
				{Key: "preferredDestinationCampusId", Label: "Preferred destination"},
				{Key: "showDepartedTrips", Label: "Show departed"},
			}, "Bus preferences")
		},
	}
}

func newCmdSetPreferences() *cobra.Command {
	var flags preferenceFlags
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Change selected bus preferences and keep the others",
		Long:  "Change the supplied preferences. Partial updates read the saved settings first. In JSON, use null to clear a campus.",
		Args:  cobra.NoArgs,
		Example: `  # Change the route and keep the current display setting
  life-ustc workspace bus-preferences set --origin 1 --destination 2

  # Show departed trips without resetting either campus
  life-ustc workspace bus-preferences set --show-departed --jq '.showDepartedTrips'

  # Clear the destination and keep the other settings
  life-ustc workspace bus-preferences set --raw-json '{"preferredDestinationCampusId":null}' --json`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			update, err := flags.parse(cmd)
			if err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			var body openapi.WorkspaceBusPreferencesSetJSONRequestBody
			if !update.complete() {
				existing, err := api.ReadTypedResponse[openapi.BusPreferenceResponseSchema](c.WorkspaceBusPreferencesGet(cmd.Context()))
				if err != nil {
					return fmt.Errorf("could not read saved bus preferences. No changes sent: %w", err)
				}
				body = existing.Preference
				if err := validateCampuses(body.PreferredOriginCampusId, body.PreferredDestinationCampusId); err != nil {
					return fmt.Errorf("invalid saved bus preferences. No changes sent: %w", err)
				}
			}
			update.apply(&body)
			saved, err := api.ReadTypedResponse[openapi.BusPreferenceResponseSchema](c.WorkspaceBusPreferencesSet(cmd.Context(), body))
			const check = "Run 'life-ustc workspace bus-preferences get' before retrying"
			if err != nil {
				return fmt.Errorf("could not confirm bus preferences: %w. %s", err, check)
			}
			if !reflect.DeepEqual(openapi.WorkspaceBusPreferencesSetJSONRequestBody(saved.Preference), body) {
				return fmt.Errorf("saved bus preferences differ from the request. %s", check)
			}
			if output.IsJSON() {
				return output.JSON(saved.Preference)
			}
			output.Success("Bus preferences updated.")
			return nil
		},
	}
	cmd.Flags().IntVar(&flags.origin, "origin", 0, "Preferred origin campus ID")
	cmd.Flags().IntVar(&flags.destination, "destination", 0, "Preferred destination campus ID")
	cmd.Flags().BoolVar(&flags.showDeparted, "show-departed", false, "Show departed trips by default")
	cmd.Flags().StringVar(&flags.raw, "raw-json", "", "Change selected settings with a JSON object. Use null to clear a campus")
	return cmd
}

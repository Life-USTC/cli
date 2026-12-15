package room

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

// NewCmdRoom exposes room map lookups from the public catalog.
func NewCmdRoom() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "room [command]",
		Aliases: []string{"rooms"},
		Short:   "Look up campus room maps",
		Args:    cobra.NoArgs,
	}
	cmd.AddCommand(newCmdMap())
	return cmd
}

func newCmdMap() *cobra.Command {
	return &cobra.Command{
		Use:     "map <code>",
		Aliases: []string{"get", "show"},
		Short:   "Show the map for a room or building",
		Example: `  life-ustc catalog room map <room-code>
  life-ustc catalog room map <building-code> --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			code, err := normalizeRoomCode(args[0])
			if err != nil {
				return err
			}
			client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			data, err := fetchRoomMap(cmd.Context(), client, code)
			if err != nil {
				return err
			}
			if err := output.OutputDetail(data, []output.FieldDef{
				{Key: "code", Label: "Code"},
				{Key: "status", Label: "Status"},
				{Key: "building", Label: "Building", SkipEmpty: true},
				{Key: "floor", Label: "Floor", SkipEmpty: true},
				{Key: "imageUrl", Label: "Map image", SkipEmpty: true},
				{Key: "sourceImageUrl", Label: "Source image", SkipEmpty: true},
			}, "Room map"); err != nil {
				return err
			}
			if !output.IsJSON() && cmdutil.AsMap(data)["status"] == string(openapi.Unavailable) {
				fmt.Println("\nNo map is published for this code.")
				// The client has validated the server and normalized its final slash.
				if directory, err := url.Parse(client.Server + "catalog/rooms"); err == nil {
					fmt.Printf("Browse classroom maps to check the code:\n%s\n", directory)
				}
			}
			return nil
		},
	}
}

func fetchRoomMap(ctx context.Context, client *api.TypedClient, code string) (any, error) {
	return api.ParseResponse[openapi.RoomMapResponseSchema](client.CatalogRoomsMap(ctx, code))
}

func normalizeRoomCode(value string) (string, error) {
	code := strings.TrimSpace(value)
	if code == "" {
		return "", fmt.Errorf("room code must not be empty")
	}
	return code, nil
}

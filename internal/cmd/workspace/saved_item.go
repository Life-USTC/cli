package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/text/unicode/norm"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

var savedTypes = []string{
	string(openapi.FavoriteTypeSection),
	string(openapi.FavoriteTypeCourse),
	string(openapi.FavoriteTypeTeacher),
	string(openapi.FavoriteTypeEvent),
	string(openapi.FavoriteTypeOrganizer),
	string(openapi.FavoriteTypePublication),
	string(openapi.FavoriteTypeRoom),
}

var savedTypeNames = strings.Join(savedTypes, ", ")

func newCmdSavedItem() *cobra.Command {
	cmd := &cobra.Command{
		Use: "saved-item <command>", Aliases: []string{"saved", "favorite", "favorites"},
		Short: "Find and manage your favorites",
		Long: `Save a section to add its timetable, exams and assignments to your schedule.
Save an activity to add it to your calendar and enable its reminders. Save
an organizer for updates about their activities. Saving again preserves
your role and reminder settings. Removing a favorite ends those effects.
Saving does not register you with the university.

Use a section or course JW ID, teacher ID, Young ID, organizer ID,
publication ID or room code. Copy the full ID from its directory.`,
	}
	cmd.AddCommand(newSavedList(), savedRecordCommand("get", "Check whether a record is saved"), savedRecordCommand("add", "Add a favorite"), savedRecordCommand("remove", "Remove a favorite and its associated reminders"))
	return cmd
}

func newSavedList() *cobra.Command {
	var kind, search string
	var page, limit int
	cmd := &cobra.Command{
		Use: "list", Aliases: []string{"ls"}, Short: "Search one directory or all saved records",
		Example: "  life-ustc workspace saved-item list --type section --search IS3003\n  life-ustc workspace saved-item list --limit 20 --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := cmdutil.ValidateCatalogPage(cmd, page, limit); err != nil {
				return err
			}
			if cmd.Flags().Changed("type") && !openapi.FavoriteType(kind).Valid() {
				return fmt.Errorf("--type must be one of %s", savedTypeNames)
			}
			if cmdutil.UTF16Length(search) > 200 || strings.ContainsRune(search, 0) {
				return errors.New("--search must be at most 200 characters and cannot contain NUL")
			}
			params, err := youngutil.PageParams(page, limit)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			var filter *openapi.ListSavedItemsParamsType
			if kind != "" {
				value := openapi.ListSavedItemsParamsType(kind)
				filter = &value
			}
			// Use the complete path as identity. Distinct types may share the same ID.
			data, err := youngutil.FetchList(cmd, func(ctx context.Context, query url.Values) (any, error) {
				p := openapi.ListSavedItemsParams{Type: filter, Search: cmdutil.StringPtrIfSet(strings.TrimSpace(search))}
				if query.Has("page") {
					n, err := strconv.Atoi(query.Get("page"))
					if err != nil || n > cmdutil.CatalogMaxPage {
						return nil, errors.New("too many results, narrow --search or --type")
					}
					p.Page = &n
				}
				if query.Has("pageSize") {
					n, err := strconv.Atoi(query.Get("pageSize"))
					if err != nil {
						return nil, err
					}
					p.PageSize = &n
				}
				return api.ParseResponse[openapi.FavoritePage](client.ListSavedItems(ctx, &p, openapi.AcceptFavorites))
			}, params, cmdutil.PageOptions{
				Path: "/api/workspace/saved-items", Key: "data", IdentityKey: "path",
				PageSize: cmdutil.CatalogMaxPageSize, MaxPage: cmdutil.CatalogMaxPage, Limit: limit,
			})
			if err != nil {
				return savedError(err)
			}
			list := cmdutil.NewListResult(data, "data")
			return output.OutputList(list.Raw, list.Rows, []output.Column{{Header: "Type", Key: "type"}, {Header: "ID", Key: "id"}, {Header: "Title", Key: "title"}, {Header: "Details", Key: "subtitle"}, {Header: "Path", Key: "path"}}, list.Total, list.Page)
		},
	}
	cmd.Flags().StringVar(&kind, "type", "", "Filter by "+savedTypeNames)
	_ = cmd.RegisterFlagCompletionFunc("type", cmdutil.CompleteChoices(savedTypes))
	cmd.Flags().StringVar(&search, "search", "", "Match titles, codes or related names")
	cmdutil.AddCatalogPageFlags(cmd, &page, &limit)
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

var savedRoom = regexp.MustCompile("^[A-Z0-9]+(-[A-Z0-9]+)*$")

func savedID(kind openapi.FavoriteType, id string) (string, error) {
	if !kind.Valid() {
		return "", fmt.Errorf("type must be one of %s", savedTypeNames)
	}
	if id == "" || id != strings.TrimSpace(id) || id == "." || id == ".." || strings.IndexFunc(id, unicode.IsControl) >= 0 || strings.ContainsAny(id, "/\\?#") || cmdutil.UTF16Length(id) > 200 {
		return "", errors.New("expected one public record ID, without URL components")
	}
	switch kind {
	case openapi.FavoriteTypeSection, openapi.FavoriteTypeCourse, openapi.FavoriteTypeTeacher:
		if _, err := cmdutil.ParseCatalogID(string(kind), id); err != nil {
			return "", err
		}
		if strings.HasPrefix(id, "0") {
			return "", errors.New("expected a canonical numeric ID without leading zeros")
		}
	case openapi.FavoriteTypeOrganizer:
		// School IDs already contain an encoded source ID. Keep it intact for
		// the API path and let the server enforce its canonical spelling.
		if source, ok := strings.CutPrefix(id, "school:"); ok {
			decoded, err := url.PathUnescape(source)
			if err != nil || decoded == "" || !utf8.ValidString(decoded) {
				return "", errors.New("expected the full organizer ID from the directory")
			}
		}
	case openapi.FavoriteTypeRoom:
		if cmdutil.UTF16Length(id) > 64 {
			return "", errors.New("invalid room code")
		}
		id = strings.ToUpper(norm.NFKC.String(id))
		if len(id) > 64 || !savedRoom.MatchString(id) {
			return "", errors.New("invalid room code")
		}
	}
	return id, nil
}

func savedRecordCommand(action, help string) *cobra.Command {
	return &cobra.Command{
		Use: action + " <type> <id>", Short: help, Args: cobra.ExactArgs(2),
		Example: "  life-ustc workspace saved-item " + action + " room 3A204",
		RunE: func(cmd *cobra.Command, args []string) error {
			kind := openapi.FavoriteType(args[0])
			id, err := savedID(kind, args[1])
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			var state *openapi.FavoriteState
			switch action {
			case "get":
				state, err = api.ReadTypedResponse[openapi.FavoriteState](client.GetSavedItem(cmd.Context(), openapi.GetSavedItemParamsType(kind), id, openapi.AcceptFavorites))
			case "add":
				state, err = api.ReadTypedResponse[openapi.FavoriteState](client.SaveItem(cmd.Context(), openapi.SaveItemParamsType(kind), id, openapi.AcceptFavorites))
			case "remove":
				state, err = api.ReadTypedResponse[openapi.FavoriteState](client.RemoveSavedItem(cmd.Context(), openapi.RemoveSavedItemParamsType(kind), id, openapi.AcceptFavorites))
			default:
				return errors.New("unknown favorite action")
			}
			if err != nil {
				return savedError(err)
			}
			if state.Id != id || openapi.FavoriteType(state.Type) != kind || action != "get" && state.Saved != (action == "add") {
				return errors.New("could not confirm favorite state for the requested record. Check with saved-item get before retrying")
			}
			data, err := api.PresentationData(state)
			if err != nil {
				return err
			}
			label := "Not saved"
			if state.Saved {
				label = "Saved"
			}
			return cmdutil.WriteResult(data, fmt.Sprintf("%s %s %s", label, kind, id))
		},
	}
}

func savedError(err error) error {
	var response *api.ResponseStatusError
	if errors.As(err, &response) && (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden) {
		return errors.New("favorite access denied. Use life-ustc account login to review the requested permissions")
	}
	return api.SafeResponseError(err)
}

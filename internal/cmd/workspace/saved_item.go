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

	"github.com/spf13/cobra"
	"golang.org/x/text/unicode/norm"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

const savedTypes = "section, course, teacher, event, publication, room"

func newCmdSavedItem() *cobra.Command {
	cmd := &cobra.Command{Use: "saved-item <command>", Aliases: []string{"saved"}, Short: "Find and manage private bookmarks", Long: "Save records for later without joining a class, tracking an event, following an organizer or changing reminders. Use a section or course JW ID, teacher ID, Young event ID, publication ID or room code."}
	cmd.AddCommand(newSavedList(), savedRecordCommand("get", "Check bookmark status"), savedRecordCommand("add", "Save a record for later"), savedRecordCommand("remove", "Remove a bookmark"))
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
			if cmd.Flags().Changed("type") && !openapi.SavedItemType(kind).Valid() {
				return fmt.Errorf("--type must be one of %s", savedTypes)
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
			data, err := youngutil.FetchAllIfUnpaged(cmd.Context(), func(ctx context.Context, query url.Values) (any, error) {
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
				return api.ParseResponse[openapi.SavedItemPage](client.ListSavedItems(ctx, &p))
			}, "/api/workspace/saved-items", params, "data", cmdutil.CatalogMaxPageSize, "path")
			if err != nil {
				return savedError(err)
			}
			list := cmdutil.NewListResult(data, "data")
			return output.OutputList(list.Raw, list.Rows, []output.Column{{Header: "Type", Key: "type"}, {Header: "ID", Key: "id"}, {Header: "Title", Key: "title"}, {Header: "Details", Key: "subtitle"}, {Header: "Path", Key: "path"}}, list.Total, list.Page)
		},
	}
	cmd.Flags().StringVar(&kind, "type", "", "Filter by "+savedTypes)
	cmd.Flags().StringVar(&search, "search", "", "Match titles, codes or related names")
	cmdutil.AddCatalogPageFlags(cmd, &page, &limit)
	return cmd
}

var savedRoom = regexp.MustCompile("^[A-Z0-9]+(-[A-Z0-9]+)*$")

func savedID(kind openapi.SavedItemType, id string) (string, error) {
	if !kind.Valid() {
		return "", fmt.Errorf("type must be one of %s", savedTypes)
	}
	if id == "" || id != strings.TrimSpace(id) || id == "." || id == ".." || strings.IndexFunc(id, unicode.IsControl) >= 0 || strings.ContainsAny(id, "/\\?#") || cmdutil.UTF16Length(id) > 200 {
		return "", errors.New("expected one public record ID, without URL components")
	}
	switch kind {
	case openapi.SavedItemTypeSection, openapi.SavedItemTypeCourse, openapi.SavedItemTypeTeacher:
		if _, err := cmdutil.ParseCatalogID(string(kind), id); err != nil {
			return "", err
		}
		if strings.HasPrefix(id, "0") {
			return "", errors.New("expected a canonical numeric ID without leading zeros")
		}
	case openapi.SavedItemTypeRoom:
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
			kind := openapi.SavedItemType(args[0])
			id, err := savedID(kind, args[1])
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			var state *openapi.SavedItemState
			switch action {
			case "get":
				state, err = api.ReadTypedResponse[openapi.SavedItemState](client.GetSavedItem(cmd.Context(), openapi.GetSavedItemParamsType(kind), id))
			case "add":
				state, err = api.ReadTypedResponse[openapi.SavedItemState](client.SaveItem(cmd.Context(), openapi.SaveItemParamsType(kind), id))
			case "remove":
				state, err = api.ReadTypedResponse[openapi.SavedItemState](client.RemoveSavedItem(cmd.Context(), openapi.RemoveSavedItemParamsType(kind), id))
			default:
				return errors.New("unknown bookmark action")
			}
			if err != nil {
				return savedError(err)
			}
			if state.Id != id || openapi.SavedItemType(state.Type) != kind || action != "get" && state.Saved != (action == "add") {
				return errors.New("could not confirm bookmark state for the requested record. Check with saved-item get before retrying")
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
	if errors.As(err, &response) && response.StatusCode == http.StatusForbidden {
		return errors.New("bookmark access denied. Use life-ustc account login to review the requested permissions")
	}
	return api.SafeResponseError(err)
}

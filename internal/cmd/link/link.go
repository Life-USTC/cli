package link

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdCatalogLink() *cobra.Command {
	var query string
	cmd := &cobra.Command{
		Use:   "link",
		Short: "Browse and search public campus links",
		Long:  "Find campus websites by name, description, URL or pinyin. Copy a slug into 'life-ustc workspace link-pin pin <slug>' to pin a website.",
		Example: `  life-ustc catalog link
  life-ustc catalog link -q tushuguan --locale zh-cn
  life-ustc catalog link --query library --locale en-us --jq '.links[].url'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params := openapi.CatalogLinkListParams{Query: strings.TrimSpace(query)}
			if cmd.Flags().Changed("query") && params.Query == "" {
				return errors.New("--query requires a keyword, for example --query library")
			}
			locale, err := cmdutil.SelectedLocale[openapi.CatalogLinkListResponseSchemaLinksLocale](cmd)
			if err != nil {
				return err
			}
			if locale != nil {
				params.Locale = *locale
			}
			client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.CatalogLinkListResponseSchema](client.CatalogLinkList(cmd.Context(), params.Edit))
			if err != nil {
				return err
			}
			return printCatalogLinks(data)
		},
	}
	cmd.Flags().StringVarP(&query, "query", "q", "", "Match words in titles, descriptions, URLs or pinyin")
	cmdutil.AddLocaleFlag(cmd)
	return cmd
}

func printCatalogLinks(data any) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	list := cmdutil.NewListResult(data, "links")
	columns := []output.Column{
		{Header: "Title", Key: "title"},
		{Header: "Group", Key: "group"},
		{Header: "URL", Key: "url"},
		{Header: "Slug", Key: "slug"},
	}
	// Keep the table when it fits. Never shorten the URL or the slug used
	// by link-pin, even when stdout is redirected.
	groups := map[openapi.CatalogLinkListResponseSchemaLinksGroup]string{
		openapi.MostClicked: "Most clicked", openapi.LeastClicked: "Least clicked",
		openapi.Study: "Study", openapi.Life: "Life", openapi.Tech: "Technology",
		openapi.Classroom: "Classrooms", openapi.External: "External", openapi.Graduate: "Graduate",
	}
	rows := make([]map[string]any, len(list.Rows))
	for i, row := range list.Rows {
		rows[i] = make(map[string]any, len(columns))
		for _, col := range columns {
			rows[i][col.Key] = output.Literal(output.FormatCellPlain(row[col.Key]))
		}
		if group := groups[openapi.CatalogLinkListResponseSchemaLinksGroup(output.FormatCellPlain(row["group"]))]; group != "" {
			rows[i]["group"] = group
		}
	}
	return output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprintf("%s · %s", row["title"], row["group"]))
			fmt.Println(row["url"])
			fmt.Printf("Slug: %s\n", row["slug"])
		}
	})
}

func NewCmdWorkspaceLinkPin() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link-pin <command>",
		Short: "Manage pinned campus websites",
		Long:  "Find slugs with 'life-ustc catalog link'. When all slots are full, pinning another website replaces the oldest pin.",
		Example: `  life-ustc workspace link-pin list
  life-ustc workspace link-pin pin library
  life-ustc workspace link-pin unpin library`,
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newCmdListPins(), newCmdSetPin("pin", "Pin a website, replacing the oldest pin if full"), newCmdSetPin("unpin", "Remove a website from your pins"))
	return cmd
}

func newCmdListPins() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List pinned websites from oldest to newest",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			state, err := api.ReadTypedResponse[openapi.WorkspaceLinkPinResponseSchema](
				client.WorkspaceLinkPinList(cmd.Context()),
			)
			return showPins(state, err, "", "")
		},
	}
}

func newCmdSetPin(action, description string) *cobra.Command {
	return &cobra.Command{
		Use:     action + " <slug>",
		Short:   description,
		Example: "  life-ustc workspace link-pin " + action + " library",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug := strings.TrimSpace(args[0])
			if !validSlug(slug) {
				return errors.New("copy a complete slug from 'life-ustc catalog link'")
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			value := openapi.WorkspaceLinkPinRequestSchemaAction(action)
			// Older servers validate the redirect field even for a JSON response.
			returnTo := "/"
			state, err := api.ReadTypedResponse[openapi.WorkspaceLinkPinResponseSchema](
				client.WorkspaceLinkPinSetWithFormdataBody(
					cmd.Context(),
					openapi.WorkspaceLinkPinSetFormdataRequestBody{
						Action:   &value,
						Slug:     slug,
						ReturnTo: &returnTo,
					},
					func(_ context.Context, request *http.Request) error {
						request.Header.Set("Accept", "application/json")
						return nil
					},
				),
			)
			return showPins(state, err, action, slug)
		},
	}
}

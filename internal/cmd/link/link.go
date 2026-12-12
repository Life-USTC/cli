package link

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdCatalogLink() *cobra.Command {
	var query, locale string
	cmd := &cobra.Command{
		Use:   "link",
		Short: "Browse and search public campus links",
		Example: `  life-ustc catalog link
  life-ustc catalog link -q tushuguan --locale zh-cn
  life-ustc catalog link --query library --locale en-us --jq '.links[].url'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			params := openapi.CatalogLinkListParams{
				Query:  strings.TrimSpace(query),
				Locale: openapi.CatalogLinkListResponseSchemaLinksLocale(strings.ToLower(strings.TrimSpace(locale))),
			}
			if cmd.Flags().Changed("query") && params.Query == "" {
				return errors.New("--query requires a keyword, for example --query library")
			}
			if cmd.Flags().Changed("locale") && !params.Locale.Valid() {
				return errors.New("--locale must be zh-cn or en-us")
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.CatalogLinkListResponseSchema](client.CatalogLinkList(api.Ctx(), params.Edit))
			if err != nil {
				return err
			}
			list := cmdutil.NewListResult(data, "links")
			return output.OutputList(list.Raw, list.Rows, []output.Column{
				{Header: "Title", Key: "title"},
				{Header: "Group", Key: "group"},
				{Header: "URL", Key: "url"},
				{Header: "Slug", Key: "slug"},
			}, list.Total, list.Page)
		},
	}
	cmd.Flags().StringVarP(&query, "query", "q", "", "Match words in titles, descriptions, URLs or pinyin")
	cmd.Flags().StringVar(&locale, "locale", "", "Link language (zh-cn or en-us)")
	return cmd
}

func NewCmdWorkspaceLinkPin() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link-pin <command>",
		Short: "Manage personal campus link pins",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newCmdListPins(), newCmdSetPin("pin"), newCmdSetPin("unpin"))
	return cmd
}

func newCmdListPins() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List pinned campus link slugs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.WorkspaceLinkPinResponseSchema](
				client.WorkspaceLinkPinList(api.Ctx()),
			)
			if err != nil {
				return err
			}
			return output.OutputDetail(data, []output.FieldDef{
				{Key: "pinnedSlugs", Label: "Pinned links"},
				{Key: "maxPinnedLinks", Label: "Maximum pins"},
			}, "Link pins")
		},
	}
}

func newCmdSetPin(action string) *cobra.Command {
	return &cobra.Command{
		Use:   action + " <slug>",
		Short: action + " a campus link",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			value := openapi.WorkspaceLinkPinRequestSchemaAction(action)
			data, err := api.ParseResponse[openapi.WorkspaceLinkPinResponseSchema](
				client.WorkspaceLinkPinSetWithFormdataBody(
					api.Ctx(),
					openapi.WorkspaceLinkPinSetFormdataRequestBody{
						Action: &value,
						Slug:   args[0],
					},
					func(_ context.Context, request *http.Request) error {
						request.Header.Set("Accept", "application/json")
						return nil
					},
				),
			)
			if err != nil {
				return err
			}
			return output.JSON(data)
		},
	}
}

package publication

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

type listOpts struct {
	typeName string
	sources  []string
	query    string
	page     int
	pageSize int
}

// NewCmdPublication exposes public USTC news and notices.
func NewCmdPublication() *cobra.Command {
	cmd := newPublicationList("publication [command]", "publications")
	cmd.Short = "Browse public news and notices"
	cmd.Example = `  life-ustc catalog publication --type notice --limit 20
  life-ustc catalog publication --query "计院 讲座" --limit 5
  life-ustc catalog publication get <publication-id>`
	cmd.AddCommand(newPublicationList("list", "ls"), newCmdGet())
	return cmd
}

func newPublicationList(use, alias string) *cobra.Command {
	var opts listOpts
	cmd := &cobra.Command{
		Use:     use,
		Aliases: []string{alias},
		Short:   "List publications",
		Example: `  life-ustc catalog publication list --query "计院 讲座" --limit 5`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf(`use --query "计院 讲座" to search multiple words, or get <publication-id> to open a result`)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd, opts)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&opts.typeName, "type", "", "Publication type (news or notice)")
	flags.StringArrayVar(&opts.sources, "source", nil, "Source IDs, repeated or comma-separated (up to 20)")
	flags.StringVarP(&opts.query, "query", "q", "", "Search titles, summaries or a source URL. Quote up to six keywords to match them all")
	flags.IntVarP(&opts.page, "page", "p", 0, "Page number (1 to 100000)")
	flags.IntVarP(&opts.pageSize, "limit", "L", 0, "Items per page (1 to 50)")
	return cmd
}

func (opts listOpts) params(cmd *cobra.Command) (*openapi.GetApiPublicationsParams, error) {
	flags := cmd.Flags()
	params := &openapi.GetApiPublicationsParams{}
	if flags.Changed("type") {
		kind := openapi.GetApiPublicationsParamsType(strings.TrimSpace(opts.typeName))
		if !kind.Valid() {
			return nil, fmt.Errorf("--type must be news or notice")
		}
		params.Type = &kind
	}
	if flags.Changed("query") {
		query := strings.TrimSpace(opts.query)
		if query == "" {
			return nil, fmt.Errorf(`--query requires a keyword, for example --query "计院 讲座"`)
		}
		if cmdutil.UTF16Length(query) > 200 {
			return nil, fmt.Errorf("--query exceeds the 200 UTF-16 code unit limit")
		}
		params.Query = &query
	}
	if flags.Changed("source") {
		ids, err := publicationSources(opts.sources)
		if err != nil {
			return nil, err
		}
		params.Source = &ids
	}
	if flags.Changed("page") {
		if opts.page < 1 || opts.page > 100000 {
			return nil, fmt.Errorf("--page must be between 1 and 100000")
		}
		params.Page = &opts.page
	}
	if flags.Changed("limit") {
		if opts.pageSize < 1 || opts.pageSize > 50 {
			return nil, fmt.Errorf("--limit must be between 1 and 50")
		}
		params.PageSize = &opts.pageSize
	}
	return params, nil
}

var sourceID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func publicationSources(values []string) (string, error) {
	var ids []string
	seen := make(map[string]bool)
	for _, value := range values {
		hasSource := false
		for part := range strings.SplitSeq(value, ",") {
			id := strings.TrimSpace(part)
			if id == "" {
				continue
			}
			hasSource = true
			if !sourceID.MatchString(id) {
				return "", fmt.Errorf("invalid --source ID %q", id)
			}
			if !seen[id] {
				if len(ids) == 20 {
					return "", fmt.Errorf("--source accepts up to 20 distinct IDs")
				}
				ids = append(ids, id)
				seen[id] = true
			}
		}
		if !hasSource {
			return "", fmt.Errorf("--source requires a source ID")
		}
	}
	return strings.Join(ids, ","), nil
}

func runList(cmd *cobra.Command, opts listOpts) error {
	params, err := opts.params(cmd)
	if err != nil {
		return err
	}
	client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.PublicPublicationsResponseSchema](client.GetApiPublications(cmd.Context(), params))
	if err != nil {
		return err
	}
	list := cmdutil.NewListResult(data, "data")
	columns := []output.Column{
		{Header: "Title", Key: "revision.title"},
		{Header: "Type", Key: "publicationType"},
		{Header: "Published", Key: "revision.publishedAt"},
		{Header: "Source", Key: "source.name"},
		{Header: "ID", Key: "id"},
	}
	return output.OutputListWithFallback(list.Raw, list.Rows, columns, list.Total, list.Page, func() {
		for i, row := range list.Rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(output.FormatCellPlain(output.Resolve(row, "revision.title")))
			published := output.FormatCell(output.Resolve(row, "revision.publishedAt"))
			source := output.FormatCellPlain(output.Resolve(row, "source.name"))
			fmt.Printf("%s · %s · %s\n", published, output.FormatCellPlain(row["publicationType"]), source)
			fmt.Printf("ID %s\n", output.FormatCellPlain(row["id"]))
		}
	})
}

func newCmdGet() *cobra.Command {
	return &cobra.Command{
		Use:     "get <publication-id>",
		Aliases: []string{"show"},
		Short:   "View a publication",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := strings.TrimSpace(args[0])
			if id == "" || cmdutil.UTF16Length(id) > 128 {
				return fmt.Errorf("publication ID must be between 1 and 128 UTF-16 code units")
			}
			client, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			data, err := fetchGet(cmd.Context(), client, id)
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			m := cmdutil.AsMap(data)
			if err := output.OutputDetail(data, []output.FieldDef{
				{Key: "id", Label: "ID"},
				{Key: "publicationType", Label: "Type"},
				{Key: "revision.title", Label: "Title"},
				{Key: "revision.author", Label: "Author", SkipEmpty: true},
				{Key: "revision.category", Label: "Category", SkipEmpty: true},
				{Key: "revision.publishedAt", Label: "Published", SkipEmpty: true},
				{Key: "revision.updatedAtSource", Label: "Source updated", SkipEmpty: true},
				{Key: "revision.summary", Label: "Summary", SkipEmpty: true},
				{Key: "source.name", Label: "Source"},
				{Key: "source.organizationLevel", Label: "Organization"},
				{Key: "canonicalUrl", Label: "URL"},
				{Key: "revision.sourcePageUrl", Label: "Source page", SkipEmpty: true},
				{Key: "revision.bodyText", Label: "Body", SkipEmpty: true},
			}, "Publication"); err != nil {
				return err
			}
			if objects := cmdutil.RowsFromAny(cmdutil.AsMap(m["revision"])["objects"]); len(objects) > 0 {
				fmt.Println()
				output.Bold("  Objects")
				output.Table(objects, []output.Column{
					{Header: "Kind", Key: "kind"},
					{Header: "Type", Key: "contentType"},
					{Header: "Size", Key: "size"},
					{Header: "Status", Key: "status"},
					{Header: "URL", Key: "url"},
				})
			}
			return nil
		},
	}
}

func fetchGet(ctx context.Context, client *api.TypedClient, id string) (any, error) {
	return api.ParseResponse[openapi.PublicPublicationDetailSchema](client.GetApiPublicationsId(ctx, id))
}

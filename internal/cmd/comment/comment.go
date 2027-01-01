package comment

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

const commentsPath = "/api/community/comments"

func parseCommentID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\?#") || strings.IndexFunc(id, unicode.IsSpace) != -1 {
		return "", fmt.Errorf("provide one comment ID from 'community comment list'")
	}
	return id, nil
}

func listCommentColumns() []output.Column {
	return []output.Column{
		{Header: "ID", Key: "id"},
		{Header: "Parent ID", Key: "parentId"},
		{Header: "More replies cursor", Key: "repliesNextCursor"},
		{Header: "Body", Key: "body"},
		{Header: "Visibility", Key: "visibility"},
		{Header: "Created", Key: "createdAt"},
	}
}

func runCommentList(cmd *cobra.Command, target commentTarget, page, limit int) error {
	if err := target.resolve(cmd); err != nil {
		return err
	}
	if err := cmdutil.ValidatePaginate(cmd, limit); err != nil {
		return err
	}
	if !cmdutil.Paginating(cmd) && ((cmd.Flags().Changed("page") && page < 1) || (cmd.Flags().Changed("limit") && limit < 1) || limit > 100) {
		return fmt.Errorf("--page must be positive and --limit must be between 1 and 100")
	}
	params, err := youngutil.PageParams(page, limit)
	if err != nil {
		return err
	}
	client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
	if err != nil {
		return err
	}
	fetch := func(ctx context.Context, query url.Values) (any, error) {
		input := target.listParams()
		page, err := cmdutil.Int64PtrIfSet(query.Get("page"))
		if err != nil {
			return nil, err
		}
		size, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
		if err != nil {
			return nil, err
		}
		input.Page, input.PageSize = page, size
		return api.ParseResponse[openapi.CommentsListResponseSchema](client.ListComments(ctx, &input))
	}
	data, err := youngutil.FetchList(cmd, fetch, params, cmdutil.PageOptions{
		Path: commentsPath, Key: "data", IdentityKey: "id", PageSize: 100, MaxPage: 10000, Limit: limit,
	})
	if err != nil {
		return err
	}
	list := cmdutil.NewListResult(data, "data")
	return output.OutputList(list.Raw, flattenComments(list.Rows), listCommentColumns(), list.Total, list.Page)
}

func NewCmdComment() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "comment <command>",
		Short: "Read and write comments",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdView())
	cmd.AddCommand(newCmdReplies())
	cmd.AddCommand(newCmdCreate())
	cmd.AddCommand(newCmdUpdate())
	cmd.AddCommand(newCmdDelete())
	cmd.AddCommand(newCmdReact())
	return cmd
}

func newCmdList() *cobra.Command {
	var target commentTarget
	var page, limit int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List comments on a class, course, teacher, assignment or Young event",
		Example: "  life-ustc community comment list --target-type section --section-jw-id 178547 --limit 10",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCommentList(cmd, target, page, limit)
		},
	}
	target.addFlags(cmd)
	_ = cmd.MarkFlagRequired("target-type")
	cmd.Flags().IntVarP(&page, "page", "p", 0, "Page number (starts at 1)")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "Comments per page (1-100)")
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func newCmdView() *cobra.Command {
	return &cobra.Command{
		Use:     "get <comment-id>",
		Aliases: []string{"show"},
		Short:   "View a comment thread",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			commentID, err := parseCommentID(args[0])
			if err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.CommentThreadResponseSchema](c.GetComment(cmd.Context(), commentID))
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			m := cmdutil.AsMap(data)
			output.KVWithTitle([]output.KVPair{
				{Key: "Focus ID", Value: output.Resolve(m, "focusId")},
				{Key: "Hidden comments", Value: output.Resolve(m, "hiddenCount")},
			}, "Comment thread")
			thread, _ := m["thread"].([]any)
			output.Table(flattenComments(cmdutil.RowsFromAny(thread)), listCommentColumns())
			return nil
		},
	}
}

// Preserve nested reply identities in human-readable output; JSON stays untouched.
func flattenComments(roots []map[string]any) []map[string]any {
	var rows []map[string]any
	var visit func(map[string]any, string)
	visit = func(node map[string]any, parent string) {
		row := make(map[string]any, len(node))
		for key, value := range node {
			row[key] = value
		}
		if parent != "" {
			row["parentId"] = parent
		}
		if status, _ := node["status"].(string); status == "deleted" {
			row["body"] = "[deleted comment]"
		}
		rows = append(rows, row)
		children, _ := node["replies"].([]any)
		id, _ := node["id"].(string)
		for _, child := range cmdutil.RowsFromAny(children) {
			visit(child, id)
		}
	}
	for _, root := range roots {
		visit(root, "")
	}
	return rows
}

func newCmdReplies() *cobra.Command {
	var cursor string
	cmd := &cobra.Command{
		Use: "replies <comment-id>", Short: "Read a reply page (use --cursor for the next page)", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseCommentID(args[0])
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			params := openapi.GetApiCommunityCommentsIdRepliesParams{PageSize: cmdutil.Int64PtrIfPositive(20), Cursor: cmdutil.StringPtrIfSet(cursor)}
			data, err := api.ParseResponse[openapi.CommentRepliesResponseSchema](client.GetApiCommunityCommentsIdReplies(cmd.Context(), id, &params))
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			m := cmdutil.AsMap(data)
			thread, _ := m["thread"].([]any)
			output.Table(flattenComments(cmdutil.RowsFromAny(thread)), listCommentColumns())
			output.KVWithTitle([]output.KVPair{{Key: "Next cursor", Value: output.Resolve(m, "nextCursor")}}, "Replies")
			return nil
		},
	}
	cmd.Flags().StringVar(&cursor, "cursor", "", "Reply pagination cursor")
	return cmd
}

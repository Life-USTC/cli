package comment

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func validateBody(body string) error {
	switch n := cmdutil.TrimmedUTF16Length(body); {
	case n == 0:
		return fmt.Errorf("--body must contain comment text")
	case n > 8000:
		return fmt.Errorf("--body must be at most 8000 UTF-16 code units after trimming")
	}
	return nil
}

const publicVisibility = string(openapi.CommentCreateRequestSchemaVisibilityPublic)

var visibilities = []string{publicVisibility, string(openapi.CommentCreateRequestSchemaVisibilityLoggedInOnly)}

func addVisibilityFlag(cmd *cobra.Command, value *string, defaultValue string) {
	cmd.Flags().StringVar(value, "visibility", defaultValue, "Who can read it ("+strings.Join(visibilities, ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("visibility", cmdutil.CompleteChoices(visibilities))
}

func validateVisibility(value string) error {
	if !openapi.CommentCreateRequestSchemaVisibility(value).Valid() {
		return fmt.Errorf("--visibility must be %s", strings.Join(visibilities, " or "))
	}
	return nil
}

func newCmdCreate() *cobra.Command {
	var target commentTarget
	var body, visibility, parentID string
	var anonymous bool
	cmd := &cobra.Command{
		Use:     "create",
		Aliases: []string{"new"},
		Short:   "Post a comment or reply",
		Long:    "Post a comment on one target. Supply --parent-id to reply on the same target.",
		Example: "  life-ustc community comment create --target-type section --section-jw-id 178547 \\\n    --parent-id \"$comment_id\" --body \"Is there a reading list?\" --visibility logged_in_only",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCommentCreate(cmd, target, body, visibility, parentID, anonymous)
		},
	}
	target.addFlags(cmd)
	cmd.Flags().StringVarP(&body, "body", "b", "", "Comment text")
	addVisibilityFlag(cmd, &visibility, publicVisibility)
	cmd.Flags().BoolVar(&anonymous, "anonymous", false, "Post anonymously")
	cmd.Flags().StringVar(&parentID, "parent-id", "", "Reply to this comment ID")
	return cmd
}

func runCommentCreate(cmd *cobra.Command, target commentTarget, body, visibility, parentID string, anonymous bool) error {
	if err := validateVisibility(visibility); err != nil {
		return err
	}
	parentID = strings.TrimSpace(parentID)
	if cmd.Flags().Changed("parent-id") && parentID == "" {
		return fmt.Errorf("--parent-id must not be empty. Omit it to post a new comment")
	}
	if parentID != "" {
		if _, err := parseCommentID(parentID); err != nil {
			return fmt.Errorf("--parent-id: %w", err)
		}
	}
	if cmdutil.CanPrompt() {
		if err := target.prompt(cmd); err != nil {
			return err
		}
	}
	if err := target.resolve(cmd); err != nil {
		return err
	}
	if !cmd.Flags().Changed("body") && body == "" && cmdutil.CanPrompt() {
		var err error
		body, err = cmdutil.PromptText("Comment body")
		if err != nil {
			return err
		}
	}
	if err := validateBody(body); err != nil {
		return err
	}
	vis := openapi.CommentCreateRequestSchemaVisibility(visibility)
	request := openapi.CreateCommentJSONRequestBody{
		Body: body, Visibility: &vis, IsAnonymous: &anonymous, ParentId: cmdutil.StringPtrIfSet(parentID),
	}
	if err := target.applyTo(&request); err != nil {
		return err
	}
	client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	data, err := api.ParseResponse[openapi.IdResponseSchema](client.CreateComment(cmd.Context(), request))
	if err != nil {
		return err
	}
	id, _ := cmdutil.AsMap(data)["id"].(string)
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("comment response has no ID. Check your comments before retrying")
	}
	return cmdutil.WriteResult(data, "Comment created: "+id)
}

func promptCommentID() (string, error) {
	if !cmdutil.CanPrompt() {
		return "", fmt.Errorf("provide a comment ID from 'life-ustc community comment list'")
	}
	id, err := cmdutil.PromptText("Comment ID (from comment list)")
	if err != nil {
		return "", err
	}
	if id == "" {
		output.Warning("Cancelled.")
		return "", nil
	}
	return parseCommentID(id)
}

func newCmdUpdate() *cobra.Command {
	var body, visibility string
	cmd := &cobra.Command{
		Use:   "update [comment-id]",
		Short: "Edit a comment",
		Long:  "Edit your comment using its ID from 'community comment list'.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("visibility") {
				if err := validateVisibility(visibility); err != nil {
					return err
				}
			}
			var id string
			var err error
			if len(args) == 1 {
				id, err = parseCommentID(args[0])
			} else {
				id, err = promptCommentID()
			}
			if err != nil || id == "" {
				return err
			}
			if !cmd.Flags().Changed("body") && cmdutil.CanPrompt() {
				body, err = cmdutil.PromptText("New body")
				if err != nil {
					return err
				}
			}
			if err := validateBody(body); err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			request := openapi.UpdateCommentJSONRequestBody{Body: body}
			if visibility != "" {
				value := openapi.CommentUpdateRequestSchemaVisibility(visibility)
				request.Visibility = &value
			}
			data, err := api.ParseResponse[openapi.CommentUpdateResponseSchema](client.UpdateComment(cmd.Context(), id, request))
			if err != nil {
				return err
			}
			if output.Resolve(cmdutil.AsMap(data), "comment.id") != id {
				return fmt.Errorf("could not verify the updated comment ID. Check your comments before retrying")
			}
			return reportCommentMutation(data, "Comment updated.")
		},
	}
	cmd.Flags().StringVarP(&body, "body", "b", "", "New comment text")
	addVisibilityFlag(cmd, &visibility, "")
	return cmd
}

func newCmdDelete() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete [comment-id]...",
		Aliases: []string{"rm"},
		Short:   "Delete comment(s)",
		Long:    "Delete your comments by ID from 'community comment list'. Scripts must supply an ID and --yes.",
		Args:    cobra.MaximumNArgs(50),
		RunE: func(cmd *cobra.Command, args []string) error {
			var ids []string
			if len(args) > 0 {
				ids = make([]string, len(args))
				for i, arg := range args {
					id, err := parseCommentID(arg)
					if err != nil {
						return err
					}
					ids[i] = id
				}
			} else {
				id, err := promptCommentID()
				if err != nil || id == "" {
					return err
				}
				ids = []string{id}
			}

			if err := cmdutil.ValidateBatchIDs(ids, "comment", 50); err != nil {
				return err
			}
			confirmed, err := cmdutil.ConfirmDelete(commentBatchLabel(ids), yes)
			if err != nil || !confirmed {
				return err
			}
			return deleteComments(cmd, ids)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation (required for scripts)")
	return cmd
}

func commentBatchLabel(ids []string) string {
	if len(ids) == 1 {
		return "comment " + ids[0]
	}
	return fmt.Sprintf("%d comments", len(ids))
}

func deleteComments(cmd *cobra.Command, ids []string) error {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	body := openapi.DeleteApiCommentsBatchJSONRequestBody{Ids: ids}
	data, err := api.ParseResponse[openapi.CommentBatchDeleteResponseSchema](c.DeleteApiCommentsBatch(cmd.Context(), body))
	if err != nil {
		return err
	}
	return reportCommentBatchResults(data, ids)
}

func reportCommentBatchResults(data any, ids []string) error {
	action := cmdutil.BatchAction{IDField: "id", Success: "Deleted"}
	return action.Report(data, ids)
}

var reactionNames = []string{
	string(openapi.CommentReactionRequestSchemaTypeUpvote),
	string(openapi.CommentReactionRequestSchemaTypeDownvote),
	string(openapi.CommentReactionRequestSchemaTypeHeart),
	string(openapi.CommentReactionRequestSchemaTypeLaugh),
	string(openapi.CommentReactionRequestSchemaTypeHooray),
	string(openapi.CommentReactionRequestSchemaTypeConfused),
	string(openapi.CommentReactionRequestSchemaTypeRocket),
	string(openapi.CommentReactionRequestSchemaTypeEyes),
}

func newCmdReact() *cobra.Command {
	var reactionType string
	var remove bool
	reactions := strings.Join(reactionNames, ", ")
	cmd := &cobra.Command{
		Use:     "react <comment-id>",
		Short:   "Add or remove a reaction",
		Example: "  life-ustc community comment react <comment-id> --type heart",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			commentID, err := parseCommentID(args[0])
			if err != nil {
				return err
			}
			if !openapi.CommentReactionRequestSchemaType(reactionType).Valid() {
				return fmt.Errorf("--type must be one of %s", reactions)
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			if remove {
				params := &openapi.RemoveCommentReactionParams{
					Type: openapi.RemoveCommentReactionParamsType(reactionType),
				}
				data, err := api.ParseResponse[openapi.SuccessResponseSchema](c.RemoveCommentReaction(cmd.Context(), commentID, params))
				if err != nil {
					return err
				}
				return reportCommentMutation(data, "Reaction removed.")
			}
			body := openapi.AddCommentReactionJSONRequestBody{
				Type: openapi.CommentReactionRequestSchemaType(reactionType),
			}
			data, err := api.ParseResponse[openapi.SuccessResponseSchema](c.AddCommentReaction(cmd.Context(), commentID, body))
			if err != nil {
				return err
			}
			return reportCommentMutation(data, "Reaction added.")
		},
	}
	cmd.Flags().StringVar(&reactionType, "type", "", "Reaction name ("+reactions+")")
	_ = cmd.RegisterFlagCompletionFunc("type", cmdutil.CompleteChoices(reactionNames))
	_ = cmd.MarkFlagRequired("type")
	cmd.Flags().BoolVar(&remove, "remove", false, "Remove reaction")
	return cmd
}

func reportCommentMutation(data any, message string) error {
	if cmdutil.AsMap(data)["success"] != true {
		return fmt.Errorf("comment change was not confirmed. Check your comments before retrying")
	}
	return cmdutil.WriteResult(data, message)
}

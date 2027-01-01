package description

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

var targetTypeChoices = []string{
	cobra.CompletionWithDesc(string(openapi.GetDescriptionParamsTargetTypeSection), "Section descriptions"),
	cobra.CompletionWithDesc(string(openapi.GetDescriptionParamsTargetTypeCourse), "Course descriptions"),
	cobra.CompletionWithDesc(string(openapi.GetDescriptionParamsTargetTypeTeacher), "Teacher descriptions"),
	cobra.CompletionWithDesc(string(openapi.GetDescriptionParamsTargetTypeHomework), "Homework descriptions"),
}

type targetFlags struct {
	kind, id, homeworkID               string
	sectionJWID, courseJWID, teacherID cmdutil.CatalogID
}

func (t *targetFlags) bind(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&t.kind, "target-type", "", "Resource ("+strings.Join(cmdutil.CompletionValues(targetTypeChoices), ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("target-type", cmdutil.CompleteChoices(targetTypeChoices))
	flags.StringVar(&t.id, "target-id", "", "Internal resource ID")
	flags.Var(&t.sectionJWID, "section-jw-id", "Section JW ID from the catalog")
	flags.Var(&t.courseJWID, "course-jw-id", "Course JW ID from the catalog")
	flags.Var(&t.teacherID, "teacher-id", "Teacher ID")
	flags.StringVar(&t.homeworkID, "homework-id", "", "Homework ID")
	_ = cmd.MarkFlagRequired("target-type")
	ids := []string{"target-id", "section-jw-id", "course-jw-id", "teacher-id", "homework-id"}
	cmd.MarkFlagsOneRequired(ids...)
	cmd.MarkFlagsMutuallyExclusive(ids...)
}

func (t *targetFlags) validate() error {
	t.kind = strings.TrimSpace(t.kind)
	t.id = strings.TrimSpace(t.id)
	t.homeworkID = strings.TrimSpace(t.homeworkID)
	if !openapi.GetDescriptionParamsTargetType(t.kind).Valid() {
		return fmt.Errorf("--target-type must be section, course, teacher or homework")
	}
	// Cobra has verified that exactly one identifier was supplied. Internal
	// homework IDs are opaque. The other resource IDs are positive integers.
	if t.id != "" {
		if t.kind != "homework" {
			_, err := cmdutil.ParseCatalogID("--target-id", t.id)
			return err
		}
		return nil
	}
	switch t.kind {
	case "section":
		if t.sectionJWID == 0 {
			return fmt.Errorf("section requires --section-jw-id or --target-id")
		}
	case "course":
		if t.courseJWID == 0 {
			return fmt.Errorf("course requires --course-jw-id or --target-id")
		}
	case "teacher":
		if t.teacherID == 0 {
			return fmt.Errorf("teacher requires --teacher-id or --target-id")
		}
	case "homework":
		if t.homeworkID == "" {
			return fmt.Errorf("homework requires a nonempty --homework-id or --target-id")
		}
	}
	return nil
}

func NewCmdDescription() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "description <command>",
		Short: "View and edit shared resource descriptions",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newCmdGet(), newCmdSet())
	return cmd
}

func newCmdGet() *cobra.Command {
	var target targetFlags
	cmd := &cobra.Command{
		Use:     "get",
		Aliases: []string{"show"},
		Short:   "Read a description and its revision history",
		Long:    "Read a shared description and its history. Choose --target-type and one matching ID.",
		Example: "  life-ustc community description get --target-type course --course-jw-id 139530",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := target.validate(); err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			params := openapi.GetDescriptionParams{
				TargetType:  openapi.GetDescriptionParamsTargetType(target.kind),
				TargetId:    cmdutil.StringPtrIfSet(target.id),
				SectionJwId: target.sectionJWID.Optional(),
				CourseJwId:  target.courseJWID.Optional(),
				TeacherId:   target.teacherID.Optional(),
				HomeworkId:  cmdutil.StringPtrIfSet(target.homeworkID),
			}
			data, err := api.ParseResponse[openapi.DescriptionsResponseSchema](client.GetDescription(cmd.Context(), &params))
			if err != nil {
				return err
			}
			return renderDescription(data)
		},
	}
	target.bind(cmd)
	return cmd
}

func renderDescription(data any) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	m := cmdutil.AsMap(data)
	content, _ := cmdutil.AsMap(m["description"])["content"].(string)
	if content != "" {
		fmt.Println()
		fmt.Println(content)
	} else {
		output.Dim("  No description.")
	}

	if history, ok := m["history"].([]any); ok && len(history) > 0 {
		fmt.Println()
		output.Bold("  History")
		output.Table(cmdutil.RowsFromAny(history), []output.Column{
			{Header: "ID", Key: "id"},
			{Header: "Updated", Key: "createdAt"},
			{Header: "By", Key: "editor.name"},
		})
	}
	return nil
}

func (t targetFlags) request(content string) (openapi.UpsertDescriptionJSONRequestBody, error) {
	body := openapi.UpsertDescriptionJSONRequestBody{
		TargetType: openapi.DescriptionUpsertRequestSchemaTargetType(t.kind),
		Content:    content,
	}
	// The numeric variant of the generated union is float32. Its string
	// variant preserves every digit, including IDs above 2^24.
	var err error
	switch {
	case t.sectionJWID != 0:
		body.SectionJwId = new(openapi.DescriptionUpsertRequestSchema_SectionJwId)
		err = body.SectionJwId.FromDescriptionUpsertRequestSchemaSectionJwId0(t.sectionJWID.String())
	case t.courseJWID != 0:
		body.CourseJwId = new(openapi.DescriptionUpsertRequestSchema_CourseJwId)
		err = body.CourseJwId.FromDescriptionUpsertRequestSchemaCourseJwId0(t.courseJWID.String())
	case t.teacherID != 0:
		body.TeacherId = new(openapi.DescriptionUpsertRequestSchema_TeacherId)
		err = body.TeacherId.FromDescriptionUpsertRequestSchemaTeacherId0(t.teacherID.String())
	case t.homeworkID != "":
		body.HomeworkId = &t.homeworkID
	default:
		body.TargetId = new(openapi.DescriptionUpsertRequestSchema_TargetId)
		err = body.TargetId.FromDescriptionUpsertRequestSchemaTargetId0(t.id)
	}
	return body, err
}

func newCmdSet() *cobra.Command {
	var target targetFlags
	var content string
	cmd := &cobra.Command{
		Use:     "set",
		Short:   "Create or replace a shared description",
		Long:    "Publish Markdown on one resource. Choose --target-type and one matching ID.\nThe server trims outer whitespace. Empty text clears the description.",
		Example: "  life-ustc community description set --target-type section --section-jw-id \"$section_jw_id\" \\\n    --content \"${markdown:?Enter the new description}\" --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := target.validate(); err != nil {
				return err
			}
			if cmdutil.UTF16Length(content) > 4000 {
				return fmt.Errorf("--content must be at most 4000 UTF-16 code units, including whitespace")
			}
			body, err := target.request(content)
			if err != nil {
				return err
			}
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			saved, err := api.ReadTypedResponse[openapi.DescriptionUpsertResponseSchema](client.UpsertDescription(cmd.Context(), body))
			const check = "Check the description history before retrying"
			if err != nil {
				return fmt.Errorf("could not confirm the edit (%w). %s", err, check)
			}
			if strings.TrimSpace(saved.Id) == "" {
				return fmt.Errorf("missing description ID. %s", check)
			}
			message := "Description created."
			if saved.Updated {
				message = "Description updated."
			}
			return cmdutil.WriteResult(saved, message)
		},
	}
	target.bind(cmd)
	cmd.Flags().StringVarP(&content, "content", "c", "", "Markdown (up to 4000 UTF-16 code units)")
	_ = cmd.MarkFlagRequired("content")
	return cmd
}

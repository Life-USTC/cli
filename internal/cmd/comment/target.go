package comment

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

var targetTypeChoices = []string{
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeSection), "Section comments"),
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeCourse), "Course comments"),
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeTeacher), "Teacher comments"),
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeSectionTeacher), "Section-teacher comments"),
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeHomework), "Homework comments"),
	cobra.CompletionWithDesc(string(openapi.CommentCreateRequestSchemaTargetTypeYoungEvent), "Young event comments"),
}

var targetTypes = cmdutil.CompletionValues(targetTypeChoices)

type commentTarget struct {
	targetType, targetID, youngID string
	sectionID, teacherID          cmdutil.CatalogID
	sectionJWID, courseJWID       cmdutil.CatalogID
}

func (t *commentTarget) addFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&t.targetType, "target-type", "", "Comment target ("+strings.Join(targetTypes, ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("target-type", cmdutil.CompleteChoices(targetTypeChoices))
	f.StringVar(&t.targetID, "target-id", "", "Internal target ID, homework ID, or Young event ID")
	f.StringVar(&t.youngID, "young-id", "", "Young event ID")
	f.Var(&t.sectionJWID, "section-jw-id", "Public section JW ID for section or section-teacher")
	f.Var(&t.courseJWID, "course-jw-id", "Public course JW ID for course")
	f.Var(&t.sectionID, "section-id", "Internal section ID for section-teacher")
	f.Var(&t.teacherID, "teacher-id", "Teacher ID for teacher or section-teacher")
}

func (t *commentTarget) prompt(cmd *cobra.Command) error {
	var err error
	if t.targetType == "" && !cmd.Flags().Changed("target-type") {
		t.targetType, err = cmdutil.PromptSelect("Target type", targetTypes)
		if err != nil {
			return err
		}
		if t.targetType == "" {
			return cmdutil.ErrPromptCancelled
		}
	}
	if cmd.Flags().Changed("target-id") || cmd.Flags().Changed("young-id") {
		return nil
	}
	switch t.targetType {
	case "section-teacher":
		if t.sectionID == 0 && t.sectionJWID == 0 {
			if err := promptCatalogID("Internal section ID", &t.sectionID); err != nil {
				return err
			}
		}
		if t.teacherID == 0 {
			return promptCatalogID("Teacher ID", &t.teacherID)
		}
	case "young-event":
		t.youngID, err = cmdutil.PromptText("Young event ID")
	case "homework":
		t.targetID, err = cmdutil.PromptText("Homework ID")
	case "teacher", "course", "section":
		if t.sectionJWID == 0 && t.courseJWID == 0 && t.teacherID == 0 {
			t.targetID, err = cmdutil.PromptText("Internal " + t.targetType + " ID")
		}
	}
	return err
}

func promptCatalogID(label string, id *cmdutil.CatalogID) error {
	value, err := cmdutil.PromptText(label)
	if err != nil {
		return err
	}
	return id.Set(value)
}

// The API accepts several identifiers with different precedence. Resolve one
// reference locally so listing and posting always address the same target.
func (t *commentTarget) resolve(cmd *cobra.Command) error {
	t.targetType = strings.TrimSpace(t.targetType)
	t.targetID = strings.TrimSpace(t.targetID)
	t.youngID = strings.TrimSpace(t.youngID)
	if !openapi.CommentCreateRequestSchemaTargetType(t.targetType).Valid() {
		return fmt.Errorf("--target-type must be one of %s", strings.Join(targetTypes, ", "))
	}
	if t.targetID == "" && cmd.Flags().Changed("target-id") {
		return fmt.Errorf("--target-id must not be empty")
	}
	if t.youngID == "" && cmd.Flags().Changed("young-id") {
		return fmt.Errorf("--young-id must not be empty")
	}
	if t.youngID != "" && t.targetType != "young-event" {
		return fmt.Errorf("--young-id requires --target-type young-event")
	}
	if t.sectionID != 0 && t.targetType != "section-teacher" {
		return fmt.Errorf("--section-id requires --target-type section-teacher")
	}
	if t.teacherID != 0 && t.targetType != "teacher" && t.targetType != "section-teacher" {
		return fmt.Errorf("--teacher-id requires --target-type teacher or section-teacher")
	}
	if t.sectionJWID != 0 && t.targetType != "section" && t.targetType != "section-teacher" {
		return fmt.Errorf("--section-jw-id requires --target-type section or section-teacher")
	}
	if t.courseJWID != 0 && t.targetType != "course" {
		return fmt.Errorf("--course-jw-id requires --target-type course")
	}

	if t.targetType == "young-event" {
		if t.youngID == "" {
			t.youngID = t.targetID
		}
		if t.youngID == "" {
			return fmt.Errorf("young-event requires --young-id")
		}
		if t.targetID != "" && t.targetID != t.youngID {
			return fmt.Errorf("--target-id and --young-id refer to different events")
		}
		t.targetID = ""
		return nil
	}
	if t.targetID != "" {
		if t.sectionJWID != 0 || t.courseJWID != 0 || t.sectionID != 0 || t.teacherID != 0 {
			return fmt.Errorf("use --target-id alone or specify the target with its named ID flags")
		}
		if t.targetType != "homework" {
			_, err := cmdutil.ParseCatalogID("--target-id", t.targetID)
			return err
		}
		return nil
	}
	switch t.targetType {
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
	case "section-teacher":
		if t.sectionID != 0 && t.sectionJWID != 0 {
			return fmt.Errorf("provide either --section-id or --section-jw-id")
		}
		if t.teacherID == 0 || (t.sectionID == 0 && t.sectionJWID == 0) {
			return fmt.Errorf("section-teacher requires --teacher-id and exactly one of --section-id or --section-jw-id, or a single --target-id")
		}
	case "homework":
		return fmt.Errorf("homework requires --target-id")
	}
	return nil
}

func (t commentTarget) listParams() openapi.ListCommentsParams {
	return openapi.ListCommentsParams{
		TargetType:  openapi.ListCommentsParamsTargetType(t.targetType),
		TargetId:    cmdutil.StringPtrIfSet(t.targetID),
		YoungId:     cmdutil.StringPtrIfSet(t.youngID),
		SectionId:   t.sectionID.Optional(),
		TeacherId:   t.teacherID.Optional(),
		SectionJwId: t.sectionJWID.Optional(),
		CourseJwId:  t.courseJWID.Optional(),
	}
}

func (t commentTarget) applyTo(body *openapi.CreateCommentJSONRequestBody) error {
	body.TargetType = openapi.CommentCreateRequestSchemaTargetType(t.targetType)
	body.YoungId = cmdutil.StringPtrIfSet(t.youngID)
	if t.targetID != "" {
		body.TargetId = new(openapi.CommentCreateRequestSchema_TargetId)
		if err := body.TargetId.FromCommentCreateRequestSchemaTargetId0(t.targetID); err != nil {
			return err
		}
	}
	if t.sectionID != 0 {
		body.SectionId = new(openapi.CommentCreateRequestSchema_SectionId)
		if err := body.SectionId.FromCommentCreateRequestSchemaSectionId0(t.sectionID.String()); err != nil {
			return err
		}
	}
	if t.teacherID != 0 {
		body.TeacherId = new(openapi.CommentCreateRequestSchema_TeacherId)
		if err := body.TeacherId.FromCommentCreateRequestSchemaTeacherId0(t.teacherID.String()); err != nil {
			return err
		}
	}
	if t.sectionJWID != 0 {
		body.SectionJwId = new(openapi.CommentCreateRequestSchema_SectionJwId)
		return body.SectionJwId.FromCommentCreateRequestSchemaSectionJwId0(int64(t.sectionJWID))
	}
	if t.courseJWID != 0 {
		body.CourseJwId = new(openapi.CommentCreateRequestSchema_CourseJwId)
		return body.CourseJwId.FromCommentCreateRequestSchemaCourseJwId0(int64(t.courseJWID))
	}
	return nil
}

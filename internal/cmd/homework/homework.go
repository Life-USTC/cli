package homework

import (
	"fmt"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

// NewCmdSectionHomework returns homework commands scoped to a section.
// list and create take section-id as a positional argument.
func NewCmdSectionHomework() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "homework <command>",
		Short: "Manage section homeworks",
		Long:  "List, create, update, and delete homeworks for a course section.",
		Example: `  # List homeworks for a section
  life-ustc community section-homework list <section-id>

  # Create a homework
  life-ustc community section-homework create <section-id> --title "Problem Set 1"

  # Delete a homework (omit ID to pick interactively)
  life-ustc community section-homework delete
  life-ustc community section-homework delete <homework-id>`,
	}
	cmd.AddCommand(newCmdSectionList())
	cmd.AddCommand(newCmdSectionCreate())
	cmd.AddCommand(newCmdUpdate())
	cmd.AddCommand(newCmdDelete())
	return cmd
}

func newCmdSectionList() *cobra.Command {
	var (
		includeDeleted bool
		page, limit    int
	)
	cmd := &cobra.Command{
		Use:     "list <section-id>",
		Aliases: []string{"ls"},
		Short:   "List homeworks for a section",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sectionID, err := cmdutil.ParseCatalogID("section ID", args[0])
			if err != nil {
				return err
			}
			if err := cmdutil.ValidateClientPage(page, limit); err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			inclDel := openapi.CommunitySectionHomeworkListParamsIncludeDeleted(
				"false",
			)
			if includeDeleted {
				inclDel =
					openapi.CommunitySectionHomeworkListParamsIncludeDeletedTrue
			}
			data, err := fetchAllHomeworks(cmd.Context(), c, &sectionID, &inclDel)
			if err != nil {
				return err
			}
			list, err := cmdutil.NewListResult(data, "data").FinalizeClientSide(page, limit)
			if err != nil {
				return err
			}
			if !output.IsJSON() {
				for _, row := range list.Rows {
					raw, _ := row["submissionDueAt"].(string)
					if due, ok := timeutil.ParseAPI(raw); ok {
						row["_due"] = timeutil.FormatDeadline(due)
					}
				}
			}
			return output.OutputList(list.Raw, list.Rows, []output.Column{
				{Header: "Title", Key: "title"},
				{Header: "Due (Shanghai)", Key: "_due"},
				{Header: "Major", Key: "isMajor"},
				{Header: "Action ID", Key: "id"},
			}, list.Total, list.Page)
		},
	}
	cmd.Flags().BoolVar(&includeDeleted, "include-deleted", false, "Include deleted")
	cmdutil.AddListFlags(cmd, &page, &limit)
	return cmd
}

func newCmdSectionCreate() *cobra.Command {
	var fields homeworkFields
	cmd := &cobra.Command{
		Use:     "create [section-id]",
		Aliases: []string{"new"},
		Short:   "Create a homework for a section",
		Long:    "Choose a subscribed section by row number or listed ID. For any other section, pass its internal ID as an argument.",
		Example: "  life-ustc community section-homework create 91 --title \"Reading assignment\"",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := fields.validate(cmd); err != nil {
				return err
			}
			sectionID := ""
			if len(args) == 1 {
				sectionID = args[0]
			} else {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("section id is required in non-interactive mode")
				}
				var err error
				sectionID, err = promptSubscribedSectionID(cmd)
				if err != nil {
					return err
				}
				if sectionID == "" {
					return nil
				}
			}
			sectionID = strings.TrimSpace(sectionID)
			if _, err := cmdutil.ParseCatalogID("section ID", sectionID); err != nil {
				return err
			}
			if fields.title == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("--title is required in non-interactive mode")
				}
				output.Panel("New homework", "Add homework to section "+sectionID+".", "Optional details can be left blank.")
				var err error
				fields.title, err = cmdutil.PromptText("Homework title")
				if err != nil {
					return err
				}
				if !cmd.Flags().Changed("description") {
					fields.description, err = cmdutil.PromptText("Description (optional)")
					if err != nil {
						return err
					}
				}
				if fields.submissionDue == "" {
					fields.submissionDue, err = cmdutil.PromptText("Submission due (optional, YYYY-MM-DD or RFC3339)")
					if err != nil {
						return err
					}
				}
				if err := fields.validate(cmd); err != nil {
					return err
				}
			}
			if fields.title == "" {
				return fmt.Errorf("--title cannot be blank")
			}
			sectionIDValue := openapi.HomeworkCreateRequestSchema_0_SectionId{}
			if err := sectionIDValue.FromHomeworkCreateRequestSchema0SectionId0(sectionID); err != nil {
				return err
			}
			schemaBody := openapi.HomeworkCreateRequestSchema0{
				SectionId: sectionIDValue,
				Title:     fields.title,
			}
			if fields.description != "" {
				schemaBody.Description = &fields.description
			}
			if fields.publishedAt != "" {
				publishedAtUnion := openapi.HomeworkCreateRequestSchema_0_PublishedAt{}
				if err := publishedAtUnion.FromHomeworkCreateRequestSchema0PublishedAt0(fields.publishedAt); err != nil {
					return err
				}
				schemaBody.PublishedAt = &publishedAtUnion
			}
			if fields.submissionStart != "" {
				submissionStartUnion := openapi.HomeworkCreateRequestSchema_0_SubmissionStartAt{}
				if err := submissionStartUnion.FromHomeworkCreateRequestSchema0SubmissionStartAt0(fields.submissionStart); err != nil {
					return err
				}
				schemaBody.SubmissionStartAt = &submissionStartUnion
			}
			if fields.submissionDue != "" {
				submissionDueUnion := openapi.HomeworkCreateRequestSchema_0_SubmissionDueAt{}
				if err := submissionDueUnion.FromHomeworkCreateRequestSchema0SubmissionDueAt0(fields.submissionDue); err != nil {
					return err
				}
				schemaBody.SubmissionDueAt = &submissionDueUnion
			}
			if fields.major {
				schemaBody.IsMajor = &fields.major
			}
			if fields.requiresTeam {
				schemaBody.RequiresTeam = &fields.requiresTeam
			}
			body := openapi.CommunitySectionHomeworkCreateJSONRequestBody{}
			if err := body.FromHomeworkCreateRequestSchema0(schemaBody); err != nil {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.HomeworkCreateResponseSchema](
				c.CommunitySectionHomeworkCreate(cmd.Context(), body),
			)
			if err != nil {
				return err
			}
			homework := cmdutil.AsMap(cmdutil.AsMap(data)["homework"])
			id, _ := homework["id"].(string)
			if strings.TrimSpace(id) == "" {
				return unconfirmedHomework()
			}
			return cmdutil.WriteResult(data, fmt.Sprintf("Created homework %s: %s", id, fields.title))
		},
	}
	fields.addFlags(cmd)
	return cmd
}

func promptSubscribedSectionID(cmd *cobra.Command) (string, error) {
	sections, err := loadSubscribedSections(cmd)
	if err != nil {
		return "", err
	}
	if len(sections) == 0 {
		output.Panel("Select section", "No subscribed sections were found.", "Enter a section ID manually.")
		id, err := cmdutil.PromptText("Section ID")
		if err == nil && id == "" {
			return "", cmdutil.ErrPromptCancelled
		}
		return id, err
	}

	section, err := cmdutil.PromptPick(sections, []output.Column{
		{Header: "Course", Key: "course.namePrimary"},
		{Header: "Section", Key: "code"},
		{Header: "Semester", Key: "semester.nameCn"},
		{Header: "ID", Key: "id"},
	}, "id", "Choose a subscribed section")
	if err != nil || section == nil {
		return "", err
	}
	return fmt.Sprint(section["id"]), nil
}

func loadSubscribedSections(cmd *cobra.Command) ([]map[string]any, error) {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return nil, err
	}
	data, err := api.ParseResponse[openapi.CurrentCalendarSubscriptionResponseSchema](c.GetCurrentCalendarSubscription(cmd.Context()))
	if err == nil {
		m := cmdutil.AsMap(data)
		sub, _ := m["subscription"].(map[string]any)
		if sections, ok := sub["sections"].([]any); ok {
			rows := cmdutil.RowsFromAny(sections)
			if len(rows) > 0 {
				return rows, nil
			}
		}
	}

	data, err = fetchAllHomeworks(cmd.Context(), c, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("could not load subscribed sections: %w", err)
	}
	rows := cmdutil.NewListResult(data, "data").Rows
	seen := map[string]bool{}
	sections := make([]map[string]any, 0)
	for _, row := range rows {
		section, _ := row["section"].(map[string]any)
		if section == nil {
			continue
		}
		id := fmt.Sprint(output.Resolve(section, "id"))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		sections = append(sections, section)
	}
	return sections, nil
}

type myHomeworkListOpts struct {
	sectionID cmdutil.CatalogID
	done      bool
	pending   bool
	deadlines cmdutil.DeadlineRange
	page      int
	limit     int
}

// NewCmdMyHomework returns personal homework commands (list + complete).
func NewCmdMyHomework() *cobra.Command {
	var opts myHomeworkListOpts
	cmd := &cobra.Command{
		Use:   "homework [command]",
		Short: "View and manage your homeworks",
		Long:  "List your assigned homeworks and mark them as complete.\nWhen no --section-id is given, aggregates homework from all your subscribed sections.",
		Example: `  # List all your homeworks (from subscribed sections)
  life-ustc workspace homework

  # Show only pending homeworks
  life-ustc workspace homework --pending

  # Filter to a specific section
  life-ustc workspace homework list --section-id <id>

  # Mark a homework as done (omit ID to pick interactively)
  life-ustc workspace homework complete
  life-ustc workspace homework complete <homework-id>`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMyHomeworkList(cmd, opts)
		},
	}
	addMyHomeworkListFlags(cmd, &opts)
	cmd.AddCommand(newCmdMyList())
	cmd.AddCommand(newCmdCompletion(true))
	cmd.AddCommand(newCmdCompletion(false))
	return cmd
}

func newCmdMyList() *cobra.Command {
	var opts myHomeworkListOpts
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your homeworks",
		Args:    cobra.NoArgs,
		Example: `  life-ustc workspace homework list
  life-ustc workspace homework list --section-id <id>
  life-ustc workspace homework list --pending
  life-ustc workspace homework list --before 2025-06-01`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMyHomeworkList(cmd, opts)
		},
	}
	addMyHomeworkListFlags(cmd, &opts)
	return cmd
}

func addMyHomeworkListFlags(cmd *cobra.Command, opts *myHomeworkListOpts) {
	cmd.Flags().Var(&opts.sectionID, "section-id", "Section ID")
	cmd.Flags().BoolVar(&opts.done, "done", false, "Show only completed homeworks")
	cmd.Flags().BoolVar(&opts.pending, "pending", false, "Show only pending homeworks")
	cmdutil.AddDeadlineFlags(cmd)
	cmdutil.AddListFlags(cmd, &opts.page, &opts.limit)
}

func runMyHomeworkList(cmd *cobra.Command, opts myHomeworkListOpts) error {
	if err := cmdutil.ValidateClientPage(opts.page, opts.limit); err != nil {
		return err
	}
	if opts.done && opts.pending {
		return fmt.Errorf("--done and --pending cannot be used together")
	}
	deadlines, err := cmdutil.ReadDeadlineRange(cmd)
	if err != nil {
		return err
	}
	opts.deadlines = deadlines
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}

	data, err := fetchAllHomeworks(cmd.Context(), c, opts.sectionID.Optional(), nil)
	if err != nil {
		return err
	}

	list := cmdutil.NewListResult(data, "data")
	rows := filterHomeworkRows(list.Rows, opts)
	list, err = list.WithRows(rows, len(rows), 0).FinalizeClientSide(opts.page, opts.limit)
	if err != nil {
		return err
	}
	data = list.Raw
	rows = list.Rows

	if output.IsJSON() {
		return output.JSON(data)
	}

	annotateHomeworkRows(rows)

	if len(rows) == 0 {
		output.Dim("  No homeworks found.")
		if opts.done || opts.pending || opts.deadlines.Before != nil || opts.deadlines.After != nil {
			output.Hint("try adjusting your filters, or run without filters to see all items")
		}
		return nil
	}

	output.Dim(fmt.Sprintf("  %d homework(s)", len(rows)))
	output.Table(rows, []output.Column{
		{Header: "Done", Key: "_done"},
		{Header: "Course", Key: "section.course.namePrimary"},
		{Header: "Title", Key: "title"},
		{Header: "Due (Shanghai)", Key: "_due"},
		{Header: "Left", Key: "_timeLeft"},
		{Header: "ID", Key: "id"},
	})
	return nil
}

func annotateHomeworkRows(rows []map[string]any) {
	for _, row := range rows {
		completed := homeworkCompleted(row)

		dueStr, _ := row["submissionDueAt"].(string)
		due, hasDue := timeutil.ParseAPI(dueStr)

		dueFmt := color.New(color.Faint).Sprint("-")
		timeLeft := color.New(color.Faint).Sprint("-")
		if hasDue {
			dueFmt = timeutil.FormatDeadline(due)
		}
		if !homeworkCompletionRequired(row) {
			row["_done"] = "无需完成"
			row["_due"] = dueFmt
			row["_timeLeft"] = color.New(color.Faint).Sprint("-")
			continue
		}

		doneStr := color.New(color.Faint).Sprint("✗")
		if completed {
			doneStr = color.GreenString("✓")
			if hasDue {
				dueFmt = color.New(color.Faint).Sprint(dueFmt)
			}
		} else if hasDue {
			remaining := time.Until(due)
			rel := output.FormatRelativeTime(dueStr)
			switch {
			case remaining < 0:
				doneStr = color.RedString("✗")
				dueFmt = color.RedString(dueFmt)
				timeLeft = color.RedString(rel)
			case remaining < 24*time.Hour:
				doneStr = color.YellowString("✗")
				dueFmt = color.YellowString(dueFmt)
				timeLeft = color.YellowString(rel)
			default:
				timeLeft = rel
			}
		}

		row["_done"] = doneStr
		row["_due"] = dueFmt
		row["_timeLeft"] = timeLeft
	}
}

func homeworkCompleted(row map[string]any) bool {
	if v, ok := row["isCompleted"].(bool); ok {
		return v
	}
	completed := row["completion"] != nil
	row["isCompleted"] = completed
	return completed
}

func homeworkCompletionRequired(row map[string]any) bool {
	v, ok := row["completionRequired"].(bool)
	return !ok || v
}

func homeworkPending(row map[string]any) bool {
	if homeworkCompleted(row) {
		return false
	}
	if homeworkCompletionRequired(row) {
		return true
	}

	dueRaw, _ := row["submissionDueAt"].(string)
	if dueRaw == "" {
		return true
	}
	due, ok := timeutil.ParseAPI(dueRaw)
	return !ok || due.After(time.Now())
}

func filterHomeworkRows(rows []map[string]any, opts myHomeworkListOpts) []map[string]any {
	beforeTime, afterTime := opts.deadlines.Before, opts.deadlines.After
	if !opts.done && !opts.pending && beforeTime == nil && afterTime == nil {
		return rows
	}

	filtered := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		completed := homeworkCompleted(row)
		if opts.done && !completed {
			continue
		}
		if opts.pending && !homeworkPending(row) {
			continue
		}
		if beforeTime != nil || afterTime != nil {
			dueRaw, _ := row["submissionDueAt"].(string)
			if dueRaw == "" {
				continue
			}
			due, ok := timeutil.ParseAPI(dueRaw)
			if !ok {
				continue
			}
			if beforeTime != nil && !due.Before(*beforeTime) {
				continue
			}
			if afterTime != nil && due.Before(*afterTime) {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	return filtered
}

// homeworkPickColumns returns the columns shown when picking a homework interactively.
func homeworkPickColumns() []output.Column {
	return []output.Column{
		{Header: "Title", Key: "title"},
		{Header: "Done", Key: "_done"},
		{Header: "Course", Key: "section.course.namePrimary"},
		{Header: "Due (Shanghai)", Key: "_due"},
		{Header: "ID", Key: "id"},
	}
}

// fetchHomeworkPickList loads a filtered homework list for interactive picking.
func fetchHomeworkPickList(cmd *cobra.Command, opts myHomeworkListOpts) ([]map[string]any, error) {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return nil, err
	}
	data, err := fetchAllHomeworks(cmd.Context(), c, nil, nil)
	if err != nil {
		return nil, err
	}
	list := cmdutil.NewListResult(data, "data")
	rows := filterHomeworkRows(list.Rows, opts)
	list, err = list.WithRows(rows, len(rows), 0).FinalizeClientSide(0, opts.limit)
	if err != nil {
		return nil, err
	}
	annotateHomeworkRows(list.Rows)
	return list.Rows, nil
}

// promptHomeworkPick lets the user pick a homework from a filtered list.
func promptHomeworkPick(cmd *cobra.Command, opts myHomeworkListOpts, prompt string) (map[string]any, error) {
	rows, err := fetchHomeworkPickList(cmd, opts)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if opts.done {
			output.Dim("  No completed homeworks found.")
		} else if opts.pending {
			output.Dim("  No pending homeworks found.")
		} else {
			output.Dim("  No homeworks found.")
		}
		return nil, nil
	}
	return cmdutil.PromptPick(rows, homeworkPickColumns(), "id", prompt)
}

// homeworkTitleFromRow returns a short summary for success messages.
func homeworkTitleFromRow(row map[string]any) string {
	title, _ := row["title"].(string)
	if title != "" {
		return title
	}
	id, _ := row["id"].(string)
	return id
}

func newCmdUpdate() *cobra.Command {
	var fields homeworkFields
	var notMajor, noTeam bool
	var clearPublished, clearStart, clearDue bool
	cmd := &cobra.Command{
		Use:   "update [homework-id]",
		Short: "Update an assignment",
		Long:  "Change only the fields you specify. In a terminal, omit the ID to choose an assignment. Dates alone use midnight UTC. Times without an offset use Shanghai time.",
		Example: `  # Remove the deadline and allow solo work
  life-ustc community section-homework update \
    "$id" --clear-submission-due --no-team`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cmdutil.ValidateClearFlag(cmd, "published-at", fields.publishedAt, clearPublished); err != nil {
				return err
			}
			if err := cmdutil.ValidateClearFlag(cmd, "submission-start", fields.submissionStart, clearStart); err != nil {
				return err
			}
			if err := cmdutil.ValidateClearFlag(cmd, "submission-due", fields.submissionDue, clearDue); err != nil {
				return err
			}
			if err := fields.validate(cmd); err != nil {
				return err
			}
			if fields.major && notMajor {
				return fmt.Errorf("--major and --not-major cannot be used together")
			}
			if fields.requiresTeam && noTeam {
				return fmt.Errorf("--requires-team and --no-team cannot be used together")
			}
			body := openapi.CommunitySectionHomeworkUpdateJSONRequestBody{}
			if fields.title != "" {
				body.Title = &fields.title
			}
			if cmd.Flags().Changed("description") {
				body.Description = &fields.description
			}
			// A non-nil empty date union encodes JSON null. A nil pointer omits the field.
			if clearPublished {
				body.PublishedAt = &openapi.HomeworkUpdateRequestSchema_PublishedAt{}
			} else if fields.publishedAt != "" {
				publishedAtUnion := openapi.HomeworkUpdateRequestSchema_PublishedAt{}
				if err := publishedAtUnion.FromHomeworkUpdateRequestSchemaPublishedAt0(fields.publishedAt); err != nil {
					return err
				}
				body.PublishedAt = &publishedAtUnion
			}
			if clearStart {
				body.SubmissionStartAt = &openapi.HomeworkUpdateRequestSchema_SubmissionStartAt{}
			} else if fields.submissionStart != "" {
				submissionStartUnion := openapi.HomeworkUpdateRequestSchema_SubmissionStartAt{}
				if err := submissionStartUnion.FromHomeworkUpdateRequestSchemaSubmissionStartAt0(fields.submissionStart); err != nil {
					return err
				}
				body.SubmissionStartAt = &submissionStartUnion
			}
			if clearDue {
				body.SubmissionDueAt = &openapi.HomeworkUpdateRequestSchema_SubmissionDueAt{}
			} else if fields.submissionDue != "" {
				submissionDueUnion := openapi.HomeworkUpdateRequestSchema_SubmissionDueAt{}
				if err := submissionDueUnion.FromHomeworkUpdateRequestSchemaSubmissionDueAt0(fields.submissionDue); err != nil {
					return err
				}
				body.SubmissionDueAt = &submissionDueUnion
			}
			if cmd.Flags().Changed("major") || notMajor {
				body.IsMajor = &fields.major
			}
			if cmd.Flags().Changed("requires-team") || noTeam {
				body.RequiresTeam = &fields.requiresTeam
			}
			if body == (openapi.CommunitySectionHomeworkUpdateJSONRequestBody{}) {
				return fmt.Errorf("nothing to update — specify at least one flag")
			}
			id := ""
			if len(args) == 1 {
				id = strings.TrimSpace(args[0])
				if id == "" {
					return fmt.Errorf("homework ID cannot be blank")
				}
			}
			if id == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("homework id is required in non-interactive mode")
				}
				picked, err := promptHomeworkPick(cmd, myHomeworkListOpts{limit: 20}, "Pick an assignment to update")
				if err != nil {
					return err
				}
				if picked == nil {
					return nil
				}
				id, _ = picked["id"].(string)
			}
			if strings.TrimSpace(id) == "" {
				return fmt.Errorf("missing ID for selected homework")
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.HomeworkUpdateResponseSchema](
				c.CommunitySectionHomeworkUpdate(cmd.Context(), id, body),
			)
			if err != nil {
				return err
			}
			response := cmdutil.AsMap(data)
			if response["success"] != true || cmdutil.AsMap(response["homework"])["id"] != id {
				return unconfirmedHomework()
			}
			return cmdutil.WriteResult(data, "Homework updated.")
		},
	}
	fields.addFlags(cmd)
	cmd.Flags().BoolVar(&clearPublished, "clear-published-at", false, "Remove the publication date")
	cmd.Flags().BoolVar(&clearStart, "clear-submission-start", false, "Remove the submission start")
	cmd.Flags().BoolVar(&clearDue, "clear-submission-due", false, "Remove the deadline")
	cmd.Flags().BoolVar(&notMajor, "not-major", false, "Same as --major=false")
	cmd.Flags().BoolVar(&noTeam, "no-team", false, "Same as --requires-team=false")
	return cmd
}

func newCmdDelete() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete [homework-id]",
		Aliases: []string{"rm"},
		Short:   "Delete a homework (soft delete)",
		Long:    "Delete a homework. When run interactively without an ID, shows homeworks and lets you pick one. Scripts must supply an ID and --yes.",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			var row map[string]any
			if len(args) == 1 {
				id = strings.TrimSpace(args[0])
				if id == "" {
					return fmt.Errorf("homework ID cannot be blank")
				}
			}
			if id == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("homework id is required in non-interactive mode")
				}
				picked, err := promptHomeworkPick(cmd, myHomeworkListOpts{limit: 20}, "Pick an assignment to delete")
				if err != nil {
					return err
				}
				if picked == nil {
					return nil
				}
				id, _ = picked["id"].(string)
				row = picked
			} else {
				row = map[string]any{"id": id}
			}
			if strings.TrimSpace(id) == "" {
				return fmt.Errorf("missing ID for selected homework")
			}
			label := homeworkTitleFromRow(row)
			confirmed, err := cmdutil.ConfirmDelete(label, yes)
			if err != nil || !confirmed {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.SuccessResponseSchema](
				c.CommunitySectionHomeworkDelete(cmd.Context(), id),
			)
			if err != nil {
				return err
			}
			if cmdutil.AsMap(data)["success"] != true {
				return unconfirmedHomework()
			}
			return cmdutil.WriteResult(data, "Deleted: "+label)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation (required for scripts)")
	return cmd
}

func newCmdCompletion(completed bool) *cobra.Command {
	action := "complete"
	short := "Mark homework(s) as complete"
	if !completed {
		action = "reopen"
		short = "Mark homework(s) as incomplete"
	}
	cmd := &cobra.Command{
		Use:   action + " [homework-id]...",
		Short: short,
		Long:  short + ". When run interactively without IDs, shows matching homeworks and lets you pick one.",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var ids []string
			var rows []map[string]any
			if len(args) > 0 {
				ids = make([]string, len(args))
				for i, arg := range args {
					ids[i] = strings.TrimSpace(arg)
				}
			} else {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("homework id is required in non-interactive mode")
				}
				opts := myHomeworkListOpts{limit: 20}
				if !completed {
					opts.done = true
				} else {
					opts.pending = true
				}
				picked, err := promptHomeworkPick(cmd, opts, "Pick an assignment to "+action)
				if err != nil {
					return err
				}
				if picked == nil {
					return nil
				}
				id, _ := picked["id"].(string)
				ids = []string{id}
				rows = []map[string]any{picked}
			}
			return setHomeworksCompleted(cmd, ids, rows, completed)
		},
	}
	return cmd
}

func setHomeworksCompleted(cmd *cobra.Command, ids []string, rows []map[string]any, completed bool) error {
	if err := cmdutil.ValidateBatchIDs(ids, "homework", 100); err != nil {
		return err
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	items := make([]struct {
		Completed  bool   `json:"completed"`
		HomeworkId string `json:"homeworkId"`
	}, len(ids))
	for i, id := range ids {
		items[i].Completed = completed
		items[i].HomeworkId = id
	}
	body := openapi.PutApiHomeworksCompletionsJSONRequestBody{Items: items}
	data, err := api.ParseResponse[openapi.HomeworkCompletionBatchResponseSchema](c.PutApiHomeworksCompletions(cmd.Context(), body))
	if err != nil {
		return err
	}
	return reportHomeworkBatchResults(data, ids, rows, completed)
}

func reportHomeworkBatchResults(data any, ids []string, rows []map[string]any, completed bool) error {
	labels := make(map[string]string, len(rows))
	for _, row := range rows {
		id, _ := row["id"].(string)
		if id != "" {
			labels[id] = homeworkTitleFromRow(row)
		}
	}

	return cmdutil.ReportCompletion(data, ids, "homeworkId", labels, completed)
}

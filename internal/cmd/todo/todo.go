package todo

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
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

const (
	priorityLow    = string(openapi.TodoCreateRequestSchemaPriorityLow)
	priorityMedium = string(openapi.TodoCreateRequestSchemaPriorityMedium)
	priorityHigh   = string(openapi.TodoCreateRequestSchemaPriorityHigh)

	sortCreated  = "created"
	sortDue      = "due"
	sortPriority = "priority"
)

// Priority choices are ordered from lowest to highest for the priority sort.
var priorityChoices = []string{
	cobra.CompletionWithDesc(priorityLow, "Low priority"),
	cobra.CompletionWithDesc(priorityMedium, "Medium priority"),
	cobra.CompletionWithDesc(priorityHigh, "High priority"),
}

var (
	todoPriorities = cmdutil.CompletionValues(priorityChoices)
	todoSortNames  = []string{sortCreated, sortDue, sortPriority}
)

func NewCmdTodo() *cobra.Command {
	var opts todoListOpts
	cmd := &cobra.Command{
		Use:   "todo [command]",
		Short: "Manage personal todos",
		Long:  "List, inspect, create, update, and delete personal todos.",
		Example: `  # List all pending todos
  life-ustc workspace todo --pending

  # Create a todo and print just its ID
  life-ustc workspace todo create --title "Review notes" --priority high --jq '.id'

  # Mark a todo as done (omit ID to pick interactively)
  life-ustc workspace todo complete
  life-ustc workspace todo complete <id>

  # Review pending items with the nearest deadline first
  life-ustc workspace todo list --pending --sort due --limit 10

  # Get todo IDs for scripting
  life-ustc workspace todo --jq '.todos[].id'

  # Read one todo using its ID from the list
  life-ustc workspace todo get "$id"`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTodoList(cmd, opts)
		},
	}
	addTodoListFlags(cmd, &opts)
	cmd.AddCommand(newCmdList())
	cmd.AddCommand(newCmdGet())
	cmd.AddCommand(newCmdCreate())
	cmd.AddCommand(newCmdCompletion(true))
	cmd.AddCommand(newCmdCompletion(false))
	cmd.AddCommand(newCmdUpdate())
	cmd.AddCommand(newCmdDelete())
	return cmd
}

type todoListOpts struct {
	done     bool
	pending  bool
	priority string
	sort     string
	page     int
	limit    int
	paginate bool
}

func runTodoList(cmd *cobra.Command, opts todoListOpts) error {
	if err := cmdutil.ValidatePaginate(cmd, opts.limit); err != nil {
		return err
	}
	if err := cmdutil.ValidateClientPage(opts.page, opts.limit); err != nil {
		return err
	}
	opts.paginate = cmdutil.Paginating(cmd)
	if _, err := todoOrder(opts.sort); err != nil {
		return err
	}

	// Build server-side filter params
	var params openapi.ListTodosParams
	if opts.done && opts.pending {
		return fmt.Errorf("--done and --pending cannot be used together")
	}
	if opts.done {
		v := openapi.ListTodosParamsCompleted("true")
		params.Completed = &v
	}
	if opts.pending {
		v := openapi.ListTodosParamsCompleted("false")
		params.Completed = &v
	}
	if err := validateTodoPriority(cmd, opts.priority); err != nil {
		return err
	}
	if opts.priority != "" {
		v := openapi.ListTodosParamsPriority(opts.priority)
		params.Priority = &v
	}
	deadlines, err := cmdutil.ReadDeadlineRange(cmd)
	if err != nil {
		return err
	}
	if deadlines.Before != nil {
		s := deadlines.Before.Format(time.RFC3339Nano)
		params.DueBefore = &s
	}
	if deadlines.After != nil {
		s := deadlines.After.Format(time.RFC3339Nano)
		params.DueAfter = &s
	}

	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	list, err := fetchTodoList(cmd.Context(), c, params, opts)
	if err != nil {
		return err
	}
	if !output.IsJSON() {
		annotateTodoRows(list.Rows)
	}

	return cmdutil.OutputTaskRows(list, []output.Column{
		{Header: "Done", Key: "_done"},
		{Header: "Title", Key: "title"},
		{Header: "Priority", Key: "_priority"},
		{Header: "Due (Shanghai)", Key: "_due"},
		{Header: "Left", Key: "_timeLeft"},
		{Header: "ID", Key: "id"},
	}, opts.limit)
}

func applyTodoListOptions(list cmdutil.ListResult, opts todoListOpts) (cmdutil.ListResult, error) {
	rows, err := sortTodoRows(list.Rows, opts.sort)
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	return list.WithRows(rows, list.Total, list.Page).FinalizeClientSide(opts.page, opts.limit)
}

func annotateTodoRows(rows []map[string]any) {
	faint := color.New(color.Faint)
	for _, row := range rows {
		completed, _ := row["completed"].(bool)
		priority, _ := row["priority"].(string)

		// _done: ✓/✗ colored by completion + urgency
		dueTime, hasDue := todoDueTime(row)
		remaining := time.Until(dueTime)
		if completed {
			row["_done"] = faint.Sprint("✓")
		} else if hasDue && remaining < 0 {
			row["_done"] = color.RedString("✗")
		} else if hasDue && remaining < 24*time.Hour {
			row["_done"] = color.YellowString("✗")
		} else {
			row["_done"] = faint.Sprint("✗")
		}

		// _priority: colored by level
		switch priority {
		case priorityHigh:
			row["_priority"] = color.RedString(priority)
		case priorityMedium:
			row["_priority"] = color.YellowString(priority)
		case priorityLow:
			row["_priority"] = faint.Sprint(priority)
		default:
			row["_priority"] = faint.Sprint("-")
		}

		// _due and _timeLeft: colored by urgency
		if hasDue {
			dueFormatted := timeutil.FormatDeadline(dueTime)
			timeLeft := output.FormatTimeLeft(remaining)
			switch {
			case completed:
				row["_due"] = faint.Sprint(dueFormatted)
				row["_timeLeft"] = faint.Sprint("-")
			case remaining < 0:
				row["_due"] = color.RedString(dueFormatted)
				row["_timeLeft"] = color.RedString(timeLeft)
			case remaining < 24*time.Hour:
				row["_due"] = color.YellowString(dueFormatted)
				row["_timeLeft"] = color.YellowString(timeLeft)
			default:
				row["_due"] = dueFormatted
				row["_timeLeft"] = timeLeft
			}
		} else {
			row["_due"] = faint.Sprint("-")
			row["_timeLeft"] = faint.Sprint("-")
		}
	}
}

func todoOrder(key string) (func(a, b map[string]any) int, error) {
	switch key {
	case "":
		return nil, nil
	case sortCreated:
		return func(a, b map[string]any) int {
			return strings.Compare(stringValue(a, "createdAt"), stringValue(b, "createdAt"))
		}, nil
	case sortDue:
		return func(a, b map[string]any) int {
			left, leftOK := todoDueTime(a)
			right, rightOK := todoDueTime(b)
			switch {
			case leftOK && !rightOK:
				return -1
			case !leftOK && rightOK:
				return 1
			default:
				return left.Compare(right)
			}
		}, nil
	case sortPriority:
		return func(a, b map[string]any) int {
			return cmp.Compare(priorityRank(stringValue(b, "priority")), priorityRank(stringValue(a, "priority")))
		}, nil
	default:
		return nil, fmt.Errorf("invalid --sort %q (use created, due, or priority)", key)
	}
}

func sortTodoRows(rows []map[string]any, sortKey string) ([]map[string]any, error) {
	order, err := todoOrder(sortKey)
	if err != nil {
		return nil, err
	}
	if order != nil {
		slices.SortStableFunc(rows, order)
	}
	return rows, nil
}

func todoDueTime(row map[string]any) (time.Time, bool) {
	dueStr, _ := row["dueAt"].(string)
	if dueStr == "" {
		return time.Time{}, false
	}
	dueTime, ok := timeutil.ParseAPI(dueStr)
	if !ok {
		return time.Time{}, false
	}
	return dueTime, true
}

func priorityRank(priority string) int {
	return slices.Index(todoPriorities, priority) + 1
}

func stringValue(row map[string]any, key string) string {
	if v, ok := row[key].(string); ok {
		return v
	}
	return ""
}

func addTodoPriorityFlag(cmd *cobra.Command, value *string, usage string) {
	cmd.Flags().StringVar(value, "priority", "", usage+" ("+strings.Join(todoPriorities, ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("priority", cmdutil.CompleteChoices(priorityChoices))
}

func addTodoListFlags(cmd *cobra.Command, opts *todoListOpts) {
	cmd.Flags().BoolVar(&opts.done, "done", false, "Show only completed todos")
	cmd.Flags().BoolVar(&opts.pending, "pending", false, "Show only pending todos")
	addTodoPriorityFlag(cmd, &opts.priority, "Filter by priority")
	cmdutil.AddDeadlineFlags(cmd)
	cmd.Flags().StringVar(&opts.sort, "sort", "", "Sort by field ("+strings.Join(todoSortNames, ", ")+")")
	_ = cmd.RegisterFlagCompletionFunc("sort", cmdutil.CompleteChoices(todoSortNames))
	cmdutil.AddListFlags(cmd, &opts.page, &opts.limit)
	cmdutil.AddPaginateFlag(cmd)
}

// todoPickColumns returns the columns shown when picking a todo interactively.
func todoPickColumns() []output.Column {
	return []output.Column{
		{Header: "Title", Key: "title"},
		{Header: "Done", Key: "_done"},
		{Header: "Priority", Key: "_priority"},
		{Header: "Due (Shanghai)", Key: "_due"},
		{Header: "ID", Key: "id"},
	}
}

// fetchTodoPickList loads a filtered todo list for interactive picking.
func fetchTodoPickList(cmd *cobra.Command, opts todoListOpts) ([]map[string]any, error) {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return nil, err
	}
	var params openapi.ListTodosParams
	if opts.done {
		v := openapi.ListTodosParamsCompleted("true")
		params.Completed = &v
	}
	if opts.pending {
		v := openapi.ListTodosParamsCompleted("false")
		params.Completed = &v
	}
	list, err := fetchTodoList(cmd.Context(), c, params, opts)
	if err != nil {
		return nil, err
	}
	annotateTodoRows(list.Rows)
	return list.Rows, nil
}

// promptTodoPick lets the user pick a todo from a filtered list.
// Returns the selected row (which contains the "id" key), or nil if cancelled.
func promptTodoPick(cmd *cobra.Command, opts todoListOpts, prompt string) (map[string]any, error) {
	rows, err := fetchTodoPickList(cmd, opts)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if opts.done {
			output.Dim("  No completed todos found.")
		} else if opts.pending {
			output.Dim("  No pending todos found.")
		} else {
			output.Dim("  No todos found.")
		}
		return nil, nil
	}
	return cmdutil.PromptPick(rows, todoPickColumns(), "id", prompt)
}

// todoTitleFromRow returns a short summary string for success messages.
func todoTitleFromRow(row map[string]any) string {
	title, _ := row["title"].(string)
	if title != "" {
		return title
	}
	id, _ := row["id"].(string)
	return id
}

func newCmdList() *cobra.Command {
	var opts todoListOpts
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List your todos",
		Args:    cobra.NoArgs,
		Example: `  life-ustc workspace todo list --pending --priority high
  life-ustc workspace todo list --done --sort due
  life-ustc workspace todo list --pending --limit 10 --jq '.todos[].title'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTodoList(cmd, opts)
		},
	}
	addTodoListFlags(cmd, &opts)
	return cmd
}

func newCmdCreate() *cobra.Command {
	var (
		title, content, priority, due string
	)
	cmd := &cobra.Command{
		Use:     "create",
		Aliases: []string{"new"},
		Short:   "Create a todo",
		Args:    cobra.NoArgs,
		Example: `  life-ustc workspace todo create --title "Review lecture notes" --due 2027-01-08T18:00:00+08:00
  life-ustc workspace todo create --title "Return library books" --jq '.id'`,
		Long: "Create a todo. When run interactively without --title, prompts for input.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateTodoFields(cmd, title, content, priority, due); err != nil {
				return err
			}
			if title == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("--title is required in non-interactive mode")
				}
				output.Panel("New todo", "Enter skips optional details.", "Ctrl-D cancels this todo.")
				var err error
				title, err = cmdutil.PromptText("Title")
				if err != nil {
					return err
				}
				if title == "" {
					return fmt.Errorf("title is required")
				}
				if content == "" {
					content, err = cmdutil.PromptText("Content (optional)")
					if err != nil {
						return err
					}
				}
				if priority == "" {
					priority, err = cmdutil.PromptSelect("Priority (optional)", todoPriorities)
					if err != nil {
						return err
					}
				}
				if due == "" {
					due, err = cmdutil.PromptText("Due date (optional, YYYY-MM-DD or RFC3339)")
					if err != nil {
						return err
					}
				}
				if err := validateTodoFields(cmd, title, content, priority, due); err != nil {
					return err
				}
			}

			body := openapi.CreateTodoJSONRequestBody{Title: strings.TrimSpace(title)}
			if content != "" {
				body.Content = &content
			}
			if priority != "" {
				p := openapi.TodoCreateRequestSchemaPriority(priority)
				body.Priority = &p
			}
			if due != "" {
				dueAt := openapi.TodoCreateRequestSchema_DueAt{}
				if err := dueAt.FromTodoCreateRequestSchemaDueAt1(openapi.TodoCreateRequestSchemaDueAt1(strings.TrimSpace(due))); err != nil {
					return err
				}
				body.DueAt = &dueAt
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.IdResponseSchema](c.CreateTodo(cmd.Context(), body))
			if err != nil {
				return err
			}
			m := cmdutil.AsMap(data)
			id, _ := m["id"].(string)
			if id == "" {
				return fmt.Errorf("the server returned no todo ID. Check your list before retrying")
			}
			return cmdutil.WriteResult(data, fmt.Sprintf("Created todo %s: %s", id, body.Title))
		},
	}
	cmd.Flags().StringVarP(&title, "title", "t", "", "Todo title")
	cmd.Flags().StringVar(&content, "content", "", "Content")
	addTodoPriorityFlag(cmd, &priority, "Priority")
	cmd.Flags().StringVar(&due, "due", "", "Due date (YYYY-MM-DD), Shanghai local time, or RFC3339 timestamp")
	return cmd
}

func newCmdCompletion(completed bool) *cobra.Command {
	action := "complete"
	short := "Mark todo(s) as complete"
	if !completed {
		action = "reopen"
		short = "Mark todo(s) as incomplete"
	}
	cmd := &cobra.Command{
		Use:   action + " [todo-id]...",
		Short: short,
		Long:  short + ". When run interactively without IDs, shows matching todos and lets you pick one.",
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
					return fmt.Errorf("todo id is required in non-interactive mode")
				}
				opts := todoListOpts{sort: sortDue, limit: 20}
				if !completed {
					opts.done = true
				} else {
					opts.pending = true
				}
				picked, err := promptTodoPick(cmd, opts, "Pick a task to "+action)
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
			return setTodosCompleted(cmd, ids, rows, completed)
		},
	}
	return cmd
}

func setTodosCompleted(cmd *cobra.Command, ids []string, rows []map[string]any, completed bool) error {
	if err := cmdutil.ValidateBatchIDs(ids, "todo", 100); err != nil {
		return err
	}
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return err
	}
	items := make([]struct {
		Completed bool   `json:"completed"`
		TodoId    string `json:"todoId"`
	}, len(ids))
	for i, id := range ids {
		items[i].Completed = completed
		items[i].TodoId = id
	}
	body := openapi.PatchApiTodosBatchJSONRequestBody{Items: items}
	data, err := api.ParseResponse[openapi.TodoCompletionBatchResponseSchema](c.PatchApiTodosBatch(cmd.Context(), body))
	if err != nil {
		return err
	}
	return reportTodoBatchResults(data, ids, rows, completed)
}

func reportTodoBatchResults(data any, ids []string, rows []map[string]any, completed bool) error {
	labels := make(map[string]string, len(rows))
	for _, row := range rows {
		id, _ := row["id"].(string)
		if id != "" {
			labels[id] = todoTitleFromRow(row)
		}
	}

	return cmdutil.ReportCompletion(data, ids, "todoId", labels, completed)
}

func newCmdUpdate() *cobra.Command {
	var (
		title, content, priority, due string
		completed, notCompleted       bool
		clearContent, clearDue        bool
	)
	cmd := &cobra.Command{
		Use:   "update [todo-id]",
		Short: "Update a todo",
		Long:  "Change only the fields you specify. In a terminal, omit the ID to choose a todo.",
		Example: `  # Change the title and remove the notes
  life-ustc workspace todo update "$id" \
    --title "Return books" --clear-content`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := cmdutil.ValidateClearFlag(cmd, "content", content, clearContent); err != nil {
				return err
			}
			if err := cmdutil.ValidateClearFlag(cmd, "due", due, clearDue); err != nil {
				return err
			}
			if err := validateTodoFields(cmd, title, content, priority, due); err != nil {
				return err
			}
			if completed && notCompleted {
				return fmt.Errorf("--completed and --not-completed cannot be used together")
			}
			// The generated request's omitempty pointers cannot distinguish
			// an omitted field from an explicit JSON null.
			patch := make(map[string]any)
			if title != "" {
				patch["title"] = strings.TrimSpace(title)
			}
			if clearContent {
				patch["content"] = nil
			} else if content != "" {
				patch["content"] = content
			}
			if priority != "" {
				patch["priority"] = openapi.TodoUpdateRequestSchemaPriority(priority)
			}
			if clearDue {
				patch["dueAt"] = nil
			} else if due != "" {
				patch["dueAt"] = strings.TrimSpace(due)
			}
			if cmd.Flags().Changed("completed") || notCompleted {
				patch["completed"] = completed
			}
			if len(patch) == 0 {
				return fmt.Errorf("nothing to update — specify at least one flag (e.g. --title, --completed)")
			}
			body, err := json.Marshal(patch)
			if err != nil {
				return err
			}
			id := ""
			if len(args) == 1 {
				id = strings.TrimSpace(args[0])
				if id == "" {
					return fmt.Errorf("todo ID cannot be blank")
				}
			}
			if id == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("todo id is required in non-interactive mode")
				}
				picked, err := promptTodoPick(cmd, todoListOpts{sort: sortDue, limit: 20}, "Pick a task to update")
				if err != nil {
					return err
				}
				if picked == nil {
					return nil
				}
				id, _ = picked["id"].(string)
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ReadTypedResponse[openapi.TodoUpdateResponseSchema](
				c.UpdateTodoWithBody(cmd.Context(), id, "application/json", bytes.NewReader(body)),
			)
			if err != nil {
				return err
			}
			if !data.Success || data.Todo.Id != id {
				return unconfirmedTodo()
			}
			return cmdutil.WriteResult(data, "Todo updated.")
		},
	}
	cmd.Flags().StringVarP(&title, "title", "t", "", "Title")
	cmd.Flags().StringVar(&content, "content", "", "Replace the notes")
	cmd.Flags().BoolVar(&clearContent, "clear-content", false, "Remove the notes")
	addTodoPriorityFlag(cmd, &priority, "Priority")
	cmd.Flags().StringVar(&due, "due", "", "Due date (YYYY-MM-DD), Shanghai local time, or RFC3339 timestamp")
	cmd.Flags().BoolVar(&clearDue, "clear-due", false, "Remove the deadline")
	cmd.Flags().BoolVar(&completed, "completed", false, "Mark complete. Use --completed=false to reopen")
	cmd.Flags().BoolVar(&notCompleted, "not-completed", false, "Reopen the todo. Set to false to skip this flag")
	return cmd
}

func newCmdDelete() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete [todo-id]",
		Aliases: []string{"rm"},
		Short:   "Delete a todo",
		Long:    "Delete a todo. In a terminal, omit the ID to choose a todo. Scripts must supply an ID and --yes.",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := ""
			var row map[string]any
			if len(args) == 1 {
				id = strings.TrimSpace(args[0])
				if id == "" {
					return fmt.Errorf("todo ID cannot be blank")
				}
			}
			if id == "" {
				if !cmdutil.CanPrompt() {
					return fmt.Errorf("todo id is required in non-interactive mode")
				}
				picked, err := promptTodoPick(cmd, todoListOpts{sort: sortDue, limit: 20}, "Pick a task to delete")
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
			label := todoTitleFromRow(row)
			confirmed, err := cmdutil.ConfirmDelete(label, yes)
			if err != nil || !confirmed {
				return err
			}
			c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			data, err := api.ReadTypedResponse[openapi.SuccessResponseSchema](c.DeleteTodo(cmd.Context(), id))
			if err != nil {
				return err
			}
			if !data.Success {
				return unconfirmedTodo()
			}
			return cmdutil.WriteResult(data, fmt.Sprintf("Deleted: %s", label))
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation (required for scripts)")
	return cmd
}

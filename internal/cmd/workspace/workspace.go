package workspace

import (
	"fmt"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/bus"
	"github.com/Life-USTC/CLI/internal/cmd/calendar"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/homework"
	"github.com/Life-USTC/CLI/internal/cmd/link"
	"github.com/Life-USTC/CLI/internal/cmd/schedule"
	schoolcmd "github.com/Life-USTC/CLI/internal/cmd/school"
	"github.com/Life-USTC/CLI/internal/cmd/todo"
	"github.com/Life-USTC/CLI/internal/cmd/upload"
	"github.com/Life-USTC/CLI/internal/cmd/young_workspace"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func NewCmdWorkspace() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "workspace <command>",
		Short: "Manage your campus work",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(
		newCmdOverview(),
		newCmdSavedItem(),
		newCmdCalendar(),
		schedule.NewCmdWorkspaceSchedule(),
		newCmdExam(),
		todo.NewCmdTodo(),
		homework.NewCmdMyHomework(),
		calendar.NewCmdSubscription(),
		young_workspace.NewCmdYoungEventSubscription(),
		young_workspace.NewCmdYoungOrganizerSubscription(),
		young_workspace.NewCmdYoungNotification(),
		bus.NewCmdBusPreferences(),
		link.NewCmdWorkspaceLinkPin(),
		upload.NewCmdUpload(),
		schoolcmd.NewCmdSchool(),
	)
	return cmd
}

func newCmdOverview() *cobra.Command {
	return &cobra.Command{
		Use:   "overview",
		Short: "Show a compact workspace overview",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := getOverview(cmd)
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}
			counts := cmdutil.AsMap(cmdutil.AsMap(data)["counts"])
			todos := cmdutil.AsMap(counts["todos"])
			return output.OutputDetail(map[string]any{
				"todaySchedules":   counts["todaySchedules"],
				"upcomingExams":    counts["upcomingExams"],
				"pendingHomeworks": counts["pendingHomeworks"],
				"incompleteTodos":  todos["incomplete"],
				"overdueTodos":     todos["overdue"],
			}, []output.FieldDef{
				{Key: "todaySchedules", Label: "Today's classes"},
				{Key: "upcomingExams", Label: "Upcoming exams"},
				{Key: "pendingHomeworks", Label: "Pending homeworks"},
				{Key: "incompleteTodos", Label: "Incomplete todos"},
				{Key: "overdueTodos", Label: "Overdue todos"},
			}, "Workspace overview")
		},
	}
}

func getOverview(cmd *cobra.Command) (any, error) {
	c, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
	if err != nil {
		return nil, err
	}
	return api.ParseResponse[openapi.CompactOverviewResponseSchema](
		c.WorkspaceOverviewGet(cmd.Context(), &openapi.WorkspaceOverviewGetParams{}),
	)
}

// The exam and personal calendar endpoints both use bounded server paging.
// Zero means "fetch all pages" only when the user omitted both flags.
func workspacePageParams(cmd *cobra.Command, page, limit int) (url.Values, error) {
	if cmdutil.Paginating(cmd) {
		if err := cmdutil.ValidatePaginate(cmd, limit); err != nil {
			return nil, err
		}
		return url.Values{}, nil
	}
	if cmd.Flags().Changed("page") && page <= 0 {
		return nil, fmt.Errorf("--page must be positive")
	}
	if cmd.Flags().Changed("limit") && limit <= 0 {
		return nil, fmt.Errorf("--limit must be positive")
	}
	if limit > 100 {
		return nil, fmt.Errorf("--limit must not exceed 100")
	}
	if page > 100000 {
		return nil, fmt.Errorf("--page must not exceed 100000")
	}
	return youngutil.PageParams(page, limit)
}

type workspacePagination struct {
	Page       int `json:"page"`
	PageSize   int `json:"pageSize"`
	Total      int `json:"total"`
	TotalPages int `json:"totalPages"`
}

func validWorkspacePage(p workspacePagination, count int, number int64, limit *int64) bool {
	if int64(p.Page) != number || p.PageSize > 100 || count > p.PageSize ||
		(limit != nil && int64(p.PageSize) > *limit) {
		return false
	}
	if p.Total == 0 {
		return count == 0 && (p.TotalPages == 0 || p.TotalPages == 1)
	}
	if p.TotalPages < 1 || p.TotalPages > 100_000 || p.Total < p.TotalPages || p.Total > p.TotalPages*p.PageSize {
		return false
	}
	if p.Page > p.TotalPages {
		return count == 0
	}
	// Short pages are supported. Each other page must be able to hold
	// between one and pageSize rows, and the collector checks the final total.
	others, remaining := p.TotalPages-1, p.Total-count
	return count > 0 && remaining >= others && remaining <= others*p.PageSize
}

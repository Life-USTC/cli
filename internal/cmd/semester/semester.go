package semester

import (
	"context"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

// semesterDateOnly trims an ISO timestamp to a plain date string (YYYY-MM-DD).
func semesterDateOnly(m map[string]any) {
	for _, k := range []string{"startDate", "endDate"} {
		if s, ok := m[k].(string); ok && len(s) >= 10 {
			m[k] = timeutil.DateOnlyString(s)
		}
	}
}

const semesterIDs = `Use the matching filter in catalog section list.
  --semester-jw-id uses the JW ID (jwId)
  --semester-id uses the internal ID (id)`

func NewCmdSemester() *cobra.Command {
	cmd := newListCommand("semester [command]", "Browse semesters")
	list := newListCommand("list", "List semesters")
	list.Aliases = []string{"ls"}
	cmd.AddCommand(list, newCmdCurrent())
	return cmd
}

func newListCommand(use, short string) *cobra.Command {
	var page, limit int
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Long:  "List academic semesters.\n\n" + semesterIDs,
		Example: `  # List the first five semesters
  life-ustc catalog semester --limit 5

  # Show the current semester
  life-ustc catalog semester current`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSemesterList(cmd, page, limit)
		},
	}
	cmdutil.AddCatalogPageFlags(cmd, &page, &limit)
	cmdutil.AddPaginateFlag(cmd)
	return cmd
}

func runSemesterList(cmd *cobra.Command, page, limit int) error {
	if err := cmdutil.ValidateCatalogPage(cmd, page, limit); err != nil {
		return err
	}
	c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
	if err != nil {
		return err
	}
	read := func(ctx context.Context, page, limit int) (any, error) {
		params := &openapi.ListSemestersParams{
			Page: cmdutil.Int64PtrIfPositive(page), PageSize: cmdutil.Int64PtrIfPositive(limit),
		}
		return api.ParseResponse[openapi.PaginatedSemesterResponseSchema](c.ListSemesters(ctx, params))
	}
	list, err := cmdutil.ReadCatalogList(cmd.Context(), read, "/api/catalog/semesters", cmdutil.Paginating(cmd), page, limit)
	if err != nil {
		return err
	}
	for _, row := range list.Rows {
		semesterDateOnly(row)
	}
	return cmdutil.OutputCatalogRows(list, []output.Column{
		{Header: "Name", Key: "nameCn"},
		{Header: "Code", Key: "code"},
		{Header: "Start", Key: "startDate"},
		{Header: "End", Key: "endDate"},
		{Header: "JW ID", Key: "jwId"},
		{Header: "Internal ID", Key: "id"},
	})
}

func newCmdCurrent() *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Show current semester",
		Long:  "Show the current academic semester.\n\n" + semesterIDs,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			data, err := api.ParseResponse[openapi.SemesterSchema](c.GetCurrentSemester(cmd.Context()))
			if err != nil {
				return err
			}
			if m, ok := data.(map[string]any); ok {
				semesterDateOnly(m)
			}
			return output.OutputDetail(data, []output.FieldDef{
				{Key: "jwId", Label: "JW ID"},
				{Key: "id", Label: "Internal ID"},
				{Key: "code", Label: "Code"},
				{Key: "nameCn", Label: "Name"},
				{Key: "startDate", Label: "Start"},
				{Key: "endDate", Label: "End"},
			}, "Current semester")
		},
	}
}

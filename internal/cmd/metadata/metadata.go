package metadata

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

var categories = []struct{ key, name string }{
	{"educationLevels", "Education Levels"},
	{"campuses", "Campuses"},
	{"courseCategories", "Categories"},
	{"classTypes", "Class Types"},
	{"courseGradations", "Gradations"},
	{"courseTypes", "Course Types"},
	{"examModes", "Exam Modes"},
	{"teachLanguages", "Teaching Languages"},
	{"courseClassifies", "Course Classifications"},
}

func NewCmdMetadata() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metadata",
		Short: "List campus and course filter IDs",
		Long:  "Find names and IDs for filters such as --campus-id on sections and --category-id on courses.",
		Args:  cobra.NoArgs,
		Example: `  life-ustc catalog metadata
  life-ustc catalog metadata --locale en-us --jq '.campuses[] | [.id, .namePrimary]'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			locale, err := cmdutil.SelectedLocale[openapi.GetMetadataParamsLocale](cmd)
			if err != nil {
				return err
			}
			c, err := api.NewCatalogClient(cmdutil.ServerFromCmd(cmd))
			if err != nil {
				return err
			}
			params := openapi.GetMetadataParams{Locale: locale}
			data, err := api.ParseResponse[openapi.MetadataResponseSchema](c.GetMetadata(cmd.Context(), params.Edit))
			if err != nil {
				return err
			}
			if output.IsJSON() {
				return output.JSON(data)
			}

			m := cmdutil.AsMap(data)
			columns := []output.Column{{Header: "Name", Key: "namePrimary"}, {Header: "ID", Key: "id"}}
			for _, cat := range categories {
				rows := cmdutil.RowsFromAny(m[cat.key])
				if len(rows) == 0 {
					continue
				}
				fmt.Println()
				output.Bold(fmt.Sprintf("  %s  (%d)", cat.name, len(rows)))
				if err := cmdutil.OutputCatalogRows(cmdutil.ListResult{Rows: rows}, columns); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmdutil.AddLocaleFlag(cmd)
	return cmd
}

package youngutil

import (
	"fmt"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

// OutputNamedList keeps the lookup ID on one line when a table would clip it.
// The projection supplies name, id and the detail columns for display only.
func OutputNamedList(list cmdutil.ListResult, idLabel string, details []output.Column, project func(map[string]any) map[string]any) error {
	if output.IsJSON() {
		return output.JSON(list.Raw)
	}
	rows := make([]map[string]any, len(list.Rows))
	for i, source := range list.Rows {
		row := project(source)
		row["name"] = output.Literal(output.FormatCellPlain(row["name"]))
		row["id"] = output.Literal(output.FormatCellPlain(row["id"]))
		rows[i] = row
	}
	columns := append([]output.Column{{Header: "Name", Key: "name"}}, details...)
	columns = append(columns, output.Column{Header: idLabel, Key: "id"})
	return output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		fields := make([]output.KVPair, len(details))
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprint(row["name"]))
			for j, col := range details {
				fields[j] = output.KVPair{Key: col.Header, Value: row[col.Key]}
			}
			output.WrappedKV(fields, "")
			fmt.Printf("  %s:\n  %s\n", idLabel, row["id"])
		}
	})
}

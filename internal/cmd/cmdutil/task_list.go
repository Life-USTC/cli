package cmdutil

import (
	"fmt"
	"maps"

	"github.com/Life-USTC/CLI/internal/output"
)

// OutputTaskRows keeps the ID available for follow-up commands, even when
// the task title and deadline would force the table to truncate it.
func OutputTaskRows(list ListResult, columns []output.Column, pageSize int) error {
	if output.IsJSON() {
		return output.JSON(list.Raw)
	}
	rows := make([]map[string]any, len(list.Rows))
	for i, row := range list.Rows {
		display := maps.Clone(row)
		display["title"] = output.Literal(output.FormatCellPlain(row["title"]))
		display["id"] = output.Literal(output.FormatCellPlain(row["id"]))
		rows[i] = display
	}
	return output.OutputListPage(list.Raw, rows, columns, list.Total, list.Page, pageSize, func() {
		output.Dim("  Times in Asia/Shanghai")
		fields := make([]output.KVPair, 0, len(columns))
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprint(row["title"]))
			fields = fields[:0]
			for _, column := range columns {
				if column.Key == "id" || column.Key == "title" {
					continue
				}
				label := column.Header
				if column.Key == "_due" {
					label = "Due"
				}
				fields = append(fields, output.KVPair{Key: label, Value: output.Resolve(row, column.Key)})
			}
			output.WrappedKV(fields, "")
			// Independently align the ID so a 25-character target fits in 32 columns.
			fmt.Printf("  ID: %s\n", row["id"])
		}
	})
}

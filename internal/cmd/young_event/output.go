package young_event

import (
	"fmt"
	"strings"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

func outputEventList(data any, timeBasis, unknownDateHint string) error {
	if output.IsJSON() {
		return output.JSON(data)
	}
	list := cmdutil.NewListResult(data, "data")
	meta := cmdutil.AsMap(cmdutil.AsMap(data)["meta"])
	printCatalogSync(cmdutil.AsMap(meta["source"]), len(list.Rows) > 0)
	if unknownDateHint != "" {
		output.KV([]output.KVPair{{Key: "Unknown dates", Value: meta["unknownDateCount"]}})
		fmt.Println("Unknown-date activities: " + unknownDateHint)
	}
	primary := output.Column{Header: "Activity", Key: "activity"}
	secondary := output.Column{Header: "Signup", Key: "signup"}
	if strings.TrimSpace(timeBasis) == "registration" {
		primary, secondary = secondary, primary
	}
	cols := []output.Column{
		{Header: "Name", Key: "name"},
		primary, secondary,
		{Header: "Location", Key: "location"},
		{Header: "Unit", Key: "unit"},
		{Header: "Organizer", Key: "organizer"},
		{Header: "Category", Key: "category"},
		{Header: "Status", Key: "status"},
		{Header: "Source list", Key: "sourceList"},
		{Header: "Young ID", Key: "youngId"},
	}
	for i, event := range list.Rows {
		list.Rows[i] = eventListRow(event, primary.Key)
	}
	return output.OutputListWithFallback(list.Raw, list.Rows, cols, list.Total, list.Page, func() {
		for i, row := range list.Rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(output.FormatCellPlain(row["name"]))
			for _, column := range cols[1:] {
				text, _ := row[column.Key].(string)
				if column.Key == "sourceList" {
					column.Header = "Source"
					if text == "Signup" || text == "History" {
						text += " list"
					}
				}
				if text = strings.TrimSpace(text); text != "" {
					fmt.Printf("%-9s %s\n", column.Header, text)
				}
			}
		}
	})
}

func printCatalogSync(source map[string]any, hasEvents bool) {
	status, _ := source["status"].(string)
	synced := eventTime(source["lastSyncedAt"])
	if hasEvents || synced != "" {
		output.Dim("  Times in Asia/Shanghai")
	}
	if status == "" && synced == "" {
		return // Older servers omit source metadata.
	}
	if synced != "" {
		output.Dim("  Last sync " + synced)
	}
	switch {
	case status == "stale":
		output.Warning("Activity data may be out of date.")
	case synced == "":
		output.Warning("Last sync time unavailable.")
	case status != "fresh":
		output.Warning("Catalog sync status unknown.")
	default:
		return
	}
	fmt.Println("  Check with the school before signup.")
}

func eventListRow(event map[string]any, primary string) map[string]any {
	unit := event["department"]
	if event["organizingUnit"] != nil {
		unit = output.Resolve(event, "organizingUnit.name")
	}
	row := map[string]any{
		"name":       event["name"],
		"youngId":    event["youngId"],
		"category":   event["category"],
		"activity":   eventWindow(event["startAt"], event["endAt"]),
		"signup":     eventWindow(event["applyStartAt"], event["applyEndAt"]),
		"location":   event["location"],
		"unit":       unit,
		"organizer":  event["organizer"],
		"status":     event["status"],
		"sourceList": sourceList(event),
	}
	if row[primary] == "" {
		row[primary] = "Unknown"
	}
	return row
}

// Keep both dates for an overnight window and distinguish a lone end from a start.
func eventWindow(start, end any) string {
	from, to := eventTime(start), eventTime(end)
	switch {
	case from == "" && to == "":
		return ""
	case from == "":
		return "Ends " + to
	case to == "":
		return "Starts " + from
	case timeutil.DateOnlyString(from) == timeutil.DateOnlyString(to):
		_, to, _ = strings.Cut(to, " ")
	}
	return from + "–" + to
}

func eventTime(value any) string {
	raw, _ := value.(string)
	if at, ok := timeutil.ParseAPI(raw); ok && !at.IsZero() {
		return timeutil.FormatDeadline(at)
	}
	return ""
}

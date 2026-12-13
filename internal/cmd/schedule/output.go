package schedule

import (
	"fmt"
	"strings"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

type scheduleView struct {
	showCourse, showID bool
	detailJWID         int64
}

// OutputSectionSchedules also serves the embedded table in section get. That
// response can include a room ID without the room names in the schedules route.
func OutputSectionSchedules(list cmdutil.ListResult, detailJWID int64) error {
	return renderSchedules(list, scheduleView{showID: true, detailJWID: detailJWID})
}

func outputScheduleList(list cmdutil.ListResult, showID bool) error {
	if output.IsJSON() {
		// Public and subscribed lists have always exposed timeRange and
		// normalized weekdays in JSON. Section schedules have their own shape.
		for _, row := range list.Rows {
			normalizeScheduleListRow(row)
		}
		return output.JSON(list.Raw)
	}
	return renderSchedules(list, scheduleView{showCourse: true, showID: showID})
}

func renderSchedules(list cmdutil.ListResult, view scheduleView) error {
	rows := make([]map[string]any, len(list.Rows))
	needsRooms := false
	for i, meeting := range list.Rows {
		place, idOnly := schedulePlace(meeting)
		needsRooms = needsRooms || idOnly
		weekday, _ := cmdutil.FormatWeekday(meeting["weekday"])
		rows[i] = map[string]any{
			"date":    cmdutil.CampusDay(meeting["date"]),
			"day":     weekday,
			"time":    cmdutil.CampusTimeRange(meeting["startTime"], meeting["endTime"]),
			"place":   place,
			"id":      meeting["id"],
			"course":  output.Resolve(meeting, "section.course.namePrimary"),
			"section": output.Resolve(meeting, "section.code"),
		}
	}
	columns := []output.Column{
		{Header: "Date (Shanghai)", Key: "date"},
		{Header: "Day", Key: "day"},
		{Header: "Start–end", Key: "time"},
	}
	if view.showCourse {
		columns = append(columns,
			output.Column{Header: "Course", Key: "course"},
			output.Column{Header: "Section", Key: "section"},
		)
	}
	columns = append(columns, output.Column{Header: "Place", Key: "place"})
	if view.showID {
		columns = append(columns, output.Column{Header: "ID", Key: "id"})
	}
	err := output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		output.Dim("Times in Asia/Shanghai")
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprintf("%s %s  %s", row["date"], row["day"], row["time"]))
			if view.showCourse {
				fmt.Printf("%s · %s\n", output.FormatCell(row["course"]), output.FormatCell(row["section"]))
			}
			place := output.FormatCell(row["place"])
			if view.showID {
				place += " · ID " + output.FormatCell(row["id"])
			}
			fmt.Println(place)
		}
	})
	if err == nil && needsRooms && view.detailJWID > 0 {
		output.Dim(fmt.Sprintf("Room names: life-ustc catalog section schedules %d", view.detailJWID))
	}
	return err
}

func schedulePlace(meeting map[string]any) (place string, idOnly bool) {
	if custom, _ := meeting["customPlace"].(string); strings.TrimSpace(custom) != "" {
		return strings.TrimSpace(custom), false
	}
	room, _ := meeting["room"].(map[string]any)
	for _, key := range []string{"namePrimary", "name", "nameCn", "nameEn", "code"} {
		if value, ok := room[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), false
		}
	}
	if id := meeting["roomId"]; id != nil {
		return "Room ID " + output.FormatCellPlain(id), true
	}
	return "TBD", false
}

func normalizeScheduleListRow(row map[string]any) {
	start, startOK := cmdutil.FormatHHMM(row["startTime"])
	end, endOK := cmdutil.FormatHHMM(row["endTime"])
	if startOK || endOK {
		row["timeRange"] = strings.Trim(start+"-"+end, "-")
	}
	if name, ok := cmdutil.FormatWeekday(row["weekday"]); ok {
		row["weekday"] = name
	}
	if row["customPlace"] == nil {
		if room := cmdutil.AsMap(row["room"]); room != nil {
			if name, _ := room["namePrimary"].(string); name != "" {
				row["customPlace"] = name
			}
		}
	}
}

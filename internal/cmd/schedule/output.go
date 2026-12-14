package schedule

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

type scheduleView struct {
	singleSection, showMeetingID bool
	roomLookup                   string
}

// OutputSectionSchedules accepts a fallback command for older section details
// that contain room IDs without names. It never issues a second request.
func OutputSectionSchedules(list cmdutil.ListResult, roomLookup string) error {
	return renderSchedules(list, scheduleView{singleSection: true, showMeetingID: true, roomLookup: roomLookup})
}

func outputScheduleList(list cmdutil.ListResult, showMeetingID bool) error {
	if output.IsJSON() {
		// Public and subscribed lists have always exposed timeRange and
		// normalized weekdays in JSON. Section schedules have their own shape.
		for _, row := range list.Rows {
			normalizeScheduleListRow(row)
		}
		return output.JSON(list.Raw)
	}
	return renderSchedules(list, scheduleView{showMeetingID: showMeetingID})
}

func renderSchedules(list cmdutil.ListResult, view scheduleView) error {
	rows := make([]map[string]any, len(list.Rows))
	var needsRooms, hasSectionJWID bool
	for i, meeting := range list.Rows {
		place, idOnly := schedulePlace(meeting)
		needsRooms = needsRooms || idOnly
		weekday, _ := cmdutil.FormatWeekday(meeting["weekday"])
		rows[i] = map[string]any{
			"date":  cmdutil.CampusDay(meeting["date"]),
			"day":   weekday,
			"time":  cmdutil.CampusTimeRange(meeting["startTime"], meeting["endTime"]),
			"place": place,
			"id":    meeting["id"],
		}
		if !view.singleSection {
			rows[i]["course"] = output.Resolve(meeting, "section.course.namePrimary")
			rows[i]["section"] = output.Resolve(meeting, "section.code")
			// Older responses can decode an absent JW ID as zero. Only show
			// identifiers accepted by catalog section get.
			id := output.FormatCellPlain(output.Resolve(meeting, "section.jwId"))
			if jwID, err := cmdutil.ParseCatalogID("Section JW ID", id); err == nil {
				rows[i]["sectionJWID"] = jwID
				hasSectionJWID = true
			}
		}
	}
	// Embedded meetings can arrive in insertion order after a reschedule.
	// Only sort the display rows. JSON and jq keep the original response order.
	if view.singleSection {
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i]["date"] != rows[j]["date"] {
				return rows[i]["date"].(string) < rows[j]["date"].(string)
			}
			return rows[i]["time"].(string) < rows[j]["time"].(string)
		})
	}
	columns := []output.Column{
		{Header: "Date (Shanghai)", Key: "date"},
		{Header: "Day", Key: "day"},
		{Header: "Start–end", Key: "time"},
	}
	if !view.singleSection {
		columns = append(columns,
			output.Column{Header: "Course", Key: "course"},
			output.Column{Header: "Section code", Key: "section"},
		)
		if hasSectionJWID {
			columns = append(columns, output.Column{Header: "Section JW ID", Key: "sectionJWID"})
		}
	}
	columns = append(columns, output.Column{Header: "Place", Key: "place"})
	if view.showMeetingID {
		columns = append(columns, output.Column{Header: "Meeting ID", Key: "id"})
	}
	err := output.OutputListWithFallback(list.Raw, rows, columns, list.Total, list.Page, func() {
		output.Dim("Times in Asia/Shanghai")
		for i, row := range rows {
			if i > 0 {
				fmt.Println()
			}
			output.Bold(fmt.Sprintf("%s %s  %s", row["date"], row["day"], row["time"]))
			if !view.singleSection {
				section := output.FormatCell(row["course"]) + " · " + output.FormatCell(row["section"])
				if id := row["sectionJWID"]; id != nil {
					section += " · Section JW ID " + output.FormatCell(id)
				}
				fmt.Println(section)
			}
			place := output.FormatCell(row["place"])
			if view.showMeetingID {
				place += " · Meeting ID " + output.FormatCell(row["id"])
			}
			fmt.Println(place)
		}
	})
	if err == nil && needsRooms && view.roomLookup != "" {
		output.Dim("Room names: " + view.roomLookup)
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
			return scheduleVenueLabel(room, strings.TrimSpace(value)), false
		}
	}
	if id := meeting["roomId"]; id != nil {
		return "Room ID " + output.FormatCellPlain(id), true
	}
	return "TBD", false
}

func scheduleVenueLabel(room map[string]any, label string) string {
	code, _ := room["code"].(string)
	code = strings.TrimSpace(code)
	prefix, isSuffix := strings.CutSuffix(code, label)
	// Some localized names keep only the room numbers of a longer venue.
	if !isSuffix || strings.TrimRightFunc(prefix, unicode.IsDigit) != prefix || !strings.ContainsFunc(prefix, unicode.IsLetter) {
		return label
	}
	// Spaces and Han characters in the supplied code mark free-text venues.
	if strings.ContainsFunc(code, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Han, r)
	}) {
		return code
	}
	return label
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

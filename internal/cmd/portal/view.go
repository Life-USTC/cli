package portal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/Life-USTC/CLI/internal/output"
	core "github.com/Life-USTC/client-core/school/portal"
	"github.com/charmbracelet/x/ansi"
)

// Table fields use JSON names. A pipe separates alternatives for translations
// and optional provider fields.
type resultView struct {
	rows    string
	columns string
}

var resultViews = map[string]resultView{
	"academic.curriculum":     {"items", "Course=courseName Code=lessonCode Schedule=schedule Teachers=teachers"},
	"academic.exams":          {"", "Course=courseName Time=dateTime Location=location Seat=seat Status=status"},
	"academic.homework":       {"", "Title=title Course=courseName Due=endAt Status=status"},
	"academic.scores":         {"", "Course=courseName Code=lessonCode Semester=semesterName Score=score|gradeText"},
	"academic.semesters":      {"", "ID=id Semester=semesterCn|semesterEn|code Start=startDate End=endDate"},
	"ai.directory":            {"items", "ID=id Assistant=title Tags=tags Description=description"},
	"ai.tags":                 {"", "ID=id Tag=name"},
	"faculty.search":          {"items", "Name=name College=college|unit Rank=rank Homepage=homepage"},
	"help.categories":         {"categories", "ID=id Category=name Parent=parentId"},
	"help.search":             {"", "ID=id Title=title Summary=des|content"},
	"home.banners":            {"items", "ID=id Banner=title"},
	"home.favorites":          {"", "ID=id Service=name Description=description"},
	"home.navigation":         {"", "Entry=title Kind=kind AI=isAI"},
	"home.recommendations":    {"", "ID=id Service=name Description=description"},
	"home.recommended-guides": {"", "ID=id Guide=title"},
	"home.sections":           {"", "ID=id Section=title Visible=visible"},
	"home.search":             {"items", "ID=id Service=name Description=description"},
	"home.shortcuts":          {"", "ID=id Shortcut=name Description=description"},
	"home.topics":             {"", "ID=id Topic=name Description=description"},
	"home.topic-services":     {"", "ID=id Service=name Description=description"},
	"journal.cited":           {"records", "ID=id Title=titleZh|titleEn Year=year DOI=doi"},
	"journal.recommended":     {"records", "ID=id Title=titleZh|titleEn Year=year DOI=doi"},
	"journal.topics":          {"records", "ID=id Topic=titleZh|titleEn Articles=articleCount"},
	"learn.banners":           {"", "ID=id Caption=remark Link=targetUrl|imageUrl"},
	"learn.categories":        {"", "ID=id Category=name Parent=parentId Courses=courseCount"},
	"learn.courses":           {"rows", "ID=id Course=name Lecturer=lecturer Platform=platformName"},
	"learn.popular":           {"rows", "ID=id Video=name Lecturer=lecturer Views=viewCount"},
	"learn.recommended":       {"rows", "ID=id Course=name Lecturer=lecturer Platform=platformName"},
	"learn.zones":             {"", "ID=id Zone=name Courses=courseCount"},
	"my.messages":             {"items", "ID=id Message=title Published=publishedAt Read=read Summary=summary"},
	"news.congress-types":     {"items", "ID=id Number=number Category=name"},
	"news.notices":            {"items", "ID=id Notice=title Published=publishedAt Source=source"},
	"news.reports":            {"items", "ID=id Report=title Scheduled=scheduledAt Published=publishedAt"},
	"portal.releases":         {"", "Version=current_version|newversion Size=packagesize Notes=content"},
	"portal.versions":         {"items", "ID=id Version=title Published=publishedAt Summary=summary"},
	"teaching.departments":    {"", "ID=id Code=code Department=nameZh|nameEn"},
	"teaching.lessons":        {"", "ID=id Code=code Course=course.cn|course.en Schedule=dateTimePlaceText|dateTimePlacePersonText.cn"},
	"teaching.semesters":      {"", "ID=id Semester=nameZh|nameEn|code Start=start End=end"},
	"young.active":            {"items", "ID=id Activity=name Starts=start Deadline=registrationEnd Organizer=organizer"},
	"young.ended":             {"items", "ID=id Activity=name Starts=start Ends=end Organizer=organizer"},
}

func writeResult(w io.Writer, name string, value any) error {
	out := bufio.NewWriter(w)
	if view, ok := resultViews[name]; ok {
		if err := writeRecordView(out, value, view); err != nil {
			return err
		}
		return out.Flush()
	}

	switch result := value.(type) {
	case []core.HomeServiceGroup:
		var rows []map[string]any
		for _, group := range result {
			for _, service := range group.Services {
				rows = append(rows, map[string]any{"Category": group.Name, "ID": service.ID, "Service": service.Name, "Description": service.Description})
			}
		}
		writeRows(out, rows, "Category ID Service Description")
	case core.ServiceDirectory:
		writeNotes(out, result.Name)
		var rows []map[string]any
		for _, group := range result.Groups {
			for _, entry := range group.Entries {
				rows = append(rows, map[string]any{"Category": group.Name, "ID": entry.ID, "Service": entry.Name, "Description": entry.Description})
			}
		}
		writeRows(out, rows, "Category ID Service Description")
	case []core.HomeGuideProcesses:
		var rows []map[string]any
		for _, group := range result {
			for _, process := range group.Processes {
				rows = append(rows, map[string]any{"Category": group.Title, "ID": process.ID, "Guide": process.Title, "Description": process.Description})
			}
		}
		writeRows(out, rows, "Category ID Guide Description")
	case []core.LearningZoneCourses:
		var rows []map[string]any
		for _, zone := range result {
			for _, course := range zone.Courses {
				rows = append(rows, map[string]any{"Zone": zone.Name, "ID": course.ID, "Course": course.Name, "Lecturer": course.Lecturer})
			}
		}
		writeRows(out, rows, "Zone ID Course Lecturer")
	case core.HomeTopic:
		writeNotes(out, result.Name, fmt.Sprintf("ID %d", result.ID), result.Description)
	case core.NewsArticle:
		body := result.Text
		if body == "" {
			body = result.Summary
		}
		writeNotes(out, result.Title, result.Subtitle, result.PublishedAt, body)
	case core.HotNewsPage:
		dates := slices.Sorted(maps.Keys(result.ByDate))
		slices.Reverse(dates)
		var rows []map[string]any
		for _, date := range dates {
			for _, item := range result.ByDate[date] {
				rows = append(rows, map[string]any{"ID": item.ID, "Headline": item.Title, "Published": item.PublishedAt})
			}
		}
		writeRows(out, rows, "ID Headline Published")
	case core.PersonalCount:
		label := map[string]string{"my.applications": "Applications", "my.todos": "To-dos"}[name]
		_, _ = fmt.Fprintln(out, label, result.Count)
	case core.PersonalCalendarDay:
		writeNotes(out, result.Date, fmt.Sprintf("Schedule entries %d", result.Count))
	case core.CampusCardSummary:
		writeNotes(out, "Balance "+result.Balance, "Previous month "+result.PreviousMonthExpenses, "Pending top-ups "+result.PendingTopUps)
	case core.LibraryLoansSummary:
		writeNotes(out, fmt.Sprintf("Loans %d", result.Loans), fmt.Sprintf("Return reminders %d", result.Reminders))
	case core.CampusReservationSummary:
		writeNotes(out, fmt.Sprintf("Pending reservations %d", result.Pending), fmt.Sprintf("Previous month %d", result.PreviousMonth))
	case core.CampusBusSchedule:
		writeNotes(out, result.Category.Title, result.Category.Remarks)
		if result.ServerTime != "" {
			day := "Workday"
			if result.IsHoliday {
				day = "Holiday"
			}
			writeNotes(out, result.ServerTime+" · "+day+" timetable")
		}
		writeCampusBus(out, result.Directions)
	case core.ShuttleTimetable:
		writeShuttles(out, result.Periods)
	case core.FinanceShuttleSchedule:
		writeNotes(out, result.Group.Subtitle, result.Remarks)
		var rows []map[string]any
		for _, route := range result.Routes {
			for _, trip := range route.Trips {
				rows = append(rows, map[string]any{"From": route.From, "Via": route.Via, "To": route.To, "Trip": strings.Join(trip, " · ")})
			}
		}
		writeRows(out, rows, "From Via To Trip")
	case core.AcademicCalendar:
		writeNotes(out, result.Title)
		writePublishedTables(out, []core.PublishedTable{result.Calendar, result.Periods})
		writeNotes(out, result.Notes...)
	case core.WeeklyMeetings:
		writePublishedTables(out, result.Tables)
	case core.LibraryInfo:
		writePublishedTables(out, result.Tables)
		writeNotes(out, result.Notes)
	case []string:
		if len(result) == 0 {
			_, _ = fmt.Fprintln(out, "No results.")
		}
		writeNotes(out, result...)
	case core.ClassroomDay:
		writeRooms(out, result)
	case core.Weather:
		writeNotes(out, fmt.Sprintf("%s  %s  %.1f°C", result.Location.Name, result.Now.Text, result.Now.Temperature))
		for _, alert := range result.Alerts {
			writeNotes(out, alert.Title, alert.Description)
		}
		if len(result.Forecasts) > 0 {
			if err := writeRecordView(out, result.Forecasts, resultView{"", "Date=date Day=text_day Night=text_night High=high Low=low"}); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("no text view for %s", name)
	}
	return out.Flush()
}

func writeRecordView(w io.Writer, value any, view resultView) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("prepare portal results: %w", err)
	}
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return fmt.Errorf("read portal results: %w", err)
	}
	var listing map[string]any
	if view.rows != "" {
		obj, _ := decoded.(map[string]any)
		listing = obj
		if unread, ok := obj["unread"]; ok {
			_, _ = fmt.Fprintln(w, "Unread", unread)
		}
		decoded = obj[view.rows]
	}
	items, _ := decoded.([]any)
	fields := strings.Fields(view.columns)
	cols := make([]output.Column, len(fields))
	rows := make([]map[string]any, 0, len(items))
	for i, field := range fields {
		label, _, _ := strings.Cut(field, "=")
		cols[i] = output.Column{Header: label, Key: label}
	}
	for _, item := range items {
		obj, _ := item.(map[string]any)
		row := make(map[string]any, len(fields))
		for i, field := range fields {
			_, keys, _ := strings.Cut(field, "=")
			for _, key := range strings.Split(keys, "|") {
				cell := cleanCell(output.Resolve(obj, key))
				if cell != nil && cell != "" {
					row[cols[i].Key] = cell
					break
				}
			}
		}
		rows = append(rows, row)
	}
	output.TableTo(w, rows, cols, "No results.")
	if total, ok := listing["total"].(json.Number); ok {
		if page, ok := listing["page"].(json.Number); ok {
			_, _ = fmt.Fprintf(w, "Page %s · %d shown of %s\n", page, len(rows), total)
		} else if total.String() != fmt.Sprint(len(rows)) {
			_, _ = fmt.Fprintf(w, "%d shown of %s\n", len(rows), total)
		}
	}
	return nil
}

func writeRows(w io.Writer, rows []map[string]any, headings string) {
	var cols []output.Column
	for _, heading := range strings.Fields(headings) {
		cols = append(cols, output.Column{Header: heading, Key: heading})
	}
	for _, row := range rows {
		for key, cell := range row {
			row[key] = cleanCell(cell)
		}
	}
	output.TableTo(w, rows, cols, "No results.")
}

func cleanCell(cell any) any {
	switch val := cell.(type) {
	case string:
		return strings.Join(strings.Fields(cleanText(val)), " ")
	case []any:
		parts := make([]string, 0, len(val))
		for _, item := range val {
			if str, ok := item.(string); ok {
				parts = append(parts, str)
			}
		}
		return strings.Join(strings.Fields(cleanText(strings.Join(parts, ", "))), " ")
	case map[string]any:
		return nil
	default:
		return cell
	}
}

func cleanText(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r == '\t' || r == '\r' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, ansi.Strip(text))
}

func writeNotes(w io.Writer, notes ...string) {
	for _, note := range notes {
		if text := strings.TrimSpace(cleanText(note)); text != "" {
			_, _ = fmt.Fprintln(w, text)
		}
	}
}

func writeCampusBus(w io.Writer, directions []core.BusScheduleDirection) {
	var rows []map[string]any
	for _, direction := range directions {
		for _, day := range []struct {
			label string
			trips []core.BusDeparture
		}{{"Workday", direction.WorkdayTrips}, {"Holiday", direction.HolidayTrips}} {
			for _, trip := range day.trips {
				mode := "Shuttle"
				if trip.IsBus == 1 {
					mode = "Public bus"
				}
				rows = append(rows, map[string]any{"From": direction.From, "Via": direction.Via, "To": direction.To, "Day": day.label, "Time": trip.Time, "Mode": mode, "Notes": trip.Remarks})
			}
		}
	}
	writeRows(w, rows, "From Via To Day Time Mode Notes")
}

func writeShuttles(w io.Writer, periods []core.ShuttlePeriod) {
	var rows []map[string]any
	for _, period := range periods {
		for _, route := range period.Routes {
			label := route.Title
			if label == "" {
				label = route.Direction
			}
			for _, trip := range route.Trips {
				var times []string
				for _, cell := range trip.Columns {
					time := cell.Time
					if cell.Starred {
						time += "*"
					}
					if cell.Label != "" {
						time = cell.Label + " " + time
					}
					times = append(times, time)
				}
				rows = append(rows, map[string]any{"Day": period.DayType, "Route": label, "Stops": strings.Join(times, " · "), "Notes": trip.Remarks})
			}
		}
	}
	writeRows(w, rows, "Day Route Stops Notes")
}

func writePublishedTables(w io.Writer, tables []core.PublishedTable) {
	shown := false
	for _, table := range tables {
		if len(table.Rows) == 0 {
			continue
		}
		shown = true
		writeNotes(w, table.Caption)
		for _, row := range table.Rows {
			cells := make([]string, 0, len(row))
			for _, cell := range row {
				cells = append(cells, strings.Join(strings.Fields(cleanText(cell.Text)), " "))
			}
			_, _ = fmt.Fprintln(w, strings.Join(cells, "  │  "))
		}
	}
	if !shown {
		_, _ = fmt.Fprintln(w, "No results.")
	}
}

func writeRooms(w io.Writer, result core.ClassroomDay) {
	writeNotes(w, result.Date)
	slots := result.Timetable
	var rows []map[string]any
	for _, group := range []struct {
		label string
		slots []core.RoomSlot
	}{
		{"Class", slots.Lessons},
		{"Temporary class", slots.TempLessons},
		{"Reservation", slots.Occupancy},
		{"Exam", slots.Exams},
		{"Makeup exam", slots.MakeupExams},
		{"Temporary exam", slots.TempExams},
	} {
		for _, slot := range group.slots {
			rows = append(rows, map[string]any{"Building": slot.BuildingCode, "Room": slot.ClassroomName, "Start": slot.Start, "End": slot.End, "Use": group.label, "Course": slot.CourseName})
		}
	}
	writeRows(w, rows, "Building Room Start End Use Course")
}

package school

import (
	"fmt"
	"strings"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
	schoolsync "github.com/Life-USTC/client-core/school/sync"
)

func printCurriculumSync(result schoolsync.CurriculumResult) error {
	if output.IsJSON() {
		return output.JSON(result)
	}
	title := "Calendar Subscription Sync"
	pairs := []output.KVPair{
		{Key: "Action", Value: "Add matching sections to the calendar"},
		{Key: "Matched Sections", Value: len(result.SectionIDs)},
		{Key: "Skipped Semesters", Value: len(result.Skipped)},
	}
	if result.DryRun {
		title = "Calendar Subscription Preview"
		pairs = append(pairs, output.KVPair{Key: "Changes Made", Value: "None"})
	}
	output.WrappedKV(pairs, title)
	for _, term := range result.SemesterResults {
		schoolSemester, _ := term["semester"].(ustcschool.Semester)
		lifeSemester, _ := term["lifeSemester"].(map[string]any)
		unmatched, _ := term["unmatchedCodes"].([]any)
		pairs := []output.KVPair{
			{Key: "Program", Value: term["program"]},
			{Key: "School Semester", Value: schoolSemesterLabel(schoolSemester)},
			{Key: "Life@USTC Semester", Value: catalogSemesterLabel(lifeSemester, "")},
			{Key: "Matched Sections", Value: len(cmdutil.RowsFromAny(term["sections"]))},
		}
		if len(unmatched) > 0 {
			pairs = append(pairs, output.KVPair{Key: "Unmatched Codes", Value: unmatched})
		}
		output.WrappedKV(pairs, "Semester Match")
	}
	for _, term := range result.Skipped {
		schoolSemester, _ := term["semester"].(ustcschool.Semester)
		output.WrappedKV([]output.KVPair{
			{Key: "Program", Value: term["program"]},
			{Key: "School Semester", Value: schoolSemesterLabel(schoolSemester)},
			{Key: "Reason", Value: term["reason"]},
		}, "Skipped Semester")
	}
	rows := cmdutil.RowsFromAny(result.Sections)
	return output.OutputListWithFallback(result, rows, []output.Column{
		{Key: "id", Header: "Section ID"},
		{Key: "code", Header: "Code"},
		{Key: "course.nameCn", Header: "Course"},
		{Key: "title", Header: "Title"},
		{Key: "semester.nameCn", Header: "Semester"},
	}, 0, 0, func() {
		for _, row := range rows {
			course, _ := row["course"].(map[string]any)
			semester, _ := row["semester"].(map[string]any)
			output.WrappedKV([]output.KVPair{
				{Key: "Section", Value: withID(anyString(row["code"]), anyString(row["id"]), "ID")},
				{Key: "Course", Value: course["nameCn"], SkipEmpty: true},
				{Key: "Title", Value: row["title"], SkipEmpty: true},
				{Key: "Semester", Value: catalogSemesterLabel(semester, anyString(row["semesterId"]))},
			}, "")
		}
	})
}

func printHomeworkSync(result schoolsync.HomeworkResult) error {
	if output.IsJSON() {
		return output.JSON(result)
	}
	title, creations, completions := "Homework Sync", "Created", "Completion Updates"
	if result.DryRun {
		title, creations, completions = "Homework Sync Preview", "Would Create", "Would Update Completion"
	}
	sources := result.Results
	if len(sources) == 0 {
		sources = []schoolsync.HomeworkResult{result}
	}
	var programs []string
	for _, source := range sources {
		programs = append(programs, string(source.Program))
	}
	pairs := []output.KVPair{
		{Key: "Programs", Value: strings.Join(programs, ", ")},
		{Key: "School Homework", Value: len(result.SchoolHomework)},
		{Key: creations, Value: len(result.Created)},
		{Key: completions, Value: len(result.CompletionUpdated)},
		{Key: "Matched Existing", Value: len(result.Matched)},
		{Key: "Unmatched", Value: len(result.Unmatched)},
	}
	if result.DryRun {
		pairs = append(pairs, output.KVPair{Key: "Changes Made", Value: "None"})
	}
	output.WrappedKV(pairs, title)
	rows := homeworkSyncRows(result)
	columns := []output.Column{
		{Key: "action", Header: "Action"},
		{Key: "title", Header: "Title"},
		{Key: "course", Header: "Course"},
		{Key: "section", Header: "Section"},
		{Key: "semester", Header: "Life@USTC Semester"},
		{Key: "due", Header: "Due"},
		{Key: "completion", Header: "Completion"},
		{Key: "reason", Header: "Reason"},
	}
	return output.OutputListWithFallback(result, rows, columns, len(rows), 0, func() {
		for _, row := range rows {
			var pairs []output.KVPair
			for _, column := range columns {
				pairs = append(pairs, output.KVPair{Key: column.Header, Value: row[column.Key], SkipEmpty: true})
			}
			output.WrappedKV(pairs, "")
			_, _ = fmt.Fprintln(output.Writer())
		}
	})
}

func homeworkSyncRows(result schoolsync.HomeworkResult) []map[string]any {
	var rows []map[string]any
	for _, group := range [][]schoolsync.HomeworkItemResult{result.Created, result.Matched, result.Unmatched, result.Skipped} {
		for _, item := range group {
			action := item.Action
			if result.DryRun && action == "created" {
				action = "Would create"
			}
			var section, semester string
			if len(item.Section) > 0 {
				section = withID(anyString(item.Section["code"]), anyString(item.Section["id"]), "ID")
				term, _ := item.Section["semester"].(map[string]any)
				semester = catalogSemesterLabel(term, anyString(item.Section["semesterId"]))
			}
			rows = append(rows, map[string]any{
				"action": action, "title": item.SchoolHomework.Title, "course": item.SchoolHomework.CourseName,
				"section": section, "semester": semester, "due": item.SchoolHomework.EndAt,
				"completion": homeworkCompletionLabel(item, result.DryRun), "reason": item.Reason,
			})
		}
	}
	return rows
}

func homeworkCompletionLabel(item schoolsync.HomeworkItemResult, preview bool) string {
	if !item.CompletionKnown {
		return "Unchanged"
	}
	label := "Incomplete"
	if item.Completion {
		label = "Complete"
	}
	if preview {
		return "Set " + strings.ToLower(label)
	}
	return label
}

func schoolSemesterLabel(semester ustcschool.Semester) string {
	id := ""
	if semester.ID > 0 {
		id = fmt.Sprint(semester.ID)
	}
	return withID(semester.Name(), id, "school ID")
}

func catalogSemesterLabel(semester map[string]any, fallbackID string) string {
	name := firstNonEmpty(anyString(semester["nameCn"]), anyString(semester["nameEn"]), anyString(semester["code"]))
	id := anyString(semester["id"])
	if id == "" || id == "0" {
		id = fallbackID
	}
	return withID(name, id, "internal ID")
}

func withID(name, id, label string) string {
	if name == "" {
		if id == "" || id == "0" {
			return "Unknown"
		}
		return label + " " + id
	}
	if id == "" || id == "0" {
		return name
	}
	return fmt.Sprintf("%s (%s %s)", name, label, id)
}

package school

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
	schoolsync "github.com/Life-USTC/client-core/school/sync"
)

type authFlags struct {
	username      string
	password      string
	totp          string
	undergraduate bool
	graduate      bool
}

var schoolDebug bool

type schoolSyncSource = schoolsync.Source

func NewCmdSchool() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "school",
		Short: "Read data from official USTC sites",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.PersistentFlags().BoolVar(&schoolDebug, "debug", false, "Print school fetch and sync timing details to stderr")

	cmd.AddCommand(
		newCmdSchoolSemesters(),
		newCmdSchoolCurriculum(),
		newCmdSchoolExam(),
		newCmdSchoolScore(),
		newCmdSchoolHomework(),
		newCmdSchoolSync(),
	)

	return cmd
}

func newCmdSchoolSemesters() *cobra.Command {
	var auth authFlags

	cmd := &cobra.Command{
		Use:   "semesters",
		Short: "List semesters from official USTC systems",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school semesters")()
			client, err := newSchoolClient(auth)
			if err != nil {
				return err
			}
			semesters, err := client.FetchSemesters(cmd.Context())
			if err != nil {
				return err
			}

			rows := make([]map[string]any, 0, len(semesters))
			for _, semester := range semesters {
				rows = append(rows, map[string]any{
					"id":        semester.ID,
					"code":      semester.Code,
					"name":      semester.Name(),
					"startDate": semester.StartDate,
					"endDate":   semester.EndDate,
					"isCurrent": semester.IsLast,
				})
			}

			return output.OutputList(
				semesters,
				rows,
				[]output.Column{
					{Key: "id", Header: "ID"},
					{Key: "code", Header: "Code"},
					{Key: "name", Header: "Semester"},
					{Key: "startDate", Header: "Start"},
					{Key: "endDate", Header: "End"},
					{Key: "isCurrent", Header: "Current"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	return cmd
}

func newCmdSchoolCurriculum() *cobra.Command {
	var auth authFlags
	var semesterID int

	cmd := &cobra.Command{
		Use:   "curriculum",
		Short: "Read your current USTC curriculum from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school curriculum")()
			client, err := newSchoolClient(auth)
			if err != nil {
				return err
			}
			semester, items, err := client.FetchCurriculum(cmd.Context(), semesterID)
			if err != nil {
				return err
			}

			rows := make([]map[string]any, 0, len(items))
			for _, item := range items {
				rows = append(rows, map[string]any{
					"lessonCode": item.LessonCode,
					"courseCode": item.CourseCode,
					"course":     item.CourseName,
					"credits":    item.Credits,
					"teachers":   item.TeacherList(),
					"schedule":   item.Schedule,
				})
			}

			if !output.IsJSON() {
				output.KVWithTitle([]output.KVPair{
					{Key: "ID", Value: semester.ID},
					{Key: "Name", Value: semester.Name()},
					{Key: "Code", Value: semester.Code, SkipEmpty: true},
				}, "Semester")
			}

			return output.OutputList(
				map[string]any{"semester": semester, "items": items},
				rows,
				[]output.Column{
					{Key: "lessonCode", Header: "Lesson Code"},
					{Key: "courseCode", Header: "Course Code"},
					{Key: "course", Header: "Course"},
					{Key: "credits", Header: "Credits"},
					{Key: "teachers", Header: "Teachers"},
					{Key: "schedule", Header: "Schedule"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().IntVar(&semesterID, "semester-id", 0, "Catalog semester ID (defaults to current semester)")
	return cmd
}

func newCmdSchoolExam() *cobra.Command {
	var auth authFlags
	var semesterID int

	cmd := &cobra.Command{
		Use:   "exam",
		Short: "Read your exam arrangements from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school exam")()
			client, err := newSchoolClient(auth)
			if err != nil {
				return err
			}
			items, err := client.FetchExams(cmd.Context(), semesterID)
			if err != nil {
				return err
			}

			rows := make([]map[string]any, 0, len(items))
			for _, item := range items {
				rows = append(rows, map[string]any{
					"course":     item.CourseName,
					"lessonCode": item.LessonCode,
					"type":       item.ExamType,
					"datetime":   item.DateTime,
					"location":   item.Location,
					"seat":       item.Seat,
					"status":     item.Status,
				})
			}

			return output.OutputList(
				items,
				rows,
				[]output.Column{
					{Key: "course", Header: "Course"},
					{Key: "lessonCode", Header: "Lesson Code"},
					{Key: "type", Header: "Type"},
					{Key: "datetime", Header: "Date / Time"},
					{Key: "location", Header: "Location"},
					{Key: "seat", Header: "Seat"},
					{Key: "status", Header: "Status"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().IntVar(&semesterID, "semester-id", 0, "Graduate semester ID (defaults to current semester)")
	return cmd
}

func newCmdSchoolScore() *cobra.Command {
	var auth authFlags

	cmd := &cobra.Command{
		Use:   "score",
		Short: "Read your scores from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school score")()
			client, err := newSchoolClient(auth)
			if err != nil {
				return err
			}
			report, err := client.FetchScores(cmd.Context())
			if err != nil {
				return err
			}

			rows := make([]map[string]any, 0, len(report.Items))
			for _, item := range report.Items {
				rows = append(rows, map[string]any{
					"semester":   firstNonEmpty(item.SemesterName, strconv.Itoa(item.SemesterID)),
					"lessonCode": item.LessonCode,
					"courseCode": item.CourseCode,
					"course":     item.CourseName,
					"credits":    item.Credits,
					"gp":         item.GradePoint,
					"score":      item.Score,
					"gradeText":  item.GradeText,
				})
			}

			if !output.IsJSON() && len(report.Summary) > 0 {
				var summary map[string]any
				if err := json.Unmarshal(report.Summary, &summary); err == nil {
					pairs := make([]output.KVPair, 0, len(summary))
					for key, value := range summary {
						pairs = append(pairs, output.KVPair{Key: key, Value: value, SkipEmpty: true})
					}
					output.KVWithTitle(pairs, "Summary")
				}
			}

			return output.OutputList(
				report,
				rows,
				[]output.Column{
					{Key: "semester", Header: "Semester"},
					{Key: "lessonCode", Header: "Lesson Code"},
					{Key: "courseCode", Header: "Course Code"},
					{Key: "course", Header: "Course"},
					{Key: "credits", Header: "Credits"},
					{Key: "gp", Header: "GP"},
					{Key: "score", Header: "Score"},
					{Key: "gradeText", Header: "Detail"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	return cmd
}

func newCmdSchoolHomework() *cobra.Command {
	var auth authFlags

	cmd := &cobra.Command{
		Use:   "homework [command]",
		Short: "Read Blackboard homework and calendar items",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school homework")()
			client, err := newSchoolClient(auth)
			if err != nil {
				return err
			}
			items, err := client.FetchHomework(cmd.Context())
			if err != nil {
				return err
			}

			rows := make([]map[string]any, 0, len(items))
			for _, item := range items {
				rows = append(rows, map[string]any{
					"course":     item.CourseName,
					"lessonCode": item.LessonCode,
					"title":      item.Title,
					"startAt":    item.StartAt,
					"endAt":      item.EndAt,
					"status":     item.Status,
				})
			}

			return output.OutputList(
				items,
				rows,
				[]output.Column{
					{Key: "course", Header: "Course"},
					{Key: "lessonCode", Header: "Lesson Code"},
					{Key: "title", Header: "Title"},
					{Key: "startAt", Header: "Start"},
					{Key: "endAt", Header: "End"},
					{Key: "status", Header: "Status"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.AddCommand(newCmdSchoolHomeworkSync())
	return cmd
}

func newCmdSchoolHomeworkSync() *cobra.Command {
	var auth authFlags
	var allPrograms bool
	var semesterID int
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Sync school homework to Life@USTC",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school homework sync")()
			if allPrograms && semesterID != 0 {
				return fmt.Errorf("--semester-id cannot be used with --all-programs")
			}
			var sources []schoolSyncSource
			if err := withDebugStep("resolve school sync sources", func() error {
				var err error
				sources, err = newSchoolSyncSources(auth, allPrograms)
				return err
			}); err != nil {
				return err
			}
			var apiClient *api.TypedClient
			if err := withDebugStep("create Life@USTC API client", func() error {
				var err error
				apiClient, err = api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
				return err
			}); err != nil {
				return err
			}
			result, err := schoolsync.New(apiClient.Client, schoolClientOptions().DebugLog).Homework(cmd.Context(), sources, semesterID, dryRun)
			if err != nil {
				return err
			}

			if output.IsJSON() {
				return output.JSON(result)
			}

			output.KVWithTitle([]output.KVPair{
				{Key: "Programs", Value: strings.Join(homeworkSyncPrograms(result), ", ")},
				{Key: "School Homework", Value: len(result.SchoolHomework)},
				{Key: "Created", Value: len(result.Created)},
				{Key: "Matched", Value: len(result.Matched)},
				{Key: "Unmatched", Value: len(result.Unmatched)},
				{Key: "Dry Run", Value: dryRun},
			}, "Homework Sync")

			rows := homeworkSyncRows(result)
			return output.OutputList(result, rows, []output.Column{
				{Key: "action", Header: "Action"},
				{Key: "course", Header: "Course"},
				{Key: "title", Header: "Title"},
				{Key: "due", Header: "Due"},
				{Key: "section", Header: "Section"},
				{Key: "completion", Header: "Done"},
			}, len(rows), 0)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().BoolVar(&allPrograms, "all-programs", false, "Sync undergraduate and graduate homework in one run")
	cmd.Flags().IntVar(&semesterID, "semester-id", 0, "Catalog semester ID (defaults to current semester)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Preview without creating homework or updating completion")
	return cmd
}

func newCmdSchoolSync() *cobra.Command {
	var auth authFlags
	var allPrograms bool
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "sync",
		Short: "One-way sync all school lessons to Life@USTC",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school section sync")()
			sources, err := newSchoolSyncSources(auth, allPrograms)
			if err != nil {
				return err
			}
			apiClient, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			result, err := schoolsync.New(apiClient.Client, schoolClientOptions().DebugLog).Curriculum(cmd.Context(), sources, dryRun)
			if err != nil {
				return err
			}

			if output.IsJSON() {
				return output.JSON(result)
			}

			output.KVWithTitle([]output.KVPair{
				{Key: "School Semesters", Value: len(result.Curricula)},
				{Key: "Skipped Semesters", Value: len(result.Skipped)},
				{Key: "Lesson Code Count", Value: len(result.Codes)},
				{Key: "Matched Sections", Value: len(result.SectionIDs)},
				{Key: "All Programs", Value: allPrograms},
				{Key: "Dry Run", Value: dryRun},
			}, "Sync")

			if len(result.UnmatchedCodes) > 0 {
				output.KVWithTitle([]output.KVPair{{Key: "Codes", Value: result.UnmatchedCodes, SkipEmpty: true}}, "Unmatched Codes")
			}

			rows := cmdutil.RowsFromAny(result.Sections)
			return output.OutputList(
				result.Sections,
				rows,
				[]output.Column{
					{Key: "id", Header: "ID"},
					{Key: "code", Header: "Code"},
					{Key: "course.nameCn", Header: "Course"},
					{Key: "title", Header: "Title"},
					{Key: "semester.nameCn", Header: "Semester"},
				},
				0,
				0,
			)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().BoolVar(&allPrograms, "all-programs", false, "Sync undergraduate and graduate lessons in one subscription update")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Crawl and match without updating Life@USTC calendar subscriptions")
	return cmd
}

func addAuthFlags(cmd *cobra.Command, auth *authFlags) {
	cmd.Flags().StringVar(&auth.username, "username", "", "USTC passport username (env: PASSPORT_UNDERGRADUATE_USERNAME or PASSPORT_GRADUATE_USERNAME)")
	cmd.Flags().StringVar(&auth.password, "password", "", "USTC passport password (env: PASSPORT_PASSWORD)")
	cmd.Flags().StringVar(&auth.totp, "totp", "", "Optional TOTP source for school challenges (env: PASSPORT_TOTP); Chrome or Chromium is used when required (optional executable: LIFE_USTC_CHROME)")
	cmd.Flags().BoolVar(&auth.undergraduate, "undergraduate", false, "Use undergraduate-system credentials and endpoints")
	cmd.Flags().BoolVar(&auth.graduate, "graduate", false, "Use graduate-system credentials and endpoints")
}

func debugLog(format string, args ...any) {
	if !schoolDebug {
		return
	}
	fmt.Fprintf(os.Stderr, "[school debug] "+format+"\n", args...)
}

func debugStep(name string) func() {
	if !schoolDebug {
		return func() {}
	}
	start := time.Now()
	debugLog("start %s", name)
	return func() {
		debugLog("done %s (%s)", name, time.Since(start).Round(time.Millisecond))
	}
}

func withDebugStep(name string, fn func() error) error {
	done := debugStep(name)
	defer done()
	return fn()
}

func schoolClientOptions() ustcschool.Options {
	if schoolDebug {
		return ustcschool.Options{DebugLog: debugLog}
	}
	return ustcschool.Options{}
}

func newSchoolClient(auth authFlags) (*ustcschool.Client, error) {
	programs, err := selectSchoolPrograms(auth, false)
	if err != nil {
		return nil, err
	}
	if len(programs) != 1 {
		return nil, fmt.Errorf("this command reads one school program at a time; use --undergraduate or --graduate")
	}
	program := programs[0]

	creds, err := ustcschool.ResolveCredentialsForProgram(program, auth.username, auth.password, auth.totp)
	if err != nil {
		return nil, err
	}
	return ustcschool.NewClientWithOptions(creds, program, schoolClientOptions()), nil
}

func newSchoolSyncSources(auth authFlags, allPrograms bool) ([]schoolSyncSource, error) {
	programs, err := selectSchoolPrograms(auth, allPrograms)
	if err != nil {
		return nil, err
	}

	sources := make([]schoolSyncSource, 0, len(programs))
	for _, program := range programs {
		creds, err := ustcschool.ResolveCredentialsForProgram(program, auth.username, auth.password, auth.totp)
		if err != nil {
			return nil, err
		}
		sources = append(sources, schoolSyncSource{
			Program: program,
			Client:  ustcschool.NewClientWithOptions(creds, program, schoolClientOptions()),
		})
	}
	return sources, nil
}

func selectSchoolPrograms(auth authFlags, allPrograms bool) ([]ustcschool.Program, error) {
	if allPrograms {
		return []ustcschool.Program{ustcschool.ProgramUndergraduate, ustcschool.ProgramGraduate}, nil
	}
	if auth.undergraduate && auth.graduate {
		return []ustcschool.Program{ustcschool.ProgramUndergraduate, ustcschool.ProgramGraduate}, nil
	}
	if auth.undergraduate {
		return []ustcschool.Program{ustcschool.ProgramUndergraduate}, nil
	}
	if auth.graduate {
		return []ustcschool.Program{ustcschool.ProgramGraduate}, nil
	}
	if programs, err := configuredSchoolPrograms(); err != nil {
		return nil, err
	} else if len(programs) > 0 {
		return programs, nil
	}
	if programs := ustcschool.DetectCredentialPrograms(); len(programs) > 0 {
		return programs, nil
	}
	return []ustcschool.Program{ustcschool.ProgramUndergraduate}, nil
}

func configuredSchoolPrograms() ([]ustcschool.Program, error) {
	values := config.GetSchoolPrograms()
	programs := make([]ustcschool.Program, 0, len(values))
	seen := map[ustcschool.Program]struct{}{}
	for _, value := range values {
		var program ustcschool.Program
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "", "none":
			continue
		case "undergrad", "undergraduate":
			program = ustcschool.ProgramUndergraduate
		case "grad", "graduate":
			program = ustcschool.ProgramGraduate
		default:
			return nil, fmt.Errorf("invalid configured school program %q; run `life-ustc config set-school-programs undergraduate,graduate`", value)
		}
		if _, ok := seen[program]; ok {
			continue
		}
		seen[program] = struct{}{}
		programs = append(programs, program)
	}
	return programs, nil
}

func homeworkSyncRows(result schoolsync.HomeworkResult) []map[string]any {
	var rows []map[string]any
	for _, group := range [][]schoolsync.HomeworkItemResult{result.Created, result.Matched, result.Unmatched, result.Skipped} {
		for _, item := range group {
			rows = append(rows, map[string]any{
				"action":     item.Action,
				"course":     item.SchoolHomework.CourseName,
				"title":      item.SchoolHomework.Title,
				"due":        item.SchoolHomework.EndAt,
				"section":    anyString(item.Section["code"]),
				"completion": item.Completion,
				"reason":     item.Reason,
			})
		}
	}
	return rows
}

func anyString(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func homeworkSyncPrograms(result schoolsync.HomeworkResult) []string {
	if len(result.Results) == 0 {
		return []string{string(result.Program)}
	}
	programs := make([]string, 0, len(result.Results))
	for _, source := range result.Results {
		if source.Program != "" {
			programs = append(programs, string(source.Program))
		}
	}
	return programs
}

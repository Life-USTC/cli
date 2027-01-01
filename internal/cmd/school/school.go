package school

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/portal"
	"github.com/Life-USTC/CLI/internal/output"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
	coreschool "github.com/Life-USTC/client-core/school"
	schoolsync "github.com/Life-USTC/client-core/school/sync"
)

var schoolDebug bool

type schoolSyncSource = schoolsync.Source
type syncSources func(context.Context, authFlags, bool) ([]schoolSyncSource, error)

type syncMode struct {
	dryRun bool
	apply  bool
}

func (m syncMode) preview() bool { return m.dryRun || !m.apply }

func (m *syncMode) addFlags(cmd *cobra.Command, defaultApply bool, previewHelp string) {
	cmd.Flags().BoolVar(&m.dryRun, "dry-run", false, previewHelp)
	modeHelp := "Preview by default. Add --apply to write changes."
	if defaultApply {
		modeHelp = "This command writes by default. Use --dry-run or --apply=false to preview."
	}
	cmd.Long = cmd.Short + ". " + modeHelp
	cmd.Flags().BoolVar(&m.apply, "apply", defaultApply, "Apply changes to Life@USTC")
	cmd.MarkFlagsMutuallyExclusive("apply", "dry-run")
}

// NewCmdSync creates the entry point for importing school data into Life@USTC.
// Its commands preview until the caller explicitly supplies --apply.
func NewCmdSync() *cobra.Command {
	return newCmdSync(newSchoolSyncSources)
}

func newCmdSync(resolveSources syncSources) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sync <command>",
		Short: "Preview or apply school imports to Life@USTC",
		Long:  "Sync your school curriculum or homework to Life@USTC. First sign in to Life@USTC with account login. Choose --auth portal to use a campus portal login, or --auth passport for Passport credentials. Add --apply on the chosen subcommand to write changes.",
		Example: `  life-ustc sync curriculum --auth portal
  life-ustc sync homework --auth portal --apply`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.PersistentFlags().BoolVar(&schoolDebug, "debug", false, "Print school fetch and sync timing details to stderr")
	cmd.AddCommand(
		newCurriculumSyncCommand(resolveSources, "curriculum", false),
		newHomeworkSyncCommand(resolveSources, "homework", false),
	)
	return cmd
}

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
		newCmdSchoolSync(newSchoolSyncSources),
	)

	return cmd
}

func newCmdSchoolSemesters() *cobra.Command {
	auth := authFlags{preferPassportFile: true}

	cmd := &cobra.Command{
		Use:   "semesters",
		Short: "List semesters from official USTC systems",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school semesters")()
			client, err := newSchoolClient(cmd.Context(), auth)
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
	auth := authFlags{preferPassportFile: true}
	var semesterID int

	cmd := &cobra.Command{
		Use:   "curriculum",
		Short: "Read your current USTC curriculum from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school curriculum")()
			client, err := newSchoolClient(cmd.Context(), auth)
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
				coreschool.Curriculum{Semester: semester, Items: items},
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
	auth := authFlags{preferPassportFile: true}
	var semesterID int

	cmd := &cobra.Command{
		Use:   "exam",
		Short: "Read your exam arrangements from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school exam")()
			client, err := newSchoolClient(cmd.Context(), auth)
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
	auth := authFlags{preferPassportFile: true}

	cmd := &cobra.Command{
		Use:   "score",
		Short: "Read your scores from jw.ustc.edu.cn",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school score")()
			client, err := newSchoolClient(cmd.Context(), auth)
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
	auth := authFlags{preferPassportFile: true}

	cmd := &cobra.Command{
		Use:   "homework [command]",
		Short: "Read Blackboard homework and calendar items",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school homework")()
			client, err := newSchoolClient(cmd.Context(), auth)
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
	cmd.AddCommand(newCmdSchoolHomeworkSync(newSchoolSyncSources))
	return cmd
}

func newCmdSchoolHomeworkSync(resolveSources syncSources) *cobra.Command {
	return newHomeworkSyncCommand(resolveSources, "sync", true)
}

func newHomeworkSyncCommand(resolveSources syncSources, name string, legacy bool) *cobra.Command {
	auth := authFlags{preferPassportFile: legacy}
	var allPrograms bool
	var semesterID int
	var mode syncMode

	cmd := &cobra.Command{
		Use:   name,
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
				sources, err = resolveSources(cmd.Context(), auth, allPrograms)
				return err
			}); err != nil {
				return err
			}
			if len(sources) > 1 && semesterID != 0 {
				return fmt.Errorf("--semester-id requires a single school program")
			}
			var apiClient *api.TypedClient
			if err := withDebugStep("create Life@USTC API client", func() error {
				var err error
				apiClient, err = api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
				return err
			}); err != nil {
				return err
			}
			result, err := schoolsync.New(apiClient.Client, schoolClientOptions().DebugLog).Homework(cmd.Context(), sources, semesterID, mode.preview())
			if err != nil {
				return err
			}
			return printHomeworkSync(result)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().BoolVar(&allPrograms, "all-programs", false, "Sync undergraduate and graduate homework using Passport credentials")
	cmd.Flags().IntVar(&semesterID, "semester-id", 0, "School semester ID for course-name fallback matches only")
	mode.addFlags(cmd, legacy, "Preview without creating homework or updating completion")
	cmd.Long += "\nOther members of the section may see newly created homework."
	return cmd
}

func newCmdSchoolSync(resolveSources syncSources) *cobra.Command {
	return newCurriculumSyncCommand(resolveSources, "sync", true)
}

func newCurriculumSyncCommand(resolveSources syncSources, name string, legacy bool) *cobra.Command {
	auth := authFlags{preferPassportFile: legacy}
	var allPrograms bool
	var mode syncMode

	cmd := &cobra.Command{
		Use:   name,
		Short: "One-way sync all school lessons to Life@USTC",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			defer debugStep("school section sync")()
			sources, err := resolveSources(cmd.Context(), auth, allPrograms)
			if err != nil {
				return err
			}
			apiClient, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			result, err := schoolsync.New(apiClient.Client, schoolClientOptions().DebugLog).Curriculum(cmd.Context(), sources, mode.preview())
			if err != nil {
				return err
			}
			return printCurriculumSync(result)
		},
	}

	addAuthFlags(cmd, &auth)
	cmd.Flags().BoolVar(&allPrograms, "all-programs", false, "Sync undergraduate and graduate lessons using Passport credentials")
	mode.addFlags(cmd, legacy, "Crawl and match without updating Life@USTC calendar subscriptions")
	return cmd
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

func newSchoolClient(ctx context.Context, auth authFlags) (*ustcschool.Client, error) {
	selected, err := resolveSchoolAuthorization(ctx, auth, false, true, portal.LoadSchoolGrant)
	if err != nil {
		return nil, err
	}
	account := selected[0]
	return ustcschool.NewClientWithOptions(account.credentials, account.program, schoolClientOptions()), nil
}

func newSchoolSyncSources(ctx context.Context, auth authFlags, allPrograms bool) ([]schoolSyncSource, error) {
	selected, err := resolveSchoolAuthorization(ctx, auth, allPrograms, false, portal.LoadSchoolGrant)
	if err != nil {
		return nil, err
	}
	sources := make([]schoolSyncSource, 0, len(selected))
	for _, account := range selected {
		sources = append(sources, schoolSyncSource{
			Program: account.program,
			Client:  ustcschool.NewClientWithOptions(account.credentials, account.program, schoolClientOptions()),
		})
	}
	return sources, nil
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

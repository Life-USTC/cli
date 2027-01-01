package school

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
	"github.com/spf13/cobra"
)

type syncFixtureSchool struct{}

func (syncFixtureSchool) FetchSemesters(context.Context) ([]ustcschool.Semester, error) {
	return []ustcschool.Semester{
		{ID: 20252, SemesterCn: "2026年春季学期"},
		{ID: 20253, SemesterCn: "2026年夏季学期"},
	}, nil
}

func (syncFixtureSchool) FetchCurriculum(_ context.Context, id int) (ustcschool.Semester, []ustcschool.CurriculumItem, error) {
	if id == 20253 {
		return ustcschool.Semester{ID: id, SemesterCn: "2026年夏季学期"}, nil, nil
	}
	if id != 20252 {
		return ustcschool.Semester{}, nil, fmt.Errorf("unexpected fixture semester %d", id)
	}
	return ustcschool.Semester{ID: id, SemesterCn: "2026年春季学期"}, []ustcschool.CurriculumItem{
		{SemesterID: id, CourseName: "代数", LessonCode: "M.01"},
		{SemesterID: id, CourseName: "几何", LessonCode: "G.03"},
	}, nil
}

func (syncFixtureSchool) FetchHomework(context.Context) ([]ustcschool.HomeworkItem, error) {
	return []ustcschool.HomeworkItem{
		{Title: "矩阵", CourseName: "代数", LessonCode: "M.01", SemesterCode: "2026SP", EndAt: "2026-06-02 23:59:00", Status: "submitted"},
		{Title: "向量", CourseName: "代数", LessonCode: "M.01", SemesterCode: "2026SP", EndAt: "2026-06-03 23:59:00", Status: "unknown"},
	}, nil
}

func TestSchoolSyncPreviewAndApply(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/catalog/semesters":
			_, _ = io.WriteString(w, `{"data":[{"id":7,"jwId":20252,"code":"20252","nameCn":"2026年春季学期"}],"pagination":{"total":1,"totalPages":1}}`)
		case "POST /api/catalog/sections/match-codes":
			var body struct {
				SemesterID string `json:"semesterId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SemesterID != "7" {
				t.Errorf("match semester = %q, error = %v", body.SemesterID, err)
			}
			_, _ = io.WriteString(w, `{"matchedCodes":["M.01"],"unmatchedCodes":["G.03"],"sections":[{"id":12,"code":"M.01","course":{"nameCn":"代数"},"semester":{"id":7,"nameCn":"2026年春季学期"}}]}`)
		case "GET /api/community/section-homeworks":
			if r.URL.Query().Get("sectionId") != "12" {
				t.Errorf("unexpected section: %s", r.URL)
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"vector","title":"向量","submissionDueAt":"2026-06-03T23:59:00+08:00"}],"pagination":{"total":1,"totalPages":1}}`)
		case "POST /api/workspace/subscriptions/batch":
			writes.Add(1)
			var body struct {
				Action     string `json:"action"`
				SemesterID string `json:"semesterId"`
				SectionIDs []int  `json:"sectionIds"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Action != "add" || body.SemesterID != "7" ||
				len(body.SectionIDs) != 1 || body.SectionIDs[0] != 12 {
				t.Errorf("unexpected subscription write: %#v, error = %v", body, err)
			}
			_, _ = io.WriteString(w, `{}`)
		case "POST /api/community/section-homeworks":
			writes.Add(1)
			var body struct {
				SectionID string `json:"sectionId"`
				Title     string `json:"title"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.SectionID != "12" || body.Title != "矩阵" {
				t.Errorf("unexpected homework write: %#v, error = %v", body, err)
			}
			_, _ = io.WriteString(w, `{"homework":{"id":"matrix","title":"矩阵"}}`)
		case "PUT /api/workspace/homeworks/matrix/completion":
			writes.Add(1)
			var body struct {
				Completed bool `json:"completed"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Completed {
				t.Errorf("unexpected completion write: %#v, error = %v", body, err)
			}
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
		t.Fatal(err)
	}
	resolver := func(context.Context, authFlags, bool) ([]schoolSyncSource, error) {
		return []schoolSyncSource{{Program: ustcschool.ProgramUndergraduate, Client: syncFixtureSchool{}}}, nil
	}
	for _, tc := range []struct {
		name    string
		command func(syncSources) *cobra.Command
		writes  int32
		words   []string
	}{
		{"curriculum", newCmdSchoolSync, 1, []string{
			"Calendar Subscription Preview", "Add matching sections", "2026年春季学期 (school ID 20252)", "2026年春季学期 (internal ID 7)",
			"G.03", "M.01", "Skipped Semester", "2026年夏季学期 (school ID 20253)", "no lesson codes",
		}},
		{"homework", newCmdSchoolHomeworkSync, 2, []string{
			"Homework Sync Preview", "Would Create", "Would Update Completion", "Would create", "Set complete", "Unchanged",
			"M.01 (ID 12)", "2026年春季学期 (internal ID 7)", "矩阵", "向量",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(format string, args ...string) specification.Observation {
				return specification.Execute(t, tc.command(resolver), specification.Input{ServerURL: server.URL, Arguments: args, Format: format})
			}
			preview := run("table", "--dry-run")
			for _, want := range tc.words {
				if preview.Err != nil || !strings.Contains(preview.Output, want) {
					t.Fatalf("missing %q in %q (error %v)", want, preview.Output, preview.Err)
				}
			}
			t.Run("40-column terminal", func(t *testing.T) {
				narrow := tc.command(resolver)
				narrow.PersistentFlags().String("server", server.URL, "")
				narrow.SetArgs([]string{"--dry-run"})
				terminal := captureSyncTerminal(t, narrow, 40)
				for _, want := range []string{"M.01 (ID 12)", "internal ID 7", "Changes Made:", "None"} {
					if !strings.Contains(terminal, want) {
						t.Errorf("missing %q in %q", want, terminal)
					}
				}
			})
			previewJSON := run("json", "--dry-run")
			previewFlags := []string{"--apply=false"}
			if tc.name == "homework" {
				// An explicit fallback term does not replace a Blackboard task's own term.
				previewFlags = append(previewFlags, "--semester-id", "20253")
			}
			previewAlias := run("json", previewFlags...)
			if previewJSON.Err != nil || previewAlias.Err != nil || previewJSON.Output != previewAlias.Output || writes.Load() != 0 {
				t.Fatalf("preview outputs differ or wrote changes: %+v %+v, writes=%d", previewJSON, previewAlias, writes.Load())
			}
			cmd := tc.command(resolver)
			cmd.PersistentFlags().String("server", server.URL, "")
			cmd.SetArgs([]string{"--dry-run"})
			filtered := specification.Capture(t, "table", func() error {
				output.Current.JQ = ".dryRun"
				return cmd.Execute()
			})
			if filtered.Err != nil || filtered.Output != "true\n" || writes.Load() != 0 {
				t.Fatalf("unexpected preview jq response: %+v, writes=%d", filtered, writes.Load())
			}
			if conflict := run("table", "--dry-run", "--apply"); conflict.Err == nil || writes.Load() != 0 {
				t.Fatalf("conflicting sync flags = %+v, writes=%d", conflict, writes.Load())
			}
			legacy := run("json")
			explicit := run("json", "--apply")
			if legacy.Err != nil || explicit.Err != nil || legacy.Output != explicit.Output || writes.Swap(0) != 2*tc.writes {
				t.Fatalf("default/explicit apply changed: %+v %+v", legacy, explicit)
			}
			newSync := func(args ...string) specification.Observation {
				return specification.Execute(t, newCmdSync(resolver), specification.Input{
					ServerURL: server.URL, Arguments: append([]string{tc.name}, args...), Format: "json",
				})
			}
			current := newSync()
			if current.Err != nil || current.Output != previewJSON.Output || writes.Load() != 0 {
				t.Fatalf("top-level default failed to preview: %+v, writes=%d", current, writes.Load())
			}
			if applied := newSync("--apply"); applied.Err != nil || applied.Output != explicit.Output || writes.Swap(0) != tc.writes {
				t.Fatalf("top-level explicit apply changed: %+v, writes=%d", applied, writes.Load())
			}
		})
	}
}

func captureSyncTerminal(t *testing.T, cmd *cobra.Command, width uint16) string {
	t.Helper()
	terminal, device, err := pty.Open()
	if err != nil {
		t.Skipf("open pseudoterminal: %v", err)
	}
	t.Cleanup(func() { _ = terminal.Close(); _ = device.Close() })
	if err := pty.Setsize(device, &pty.Winsize{Cols: width, Rows: 50}); err != nil {
		t.Fatal(err)
	}
	oldStdout, oldOutput := os.Stdout, output.Current
	defer func() { os.Stdout, output.Current = oldStdout, oldOutput }()
	os.Stdout, output.Current = device, &output.Opts{Format: "table", NoColor: true}
	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(terminal)
		done <- ansi.Strip(string(data))
	}()
	err = cmd.Execute()
	_ = device.Close()
	text := <-done
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(text, "\n") {
		if ansi.StringWidth(strings.TrimSuffix(line, "\r")) > int(width) {
			t.Errorf("line exceeds %d columns: %q", width, line)
		}
	}
	return strings.Join(strings.Fields(text), " ")
}

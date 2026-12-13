package workspace

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestExamPublishedTimeRange(t *testing.T) {
	for _, tc := range []struct {
		start, end any
		want       string
	}{
		{830, 1100, "08:30–11:00"},
		{2300, 100, "23:00–01:00 (+1)"},
		{2300, 0, "23:00–00:00 (+1)"},
		{0, 0, "00:00–00:00"},
		{900, nil, "09:00–…"},
		{nil, 1430, "…–14:30"},
		{nil, nil, "TBD"},
		{"09:00", 900, "09:00–09:00"},
		{2500, "08:01", "…–08:01"},
	} {
		if got := cmdutil.CampusTimeRange(tc.start, tc.end); got != tc.want {
			t.Errorf("cmdutil.CampusTimeRange(%v, %v) = %q, want %q", tc.start, tc.end, got, tc.want)
		}
	}
}

func TestExamProjectionDoesNotReplaceWireData(t *testing.T) {
	for _, course := range []string{"计算机网络", strings.Repeat("课程", 40)} {
		row := map[string]any{
			"examDate": "2026-12-13T16:00:00Z", "startTime": 2300, "endTime": 100,
			"examRooms": []any{map[string]any{"room": "3A101"}, map[string]any{"room": "3A102"}},
			"section": map[string]any{
				"course": map[string]any{"namePrimary": course}, "code": "CS3001.01",
				"semester": map[string]any{"nameCn": "2026 秋"},
			},
		}
		raw := map[string]any{"data": []any{row}}
		before, err := json.MarshalIndent(raw, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		list := cmdutil.NewListResult(raw, "data")
		printList := func() error { return outputExams(list) }
		result := specification.Capture(t, "table", printList)
		for _, want := range []string{"2026-12-14", "23:00–01:00 (+1)", course, "CS3001.01", "2026 秋", "3A101, 3A102"} {
			if result.Err != nil || !strings.Contains(result.Output, want) {
				t.Fatalf("missing %q in %q, error %v", want, result.Output, result.Err)
			}
		}
		asJSON := specification.Capture(t, "json", printList)
		if asJSON.Err != nil || asJSON.Output != string(before)+"\n" {
			t.Fatalf("unexpected JSON %q, error %v", asJSON.Output, asJSON.Err)
		}
		filtered := specification.Capture(t, "table", func() error {
			output.Current.JQ = ".data[0].startTime"
			return printList()
		})
		if filtered.Err != nil || filtered.Output != "2300\n" {
			t.Fatalf("unexpected jq output %q, error %v", filtered.Output, filtered.Err)
		}
	}
	if cmdutil.CampusDay(nil) != "TBD" || cmdutil.CampusDay("2026-06-05") != "2026-06-05" {
		t.Fatal("missing or date-only exam day changed")
	}
}

func TestExamFiltersUseInclusiveShanghaiDaysBeforeRequest(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		q := r.URL.Query()
		if r.URL.Path != "/api/workspace/exams" || q.Get("dateFrom") != "2026-12-14 23:59" || q.Get("dateTo") != "2026-12-13T16:00:00Z" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`))
	}))
	defer server.Close()
	if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) specification.Observation {
		return specification.Execute(t, newCmdExam(), specification.Input{ServerURL: server.URL, Arguments: args, Format: "json"})
	}
	for _, args := range [][]string{
		{"--date-from", ""}, {"--date-to", " "}, {"--date-from", "2026-02-29"},
		{"--date-to", "2026-12-14T24:00:00Z"}, {"--page", "100001"},
		{"--date-from", "2026-12-14", "--date-to", "2026-12-13T15:59:59.999Z"},
	} {
		got := run(args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), args[0]) || got.Output != "" || requests.Load() != 0 {
			t.Fatalf("%q returned %q, %v after %d requests", args, got.Output, got.Err, requests.Load())
		}
	}
	got := run("--date-from", "2026-12-14 23:59", "--date-to", "2026-12-13T16:00:00Z")
	if got.Err != nil || requests.Load() != 1 {
		t.Fatalf("same-day bounds returned %v after %d requests", got.Err, requests.Load())
	}
}

func TestSpecExamReadsEveryPageAndPreservesTotal(t *testing.T) {
	t.Run("exam.cli-complete-list", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecExamExplicitPaginationAndFilters(t *testing.T) {
	t.Run("exam.cli-explicit-pagination", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecExamLaterPageFailureDoesNotPrintPartialSuccess(t *testing.T) {
	t.Run("exam.cli-page-failure", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecExamRejectsInvalidExplicitPaginationAndSemester(t *testing.T) {
	t.Run("exam.cli-positive-input", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecExamSemesterDisplay(t *testing.T) {
	t.Run("exam.cli-semester-display", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func acceptanceAdapter(t *testing.T, in specification.Input) specification.Observation {
	return specification.Execute(t, newCmdExam(), in)
}

package root

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestDeadlineFiltersRejectBadRangesBeforeAuthentication(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()

	for _, signedIn := range []bool{false, true} {
		if signedIn {
			saveTestCredentials(t, server.URL)
		}
		for _, command := range []string{"todo", "homework"} {
			for _, flags := range [][]string{
				{"--before", ""}, {"--after", " "}, {"--before", "2026-02-29"},
				{"--after", "2026-12-13T12:30:00.1234Z"},
				{"--before", "2026-12-12", "--after", "2026-12-13"},
				{"--after", "2026-12-13T08:00:00+08:00", "--before", "2026-12-13T00:00:00Z"},
			} {
				args := append([]string{"workspace", command, "--server", server.URL}, flags...)
				got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
				if got.Err == nil || !strings.Contains(got.Err.Error(), flags[0]) || got.Output != "" {
					t.Errorf("signedIn=%t %q %q: %+v", signedIn, command, flags, got)
				}
			}
		}
	}
	if calls.Load() != 0 {
		t.Errorf("invalid filters sent %d requests", calls.Load())
	}
}

func TestTodoDeadlineBoundsMatchCampusDisplay(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct{ after, before, start, end string }{
		{"2026-12-13", "2026-12-13", "2026-12-13T00:00:00+08:00", "2026-12-14T00:00:00+08:00"},
		{"2026-12-12T11:00:00.123-05:00", "2026-12-13T00:15:00.999+08:00", "2026-12-12T11:00:00.123-05:00", "2026-12-13T00:15:00.999+08:00"},
	} {
		t.Run(tc.after, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/api/workspace/todos" || q.Get("dueAfter") != tc.start || q.Get("dueBefore") != tc.end {
					t.Errorf("unexpected request %s", r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"todos":[{"id":"one","title":"Reading","dueAt":"2026-12-12T16:15:00Z","completed":false,"priority":"high"}]}`)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := todoCommand(t, server.URL, "list", "--after", tc.after, "--before", tc.before)
			if got.Err != nil || !strings.Contains(got.Output, "DUE (SHANGHAI)") || !strings.Contains(got.Output, "2026-12-13 00:15") {
				t.Fatalf("campus date missing: %+v", got)
			}
		})
	}
}

func TestHomeworkDeadlineBoundsAndPresentation(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[
			{"id":"previous","submissionDueAt":"2026-12-12T15:59:59.999Z"},
			{"id":"first","submissionDueAt":"2026-12-12T16:00:00Z"},
			{"id":"last","submissionDueAt":"2026-12-13T15:59:59.999Z"},
			{"id":"tomorrow","submissionDueAt":"2026-12-13T16:00:00Z"},
			{"id":"unscheduled","submissionDueAt":null}],
			"pagination":{"page":1,"pageSize":50,"total":5,"totalPages":1}}`)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	run := func(args ...string) string {
		t.Helper()
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, "--server", server.URL)})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		return got.Output
	}
	day := []string{"workspace", "homework", "list", "--after", "2026-12-13", "--before", "2026-12-13"}
	out := run(day...)
	if !strings.Contains(out, "DUE (SHANGHAI)") || !strings.Contains(out, "2026-12-13 00:00") || !strings.Contains(out, "2026-12-13 23:59") {
		t.Errorf("missing campus dates: %s", out)
	}
	raw := run(append(day, "--json")...)
	var result struct {
		Data []struct{ ID, SubmissionDueAt string }
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil || len(result.Data) != 2 ||
		result.Data[0].ID != "first" || result.Data[0].SubmissionDueAt != "2026-12-12T16:00:00Z" ||
		result.Data[1].ID != "last" || result.Data[1].SubmissionDueAt != "2026-12-13T15:59:59.999Z" {
		t.Fatalf("wrong date range or changed timestamp: %s", raw)
	}
	instant := run("workspace", "homework", "--after", "2026-12-12T16:00:00Z", "--before", "2026-12-13T15:59:59.999Z", "--jq", ".data[].id")
	if strings.TrimSpace(instant) != "first" {
		t.Errorf("unexpected exact-bound results: %s", instant)
	}
	section := run("community", "section-homework", "list", "1")
	if !strings.Contains(section, "2026-12-13 00:00") || !strings.Contains(section, "2026-12-13 23:59") {
		t.Errorf("section deadlines differ from the personal list: %s", section)
	}
}

package workspace

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestCalendarWhenUsesShanghaiAndPublishedClocks(t *testing.T) {
	const midnight = "2027-01-01T00:00:00+08:00"
	for _, tc := range []struct {
		kind, at, end string
		hasTime       any
		want          string
	}{
		{"exam", "2026-12-31T15:00:00Z", "2026-12-31T17:00:00Z", true, "2026-12-31 23:00–2027-01-01 01:00"},
		{"exam", midnight, "2027-01-01T00:45:00+08:00", true, "2027-01-01 00:00–00:45"},
		{"exam", midnight, "2027-01-01T06:30:00Z", false, "2027-01-01 …–14:30"},
		{"exam", midnight, "", false, "2027-01-01 TBD"},
		{"exam", midnight, "", nil, "2027-01-01 00:00–…"},
		{"exam", "", "", false, "TBD"},
		{"schedule", "2027-01-01T01:50:00Z", "2027-01-01T03:25:00Z", true, "2027-01-01 09:50–11:25"},
		{"homework_due", "2027-01-01T15:59:00Z", "", true, "2027-01-01 23:59"},
		{"todo_due", midnight, "", true, "2027-01-01 00:00"},
		{"young_event", "2026-12-31T23:30:00+08:00", "2027-01-02T11:30:00+08:00", true, "2026-12-31 23:30–2027-01-02 11:30"},
	} {
		event := map[string]any{"type": tc.kind, "at": tc.at, "endsAt": tc.end, "hasTime": tc.hasTime}
		if got := calendarWhen(event); got != tc.want {
			t.Errorf("calendarWhen(%v) = %q, want %q", event, got, tc.want)
		}
	}
}

func TestCalendarOutputPreservesMachineDataAndWideRows(t *testing.T) {
	for _, title := range []string{"网络", strings.Repeat("课程", 80)} {
		event := map[string]any{
			"type": "exam", "at": "2026-12-31T16:00:00Z", "hasTime": false,
			"title": title, "sectionCode": "CS3001.01", "subscriptionKind": "teaching_assistant",
			"location": "3A101", "url": "/workspace/exams",
		}
		raw := map[string]any{"data": []any{event}}
		original, err := json.MarshalIndent(raw, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		list := cmdutil.NewListResult(raw, "data")
		printEvents := func() error { return outputCalendarEvents("https://fixture.invalid/", list) }
		text := specification.Capture(t, "table", printEvents)
		for _, want := range []string{title, "2027-01-01 TBD", "CS3001.01 (TA)", "3A101", "/workspace/exams"} {
			if text.Err != nil || !strings.Contains(text.Output, want) {
				t.Fatalf("missing %q in %q, error %v", want, text.Output, text.Err)
			}
		}
		asJSON := specification.Capture(t, "json", printEvents)
		if asJSON.Err != nil || asJSON.Output != string(original)+"\n" {
			t.Fatalf("unexpected JSON %q, error %v", asJSON.Output, asJSON.Err)
		}
		filtered := specification.Capture(t, "table", func() error {
			output.Current.JQ = ".data[0].hasTime"
			return printEvents()
		})
		if filtered.Err != nil || filtered.Output != "false\n" {
			t.Fatalf("unexpected jq output %q, error %v", filtered.Output, filtered.Err)
		}
	}
}

func TestCalendarPreciseLinksUseTheConfiguredServerForMatchingTargets(t *testing.T) {
	const base = "https://calendar.invalid/school"
	const todoID = "review &* +"
	const todoLink = "/workspace/todos#todo=review+%26*+%2B"
	const homeworkLink = "/catalog/sections/9902001?homeworkId=lesson-1"
	for _, tc := range []struct {
		name, eventKind, targetKind, id, link, want string
		sectionJWID                                 float64
	}{
		{"canonical Todo", "todo_due", "todo", todoID, todoLink, base + "/workspace/todos#todo=" + url.QueryEscape(todoID), 0},
		{"wrong Todo", "todo_due", "todo", "other", todoLink, todoLink, 0},
		{"duplicate fragment key", "todo_due", "todo", "own", "/workspace/todos#todo=own&todo=own", "/workspace/todos#todo=own&todo=own", 0},
		{"Todo identifier in query", "todo_due", "todo", "own", "/workspace/todos?todo=own", "/workspace/todos?todo=own", 0},
		{"foreign origin", "todo_due", "todo", "own", "//elsewhere.invalid/workspace/todos#todo=own", "//elsewhere.invalid/workspace/todos#todo=own", 0},
		{"shared homework", "homework_due", "homework", "lesson-1", homeworkLink, base + homeworkLink, 9902001},
		{"wrong homework section", "homework_due", "homework", "lesson-1", homeworkLink, homeworkLink, 9902002},
		{"wrong homework ID", "homework_due", "homework", "lesson-2", homeworkLink, homeworkLink, 9902001},
		{"missing section", "homework_due", "homework", "lesson-1", homeworkLink, homeworkLink, 0},
		{"old homework list", "homework_due", "homework", "lesson-1", "/workspace/homeworks", "/workspace/homeworks", 9902001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := map[string]any{
				"type": tc.eventKind, "url": tc.link, "sectionJwId": tc.sectionJWID,
				"target": map[string]any{"kind": tc.targetKind, "id": tc.id},
			}
			if got := calendarEventURL(base+"/", event); got != tc.want {
				t.Fatalf("link = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCalendarTodoLinksFollowTheSelectedTask(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const otherID = "draft +&?#/% 中文"
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/school/api/workspace/calendar/events" || r.URL.Query().Has("todo") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"event-1","type":"todo_due","title":"Draft","url":"/workspace/todos","target":{"kind":"todo","id":"first"}},
			{"id":"event-2","type":"todo_due","title":"Draft","url":"/workspace/todos","target":{"kind":"todo","id":"draft +&?#/% 中文"}},
			{"id":"todo-legacy","type":"todo_due","title":"Legacy","url":"/workspace/todos"},
			{"id":"event-4","type":"todo_due","title":"Blank","url":"/workspace/todos","target":{"kind":"todo","id":" "}},
			{"id":"event-5","type":"todo_due","title":"Other target","url":"/workspace/todos","target":{"kind":"exam","id":"mismatch"}},
			{"id":"event-6","type":"exam","title":"Other event","url":"/workspace/todos","target":{"kind":"todo","id":"mismatch"}},
			{"id":"event-7","type":"todo_due","title":"Other site","url":"https://other.invalid/list","target":{"kind":"todo","id":"private"}}
		],"pagination":{"page":1,"pageSize":100,"total":7,"totalPages":1}}`))
	}))
	defer server.Close()
	base := server.URL + "/school"
	if err := config.SaveCredentials(base, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"table", "json"} {
		got := specification.Execute(t, newCmdCalendar(), specification.Input{ServerURL: base + "/", Arguments: []string{"events"}, Format: format})
		if got.Err != nil || reads.Swap(0) != 1 {
			t.Fatalf("%s expected one calendar read, got %v", format, got.Err)
		}
		if format == "json" {
			if strings.Contains(got.Output, "#todo=") || !strings.Contains(got.Output, otherID) || strings.Count(got.Output, `"url": "/workspace/todos"`) != 6 {
				t.Errorf("calendar JSON changed: %s", got.Output)
			}
			continue
		}
		link := base + "/workspace/todos#todo="
		if strings.Count(got.Output, "#todo=") != 2 || !strings.Contains(got.Output, link+"first") ||
			!strings.Contains(got.Output, link+url.QueryEscape(otherID)) || !strings.Contains(got.Output, "https://other.invalid/list") ||
			strings.Contains(got.Output, "private") || strings.Contains(got.Output, "mismatch") {
			t.Errorf("incorrect Todo destinations: %s", got.Output)
		}
	}
}

func TestCalendarChecksPagesBeforePrinting(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const first = `{"data":[{"id":"fixture-event"}],"pagination":{"page":1,"pageSize":1,"total":2,"totalPages":2}}`
	const last = `{"data":[{"id":"second"}],"pagination":{"page":2,"pageSize":1,"total":2,"totalPages":2}}`
	for _, tc := range []struct {
		name  string
		args  []string
		pages []string
		want  string // JSON fragment on success
	}{
		{"no calendar", nil, []string{`{}`}, ""},
		{"null data", nil, []string{`{"data":null,"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`}, ""},
		{"missing counts", nil, []string{`{"data":[],"pagination":{"page":1,"pageSize":100}}`}, ""},
		{"null total", nil, []string{`{"data":[],"pagination":{"page":1,"pageSize":100,"total":null,"totalPages":1}}`}, ""},
		{"false empty page", []string{"--page", "2"}, []string{`{"data":[],"pagination":{"page":2,"pageSize":1,"total":2,"totalPages":2}}`}, ""},
		{"different requested page", []string{"--page", "1"}, []string{last}, ""},
		{"different second page", nil, []string{first, strings.Replace(last, `"page":2`, `"page":1`, 1)}, ""},
		{"changed size", nil, []string{first, strings.Replace(last, `"pageSize":1`, `"pageSize":2`, 1)}, ""},
		{"blank ID", []string{"--page", "2"}, []string{strings.Replace(last, "second", " ", 1)}, ""},
		{"invalid page count", []string{"--limit", "1"}, []string{strings.Replace(first, `"totalPages":2`, `"totalPages":1`, 1)}, ""},
		{"incomplete explicit page", []string{"--limit", "2"}, []string{`{"data":[{"id":"fixture-event"}],"pagination":{"page":1,"pageSize":2,"total":2,"totalPages":1}}`}, ""},
		{"later HTTP error", nil, []string{first, ""}, ""},
		{"duplicate across pages", nil, []string{first, strings.Replace(last, "second", "fixture-event", 1)}, ""},
		{"duplicate explicit page", []string{"--limit", "2"}, []string{`{"data":[{"id":"fixture-event"},{"id":"fixture-event"}],"pagination":{"page":1,"pageSize":2,"total":2,"totalPages":1}}`}, ""},
		{"oversized explicit page", []string{"--limit", "1"}, []string{`{"data":[{"id":"a"},{"id":"b"}],"pagination":{"page":1,"pageSize":2,"total":2,"totalPages":1}}`}, ""},
		{"legitimate empty", nil, []string{`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`}, `"data": []`},
		{"legacy empty", nil, []string{`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":0}}`}, `"data": []`},
		{"past last page", []string{"--page", "3"}, []string{`{"data":[],"pagination":{"page":3,"pageSize":20,"total":2,"totalPages":1}}`}, `"page": 3`},
		{"requested last page", []string{"--page", "2"}, []string{last}, `"page": 2`},
		{"complete", nil, []string{first, last}, `"id": "second"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/calendar/events" || i >= len(tc.pages) {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.pages[i] == "" {
					http.Error(w, "fixture-event", http.StatusServiceUnavailable)
					return
				}
				_, _ = w.Write([]byte(tc.pages[i]))
			}))
			defer server.Close()
			if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
				t.Fatal(err)
			}
			got := specification.Execute(t, newCmdCalendar(), specification.Input{
				ServerURL: server.URL, Arguments: append([]string{"events"}, tc.args...), Format: "json",
			})
			if int(calls.Load()) != len(tc.pages) {
				t.Fatalf("got %d requests, want %d", calls.Load(), len(tc.pages))
			}
			if tc.want == "" {
				if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "calendar") || strings.Contains(got.Err.Error(), "fixture-event") {
					t.Fatalf("expected a calendar error without event data, got %q, %v", got.Output, got.Err)
				}
				if tc.pages[len(tc.pages)-1] == "" && !strings.Contains(got.Err.Error(), "503") {
					t.Fatalf("server status lost: %v", got.Err)
				}
			} else if got.Err != nil || !strings.Contains(got.Output, tc.want) {
				t.Fatalf("got %q, %v, want %s", got.Output, got.Err, tc.want)
			}
		})
	}
}

func TestCalendarEventsRejectInvalidWindowsBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("page") {
		case "", "1":
			_, _ = w.Write([]byte(`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`))
		case "100000":
			_, _ = w.Write([]byte(`{"data":[],"pagination":{"page":100000,"pageSize":100,"total":0,"totalPages":1}}`))
		default:
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
		t.Fatal(err)
	}
	run := func(args []string) specification.Observation {
		return specification.Execute(t, newCmdCalendar(), specification.Input{ServerURL: server.URL, Arguments: append([]string{"events"}, args...), Format: "json"})
	}
	bounds := func(from, to string) []string { return []string{"--date-from", from, "--date-to", to} }
	for _, args := range [][]string{
		{"--date-from", ""}, {"--date-to", " "}, {"--date-from", "2027-01-01"},
		{"--page", "0"}, {"--limit", "0"}, {"--page", "100001"}, {"--limit", "101"},
		bounds("2026-02-29", "2026-03-01"), bounds("2027-01-01", "2027-01-01T24:00:00Z"),
		bounds("2027-01-02", "2027-01-01"), bounds("2027-01-01", "2026-12-31T15:59:59.999Z"),
		bounds("2027-01-01 23:59", "2027-01-01T00:00:00+08:00"), bounds("2024-01-01", "2025-01-01"),
	} {
		got := run(args)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "--") || got.Output != "" || requests.Load() != 0 {
			t.Fatalf("%q returned %q, %v after %d requests", args, got.Output, got.Err, requests.Load())
		}
	}
	for _, args := range [][]string{
		{}, {"--page", "100000", "--limit", "100"},
		bounds("2024-01-01", "2024-12-31"), bounds("2027-01-01", "2026-12-31T16:00:00Z"),
		bounds("2027-01-01 23:59", "2027-01-01"), bounds("2027-01-01T08:00:00.15Z", "2027-01-01T16:00:00.150+08:00"),
	} {
		got := run(args)
		if got.Err != nil || requests.Swap(0) != 1 {
			t.Fatalf("valid window %q returned %q, %v", args, got.Output, got.Err)
		}
		if len(args) > 0 && args[0] == "--page" && !strings.Contains(got.Output, `"page": 100000`) {
			t.Fatalf("the last allowed page was not returned: %q", got.Output)
		}
	}
}

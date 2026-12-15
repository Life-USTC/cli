package schedule

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestScheduleInvalidFiltersDoNotBroadenTheQuery(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	common := [][]string{
		{"--locale", ""}, {"--locale", "de"},
		{"--date-from", ""}, {"--date-to", " "}, {"--date-from", "2026-02-29"},
		{"--date-from", "2026-12-14", "--date-to", "2026-12-13T15:59:59Z"},
		{"--weekday", "-1"}, {"--weekday", "0"}, {"--weekday", "8"}, {"--limit", "0"},
	}
	public := [][]string{
		{"--section-id", ""}, {"--teacher-id", "2147483648"}, {"--room-id", "-1"},
		{"--section-jw-id", "0"}, {"--room-jw-id", "1.5"}, {"--section-code", " "},
		{"--teacher-code", ""}, {"--limit", "101"}, {"--page", "0"}, {"--page", "101"},
	}
	personal := [][]string{
		{"--limit", "301"}, {"--start-from", ""}, {"--start-from", "8:00"}, {"--start-to", "24:00"},
		{"--start-from", "12:00", "--start-to", "11:59"},
	}
	check := func(cmd *cobra.Command, prefix string, args []string) {
		t.Helper()
		flag := args[0]
		if prefix != "" {
			args = append([]string{prefix}, args...)
		}
		got := specification.Execute(t, cmd, specification.Input{ServerURL: server.URL, Arguments: args, Format: "json"})
		if got.Err == nil || !strings.Contains(got.Err.Error(), flag) || got.Output != "" || requests.Load() != 0 {
			t.Fatalf("%q returned %q, %v after %d requests", args, got.Output, got.Err, requests.Load())
		}
	}
	for _, args := range append(public, common...) {
		check(NewCmdSchedule(), "", args)
		check(NewCmdSchedule(), "list", args)
	}
	for _, args := range append(personal, common...) {
		check(NewCmdWorkspaceSchedule(), "", args)
	}
}

func TestScheduleRequests(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint string
		command        func() *cobra.Command
		args           []string
		query          url.Values
	}{
		{"unfiltered", "/api/catalog/schedules", NewCmdSchedule, nil, url.Values{}},
		{"catalog", "/api/catalog/schedules", NewCmdSchedule, []string{
			"list", "--locale", "EN-US", "--section-id", "301", "--section-jw-id", "178547", "--section-code", " 210710.01 ",
			"--room-jw-id", "4000", "--room-id", "4570", "--teacher-code", " T1 ", "--teacher-id", "204",
			"--date-from", "2026-09-04 23:00", "--date-to", "2026-09-03T16:00:00Z", "-p", "2", "-L", "100",
		}, url.Values{
			"locale": {"en-us"}, "sectionId": {"301"}, "sectionJwId": {"178547"}, "sectionCode": {"210710.01"},
			"roomJwId": {"4000"}, "roomId": {"4570"}, "teacherCode": {"T1"}, "teacherId": {"204"},
			"dateFrom": {"2026-09-04 23:00"}, "dateTo": {"2026-09-03T16:00:00Z"}, "page": {"2"}, "pageSize": {"100"},
		}},
		{"personal", "/api/workspace/schedules", NewCmdWorkspaceSchedule, []string{
			"--locale", "zh-cn", "--start-from", "00:00", "--start-to", "23:59", "--limit", "300", "--weekday", "5",
		}, url.Values{
			"locale": {"zh-cn"}, "startMinuteFrom": {"0"}, "startMinuteTo": {"1439"}, "limit": {"300"}, "weekday": {"5"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != tc.endpoint || r.URL.Query().Encode() != tc.query.Encode() {
					t.Errorf("unexpected %s %s, wanted %s and %v", r.Method, r.URL, tc.endpoint, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.name == "personal" {
					_, _ = io.WriteString(w, `{"schedules":[]}`)
				} else {
					_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"total":0}}`)
				}
			}))
			defer server.Close()
			if tc.name == "personal" {
				if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
					t.Fatal(err)
				}
			}
			got := specification.Execute(t, tc.command(), specification.Input{ServerURL: server.URL, Arguments: tc.args, Format: "json"})
			if got.Err != nil || requests.Load() != 1 {
				t.Fatalf("got %v after %d requests", got.Err, requests.Load())
			}
		})
	}
}

func TestWorkspaceScheduleDistinguishesIncompleteAndEmptyResponses(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body       string
		incomplete bool
	}{
		{name: "missing schedules", body: `{"note":"synced"}`, incomplete: true},
		{name: "empty schedules", body: `{"schedules":[]}`},
		{name: "legacy null schedules", body: `{"schedules":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/schedules" ||
					r.Header.Get("Authorization") != "Bearer fixture" {
					t.Errorf("unexpected timetable request: %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			if err := config.SaveCredentials(server.URL, &config.Credential{
				AccessToken: "fixture", ExpiresAt: float64(time.Now().Add(time.Hour).Unix()),
			}); err != nil {
				t.Fatal(err)
			}
			got := specification.Execute(t, NewCmdWorkspaceSchedule(), specification.Input{
				ServerURL: server.URL, Format: "json",
			})
			if requests.Load() != 1 {
				t.Fatalf("made %d timetable requests", requests.Load())
			}
			if tc.incomplete {
				if got.Err == nil || !strings.Contains(got.Err.Error(), "incomplete timetable response") || got.Output != "" {
					t.Fatalf("incomplete response produced %q, %v", got.Output, got.Err)
				}
			} else if got.Err != nil || got.Output != "{\n  \"schedules\": []\n}\n" {
				t.Fatalf("empty response produced %q, %v", got.Output, got.Err)
			}
		})
	}
}

func TestScheduleDisplayKeepsDateAndPlaceWithoutChangingJSON(t *testing.T) {
	for _, course := range []string{"计算机网络", strings.Repeat("课", 80)} {
		row := map[string]any{
			"id": 101, "date": "2026-12-13T16:00:00Z", "weekday": 1, "startTime": "08:30", "endTime": "",
			"section": map[string]any{"code": "CS3001.01", "course": map[string]any{"namePrimary": course}},
			"room":    map[string]any{"namePrimary": "GH-206"},
		}
		list := cmdutil.NewListResult(map[string]any{"data": []any{row}}, "data")
		printList := func() error { return outputScheduleList(list, true) }
		got := specification.Capture(t, "table", printList)
		for _, want := range []string{"2026-12-14", "Mon", "08:30–…", "GH-206", "CS3001.01", course, "101"} {
			if got.Err != nil || !strings.Contains(got.Output, want) {
				t.Fatalf("missing %q in %q, error %v", want, got.Output, got.Err)
			}
		}
		filtered := specification.Capture(t, "json", func() error {
			output.Current.JQ = ".data[0] | [.date, .weekday, .timeRange, .customPlace] | join(\"/\")"
			return printList()
		})
		if filtered.Err != nil || filtered.Output != "2026-12-13T16:00:00Z/Mon/08:30/GH-206\n" {
			t.Fatalf("unexpected jq output %q, error %v", filtered.Output, filtered.Err)
		}
	}
}

func TestScheduleDisplayDistinguishesSectionAndMeetingIDs(t *testing.T) {
	for _, course := range []string{"Computer Vision", strings.Repeat("课", 80)} {
		meeting := map[string]any{
			"id": 43486787, "sectionId": 89378,
			"section": map[string]any{
				"id": 89378, "jwId": float64(178547), "code": "210710.01",
				"course": map[string]any{"namePrimary": course},
			},
		}
		for _, public := range []bool{true, false} {
			got := specification.Capture(t, "table", func() error {
				return outputScheduleList(cmdutil.ListResult{Rows: []map[string]any{meeting}}, public)
			})
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			display := strings.ToUpper(got.Output)
			if !strings.Contains(display, "SECTION JW ID") || !strings.Contains(display, "178547") ||
				!strings.Contains(display, "210710.01") || strings.Contains(display, "89378") ||
				strings.Contains(display, "MEETING ID") != public || strings.Contains(display, "43486787") != public {
				t.Fatalf("public=%t, unexpected schedule identifiers in %q", public, got.Output)
			}
		}
	}
}

func TestScheduleDisplaySkipsUnusableSectionJWIDs(t *testing.T) {
	for _, id := range []any{nil, 0, -1, 4.5, 2147483648.0} {
		meeting := map[string]any{
			"id": 43486787, "sectionId": 89378,
			"section": map[string]any{"id": 89378, "jwId": id, "code": "210710.01"},
		}
		got := specification.Capture(t, "table", func() error {
			return outputScheduleList(cmdutil.ListResult{Rows: []map[string]any{meeting}}, true)
		})
		if got.Err != nil || strings.Contains(strings.ToUpper(got.Output), "JW ID") ||
			strings.Contains(got.Output, "89378") || !strings.Contains(got.Output, "210710.01") {
			t.Fatalf("section.jwId = %v, got %q, error %v", id, got.Output, got.Err)
		}
	}
}

func TestSchedulePlace(t *testing.T) {
	for _, tc := range []struct {
		custom string
		room   map[string]any
		roomID any
		want   string
		idOnly bool
	}{
		{" Hall A ", map[string]any{"namePrimary": "GH-206"}, 4570, "Hall A", false},
		{" ", map[string]any{"namePrimary": "GH-206", "code": "0"}, 4570, "GH-206", false},
		{"", map[string]any{"namePrimary": " ", "code": "GH-206"}, 4570, "GH-206", false},
		{"", nil, 4570, "Room ID 4570", true},
		{"", nil, nil, "TBD", false},
	} {
		got, idOnly := schedulePlace(map[string]any{"room": tc.room, "roomId": tc.roomID, "customPlace": tc.custom})
		if got != tc.want || idOnly != tc.idOnly {
			t.Errorf("%+v produced %q, idOnly=%t", tc, got, idOnly)
		}
	}
}

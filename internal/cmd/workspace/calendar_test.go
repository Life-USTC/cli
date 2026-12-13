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
		printEvents := func() error { return outputCalendarEvents(list) }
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

func TestCalendarEventsRejectInvalidWindowsBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`))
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
	}
}

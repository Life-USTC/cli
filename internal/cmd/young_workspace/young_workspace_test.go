package young_workspace

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestEventSubscriptionSetSendsReminderFlags(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/workspace/young-event-subscriptions/event-1" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		gotAuth = r.Header.Get("Authorization")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(body), `{"remindDeadline":false,"remindSignup":true,"remindStart":true,"subscribed":true}`; got != want {
			t.Fatalf("body = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"youngId":"event-1","subscribed":true,"remindSignup":true,"remindDeadline":false,"remindStart":true}`)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	root := commandRoot(server.URL, NewCmdYoungEventSubscription())
	root.SetArgs([]string{"young-event-subscription", "set", "--subscribed", "true", "--remind-signup", "true", "--remind-deadline", "false", "--remind-start", "true", "event-1"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer access-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func TestEventSubscriptionSeparatesInactiveRemindersFromDefaults(t *testing.T) {
	const defaults = `{"youngId":"event-7","subscribed":false,"remindSignup":true,"remindDeadline":true,"remindStart":true}`
	const removed = `{"youngId":"event-7","subscribed":false,"remindSignup":false,"remindDeadline":false,"remindStart":false}`
	const updated = `{"youngId":"event-7","subscribed":true,"remindSignup":true,"remindDeadline":false,"remindStart":true}`
	for _, tc := range []struct {
		name, response, request string
		args                    []string
	}{
		{"inactive read", defaults, "", []string{"get", "event-7"}},
		{"cancellation", removed, `{"subscribed":false}`, []string{"set", "event-7", "--subscribed", "false"}},
		{"partial update", updated, `{"remindDeadline":false,"subscribed":true}`, []string{"set", "event-7", "--subscribed", "true", "--remind-deadline", "false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				method := http.MethodGet
				if tc.request != "" {
					method = http.MethodPut
				}
				if err != nil || string(body) != tc.request || r.Method != method || r.URL.Path != "/api/workspace/young-event-subscriptions/event-7" {
					t.Errorf("unexpected request: %s %s %s (%v)", r.Method, r.URL, body, err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			run := func(format string) string {
				t.Helper()
				got := specification.Execute(t, NewCmdYoungEventSubscription(), specification.Input{ServerURL: server.URL, Format: format, Arguments: tc.args})
				if got.Err != nil {
					t.Fatal(got.Err)
				}
				return got.Output
			}
			out := run("table")
			active := tc.response == updated
			if !strings.Contains(out, "event-7") || !strings.Contains(out, "Saved") || strings.Contains(out, "Inactive") == active || strings.Contains(out, "Signup reminder") != active {
				t.Fatalf("unexpected reminder display %q", out)
			}
			var actual, expected map[string]any
			if err := json.Unmarshal([]byte(run("json")), &actual); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.response), &expected); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(actual, expected) || calls.Load() != 2 {
				t.Fatalf("output=%v calls=%d", actual, calls.Load())
			}
		})
	}
}

func TestSubscriptionCommandsRequireMatchingCompleteReplies(t *testing.T) {
	for _, tc := range []struct {
		name      string
		organizer bool
		args      []string
		body      string
		status    int
		want      string
	}{
		{"event without flags", false, []string{"get", "x"}, `{"youngId":"x","subscribed":false}`, 200, "could not read"},
		{"cancellation not applied", false, []string{"set", "x", "--subscribed", "false"}, `{"youngId":"x","subscribed":true,"remindDeadline":false,"remindSignup":false,"remindStart":false}`, 200, "young-event-subscription get"},
		{"cancellation with active reminder", false, []string{"set", "x", "--subscribed", "false"}, `{"youngId":"x","subscribed":false,"remindDeadline":true,"remindSignup":false,"remindStart":false}`, 200, "young-event-subscription get"},
		{"event without state", false, []string{"set", "x", "--subscribed", "false"}, `{"youngId":"x","remindDeadline":false,"remindSignup":false,"remindStart":false}`, 200, "young-event-subscription get"},
		{"null reminder", false, []string{"set", "x", "--subscribed", "true", "--remind-deadline", "false"}, `{"youngId":"x","subscribed":true,"remindSignup":true,"remindDeadline":null,"remindStart":true}`, 200, "young-event-subscription get"},
		{"requested flag differs", false, []string{"set", "x", "--subscribed", "true", "--remind-start", "false"}, `{"youngId":"x","subscribed":true,"remindSignup":false,"remindDeadline":false,"remindStart":true}`, 200, "young-event-subscription get"},
		{"other event", false, []string{"set", "x", "--subscribed", "true"}, `{"youngId":"private-source","subscribed":true,"remindSignup":true,"remindDeadline":true,"remindStart":true}`, 200, "young-event-subscription get"},
		{"other organizer", true, []string{"get", "x"}, `{"organizerId":"private-source","subscribed":false}`, 200, "could not read"},
		{"organizer without state", true, []string{"set", "x", "--subscribed", "false"}, `{"organizerId":"x"}`, 200, "young-organizer-subscription get"},
		{"follow not confirmed", true, []string{"set", "x", "--subscribed", "true"}, `{"organizerId":"x","subscribed":false}`, 200, "young-organizer-subscription get"},
		{"failure", false, []string{"set", "x", "--subscribed", "true"}, `{"error":"private-source"}`, 503, "young-event-subscription get"},
		{"rejection", true, []string{"set", "x", "--subscribed", "true"}, `{"error":"private-source"}`, 404, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			command := NewCmdYoungEventSubscription()
			if tc.organizer {
				command = NewCmdYoungOrganizerSubscription()
			}
			got := specification.Execute(t, command, specification.Input{ServerURL: server.URL, Format: "json", Arguments: tc.args})
			if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || strings.Contains(got.Err.Error(), "private-source") || got.Output != "" || calls.Load() != 1 {
				t.Fatalf("result=%q err=%v calls=%d", got.Output, got.Err, calls.Load())
			}
		})
	}
}

func TestSubscriptionListKeepsTheLookupIDAndShanghaiTime(t *testing.T) {
	const name = "中国科学技术大学青年志愿服务与科普实践活动招募"
	const eventID = "yng_01kdxs30mw77a56x02br0abw"
	const organizerID = "org_9t1t6m202db0bvyz46g72vgd"
	for _, tc := range []struct {
		kind, row, id, when string
		want                []string
	}{
		{"event", `{"youngId":"` + eventID + `","event":{"name":"` + name + `","startAt":"2026-12-14T17:15:00Z"},"remindSignup":true,"remindDeadline":false,"remindStart":true}`,
			eventID, "2026-12-15 01:15", []string{"Young ID", "Reminders", "Signup ✓", "Deadline ✗", "Start ✓"}},
		{"organizer", `{"organizerId":"` + organizerID + `","organizer":{"name":"` + name + `"},"createdAt":"2026-12-14T01:20:00Z"}`,
			organizerID, "2026-12-14 09:20", []string{"Organizer ID", "Saved"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/young-"+tc.kind+"-subscriptions" ||
					r.URL.Query().Get("page") != "2" || r.URL.Query().Get("pageSize") != "5" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":[`+tc.row+`],"pagination":{"page":2,"pageSize":5,"total":6,"totalPages":2}}`)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			command := NewCmdYoungEventSubscription
			if tc.kind == "organizer" {
				command = NewCmdYoungOrganizerSubscription
			}
			got := specification.Execute(t, command(), specification.Input{
				ServerURL: server.URL, Format: "table", Arguments: []string{"list", "--page", "2", "--limit", "5"},
			})
			if got.Err != nil || requests.Load() != 1 {
				t.Fatalf("requests=%d, error=%v", requests.Load(), got.Err)
			}
			for _, value := range []string{name, tc.id, tc.when, "Asia/Shanghai", "page 2 of 2"} {
				if !strings.Contains(got.Output, value) {
					t.Errorf("missing %q in %q", value, got.Output)
				}
			}
			for _, value := range tc.want {
				if !strings.Contains(got.Output, value) && !strings.Contains(got.Output, strings.ToUpper(value)) {
					t.Errorf("missing %q in %q", value, got.Output)
				}
			}
		})
	}
}

func TestOrganizerSubscriptionListMapsPagination(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/young-organizer-subscriptions" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("pageSize") != "10" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":2,"pageSize":10,"total":0,"totalPages":1}}`)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	root := commandRoot(server.URL, NewCmdYoungOrganizerSubscription())
	root.SetArgs([]string{"young-organizer-subscription", "list", "--page", "2", "--limit", "10"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationListExposesTheIDAcceptedByRead(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const id = "ntf_8h2pj5epbj5tk9v7x412dht9"
	const endpoint = "/api/workspace/young-notifications"
	var reads, writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Error("expected an authenticated notification request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == endpoint:
			reads.Add(1)
			if r.URL.Query().Get("unread") != "true" || r.URL.Query().Get("pageSize") != "5" {
				t.Errorf("list query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":[{
				"id":"`+id+`","title":"学生志愿者培训活动开放报名","kind":"signup_open","body":"Lecture hall",
				"createdAt":"2026-12-11T16:10:00Z","readAt":null,"expiresAt":null,"youngId":"event-915","organizerId":"club-72"
			}],"pagination":{"page":1,"pageSize":5,"total":1,"totalPages":1}}`)
		case r.Method == http.MethodPost && r.URL.Path == endpoint+"/"+id+"/read":
			writes.Add(1)
			_, _ = io.WriteString(w, `{"id":"`+id+`","success":true}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	run := func(format string, args ...string) string {
		t.Helper()
		got := specification.Execute(t, NewCmdYoungNotification(), specification.Input{
			ServerURL: server.URL, Format: format, Arguments: args,
		})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		return got.Output
	}
	args := []string{"list", "--unread", "--limit", "5"}
	out := run("table", args...)
	for _, want := range []string{"学生志愿者培训活动开放报名", "2026-12-12 00:10", "Unread", "Notification ID " + id, "event-915", "club-72"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("expected %q once in %s", want, out)
		}
	}
	var list struct {
		Data []map[string]any
	}
	if err := json.Unmarshal([]byte(run("json", args...)), &list); err != nil || len(list.Data) != 1 {
		t.Fatalf("notification list = %+v, err=%v", list, err)
	}
	row := list.Data[0]
	if row["id"] != id || row["createdAt"] != "2026-12-11T16:10:00Z" || row["readAt"] != nil || row["body"] != "Lecture hall" {
		t.Fatalf("unexpected JSON projection: %+v", row)
	}
	var receipt struct {
		ID      string
		Success bool
	}
	if err := json.Unmarshal([]byte(run("json", "read", id)), &receipt); err != nil || receipt.ID != id || !receipt.Success {
		t.Fatalf("receipt = %+v, err=%v", receipt, err)
	}
	if reads.Load() != 2 || writes.Load() != 1 {
		t.Fatalf("reads=%d writes=%d", reads.Load(), writes.Load())
	}
}

func TestNotificationReadRequiresAMatchingConfirmation(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"wrong id", `{"id":"other","success":true}`, 200},
		{"missing id", `{"success":true}`, 200},
		{"unsuccessful", `{"id":"chosen","success":false}`, 200},
		{"missing success", `{"id":"chosen"}`, 200},
		{"truncated", `{"id":"chosen"`, 200},
		{"missing", `{"error":"Notification not found"}`, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := specification.Execute(t, NewCmdYoungNotification(), specification.Input{
				ServerURL: server.URL, Arguments: []string{"read", "chosen"}, Format: "json",
			})
			if calls.Load() != 1 || got.Output != "" || got.Err == nil || !strings.Contains(got.Err.Error(), "young-notification list") {
				t.Fatalf("calls=%d output=%q err=%v", calls.Load(), got.Output, got.Err)
			}
		})
	}
}

func commandRoot(server string, child *cobra.Command) *cobra.Command {
	root := &cobra.Command{Use: "test"}
	root.PersistentFlags().String("server", server, "")
	root.AddCommand(child)
	return root
}

func saveTestCredentials(t *testing.T, server string) {
	t.Helper()
	if err := config.SaveCredentials(server, &config.Credential{
		AccessToken: "access-token",
		ExpiresAt:   float64(time.Now().Add(time.Hour).Unix()),
	}); err != nil {
		t.Fatal(err)
	}
}

package root

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

type subscriptionExchange struct {
	path, body, reply string
}

func runSubscription(t *testing.T, args []string, expected ...subscriptionExchange) specification.Observation {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(expected) {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		want := expected[i]
		if r.Method != http.MethodPost || r.URL.Path != "/api/workspace/subscriptions/"+want.path ||
			r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		var sent, body any
		if json.NewDecoder(r.Body).Decode(&sent) != nil || json.Unmarshal([]byte(want.body), &body) != nil || !reflect.DeepEqual(sent, body) {
			t.Errorf("sent %#v, want %s", sent, want.body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, want.reply)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	result := specification.Execute(t, NewCmdRoot(), specification.Input{
		Arguments: append([]string{"workspace", "subscription", "--server", server.URL}, args...),
	})
	if n := int(calls.Load()); n != len(expected) {
		t.Fatalf("%d requests, want %d, result %+v", n, len(expected), result)
	}
	return result
}

const numericPreview = `{"semester":{"id":17},"total":1,"matchedCodes":["022063"],"sections":[{"id":401,"jwId":190102,"semesterId":17,"code":"022063.01","course":{"code":"022063","namePrimary":"图像处理"}}]}`

func TestSubscriptionNumericCodeAndInternalIDStayDistinct(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		requests []subscriptionExchange
		want     string
	}{
		{"import preserves zeros", []string{"import", "022063"}, []subscriptionExchange{
			{"query", `{"codes":["022063"]}`, numericPreview},
			{"batch", `{"action":"add","semesterId":"17","sectionIds":[401]}`, `{"action":"add","total":1,"addedCount":1,"matchedSectionIds":[401]}`},
		}, "401"},
		{"preview literal", []string{"preview", "--code", "022063", "--semester-id", "17"}, []subscriptionExchange{
			{"query", `{"codes":["022063"],"semesterId":"17"}`, numericPreview},
		}, "022063"},
		{"positional ID", []string{"remove", "22063"}, []subscriptionExchange{
			{"batch", `{"action":"remove","sectionIds":[22063]}`, `{"action":"remove","total":1,"removedCount":1,"matchedSectionIds":[22063]}`},
		}, "22063"},
		{"ordered mixed selection", []string{"add", "401", "CS.02", "--code", "022063"}, []subscriptionExchange{
			{"query", `{"sectionIds":[401],"codes":["CS.02","022063"]}`, `{
				"semester":{"id":17},"total":2,"matchedSectionIds":[401],"matchedCodes":["CS.02","022063"],
				"sections":[{"id":404,"semesterId":17,"code":"CS.02"},{"id":401,"semesterId":17,"course":{"code":"022063"}}]
			}`},
			{"batch", `{"action":"add","semesterId":"17","sectionIds":[404,401]}`, `{"action":"add","total":2,"addedCount":1,"unchangedCount":1,"matchedSectionIds":[404,401]}`},
		}, "404\n401"},
		{"overlap with explicit ID", []string{"remove", "401", "--code", "022063", "--code", "022063.01"}, []subscriptionExchange{
			{"query", `{"sectionIds":[401],"codes":["022063","022063.01"]}`, strings.Replace(numericPreview, `"matchedCodes":["022063"]`, `"matchedCodes":["022063","022063.01"],"matchedSectionIds":[401]`, 1)},
			{"batch", `{"action":"remove","semesterId":"17","sectionIds":[401]}`, `{"action":"remove","total":1,"removedCount":1,"matchedSectionIds":[401]}`},
		}, "401"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filter := ".matchedSectionIds[]"
			if tc.args[0] == "preview" {
				filter = ".matchedCodes[]"
			}
			got := runSubscription(t, append(tc.args, "--jq", filter), tc.requests...)
			if got.Err != nil || strings.TrimSpace(got.Output) != tc.want {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestSubscriptionChangeRejectsIncompletePreviews(t *testing.T) {
	for label, reply := range map[string]string{
		"ambiguous":      `{"semester":{"id":17},"total":2,"matchedCodes":["022063"],"sections":[{"id":401,"semesterId":17,"course":{"code":"022063"}},{"id":402,"semesterId":17,"course":{"code":"022063"}}]}`,
		"unmatched":      `{"semester":{"id":17},"unmatchedCodes":["022063"],"sections":[]}`,
		"wrong section":  strings.Replace(numericPreview, `"code":"022063"`, `"code":"HIST"`, 1),
		"wrong semester": strings.Replace(numericPreview, `"semesterId":17`, `"semesterId":18`, 1),
		"partial":        strings.Replace(numericPreview, `"total":1`, `"total":2`, 1),
		"empty":          `{}`,
		"malformed":      `{`,
	} {
		t.Run(label, func(t *testing.T) {
			got := runSubscription(t, []string{"add", "--code", "022063", "--json"}, subscriptionExchange{"query", `{"codes":["022063"]}`, reply})
			if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "No changes made") {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestSubscriptionInvalidSelectionsNeverSendRequests(t *testing.T) {
	for _, args := range [][]string{
		{"list", "22063"}, {"preview"}, {"import", "022063", "  "}, {"add", "--code", ""}, {"remove", "22063", "--semester-id="},
		{"add", "0"}, {"add", "2147483648"}, {"remove", "9999999999999999999999999999"},
		{"import", strings.Repeat("📚", 33)}, append([]string{"add"}, strings.Fields(strings.Repeat("42 ", 501))...),
	} {
		if got := runSubscription(t, args); got.Err == nil || got.Output != "" {
			t.Fatalf("%s result = %+v", args[0], got)
		}
	}
}

func TestSubscriptionMismatchedReceiptDoesNotReportSuccessOrRetry(t *testing.T) {
	for _, reply := range []string{
		`{`,
		`{}`,
		`{"action":"remove","total":1,"removedCount":1,"matchedSectionIds":[401]}`,
		`{"action":"add","total":1,"addedCount":1,"matchedSectionIds":[402]}`,
		`{"action":"add","total":1,"addedCount":0,"matchedSectionIds":[401]}`,
		`{"action":"add","total":1,"removedCount":1,"matchedSectionIds":[401]}`,
		`{"action":"add","total":1,"addedCount":1,"matchedSectionIds":[401],"unmatchedSectionIds":[401]}`,
	} {
		got := runSubscription(t, []string{"add", "401", "--json"}, subscriptionExchange{"batch", `{"action":"add","sectionIds":[401]}`, reply})
		if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "subscription list") {
			t.Fatalf("result = %+v", got)
		}
	}
}

func singleSubscriptionRequest(t *testing.T, method, endpoint string, status int, reply string, args ...string) specification.Observation {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != method || r.URL.Path != "/api/workspace/subscriptions/"+endpoint ||
			r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		if r.Method == http.MethodPatch {
			if body, err := io.ReadAll(r.Body); err != nil || string(body) != `{"kind":"auditor"}` {
				t.Errorf("unexpected role change %q, %v", body, err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	result := specification.Execute(t, NewCmdRoot(), specification.Input{
		Arguments: append([]string{"--server", server.URL, "workspace"}, args...),
	})
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d requests, want one. Result %+v", n, result)
	}
	return result
}

func TestSubscriptionFeedIsExplicit(t *testing.T) {
	const reply = `{"subscription":{"calendarPath":"/fixture-private.ics","calendarUrl":"https://example.invalid/fixture-private.ics","note":"fixture note","sections":[{"jwId":9401,"code":"022063.01","kind":"auditor"}]}}`
	for _, command := range []string{"subscription", "subscription list", "calendar feed", "calendar export"} {
		t.Run(command, func(t *testing.T) {
			read := func(args ...string) specification.Observation {
				return singleSubscriptionRequest(t, "GET", "current", 200, reply, append(strings.Fields(command), args...)...)
			}
			explicit := strings.HasPrefix(command, "calendar ")
			got := read()
			if got.Err != nil || strings.Contains(got.Output, "fixture-private") != explicit ||
				!strings.Contains(got.Output, "fixture note") || !strings.Contains(got.Output, "9401") ||
				!strings.Contains(got.Output, "auditor") || (!explicit && !strings.Contains(got.Output, "workspace calendar feed")) {
				t.Fatalf("human display = %+v", got)
			}
			got = read("--json")
			if got.Err != nil || !json.Valid([]byte(got.Output)) || strings.Count(got.Output, "fixture-private") != 2 {
				t.Fatalf("JSON = %+v", got)
			}
			got = read("--jq", ".subscription.calendarUrl")
			if got.Err != nil || strings.TrimSpace(got.Output) != "https://example.invalid/fixture-private.ics" {
				t.Fatalf("jq = %+v", got)
			}
			got = read("--jq", "error(.subscription.calendarUrl)")
			if got.Err == nil || got.Output != "" || strings.Contains(got.Err.Error(), "fixture-private") {
				t.Fatalf("jq error = %+v", got)
			}
		})
	}
	got := singleSubscriptionRequest(t, "GET", "current", 200, `{"subscription":{"calendarPath":"/fixture-private.ics","calendarUrl":null}}`, "calendar", "feed")
	if got.Err != nil || strings.Contains(got.Output, "fixture-private") || !strings.Contains(got.Output, "workspace.calendar-feed:read") {
		t.Fatalf("missing URL = %+v", got)
	}
	got = singleSubscriptionRequest(t, "GET", "current", 503, `{"message":"fixture-private.ics"}`, "subscription", "list")
	if got.Err == nil || got.Output != "" || strings.Contains(got.Err.Error(), "fixture-private") || !strings.Contains(got.Err.Error(), "503") {
		t.Fatalf("failed read = %+v", got)
	}
}

func TestSubscriptionRoleNeedsMatchingConfirmation(t *testing.T) {
	for _, id := range []string{"0", "-1", "+3", "2147483648", "123.01"} {
		got := runSubscription(t, []string{"kind", "--", id, "auditor"})
		if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "JW ID") {
			t.Fatalf("invalid section %s = %+v", id, got)
		}
	}
	for _, reply := range []string{`{}`, `null`, `{"kind":"regular","sectionJwId":9401}`, `{"kind":"auditor","sectionJwId":401}`, `{"kind":"auditor","jwId":9401}`} {
		got := singleSubscriptionRequest(t, "PATCH", "9401", 200, reply, "subscription", "kind", "9401", "auditor", "--json")
		if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "subscription list") {
			t.Fatalf("reply %s = %+v", reply, got)
		}
	}
	got := singleSubscriptionRequest(t, "PATCH", "9401", 503, `{"message":"fixture-private.ics"}`, "subscription", "kind", "9401", "auditor")
	if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "subscription list") || strings.Contains(got.Err.Error(), "fixture-private") {
		t.Fatalf("failed change = %+v", got)
	}
	got = singleSubscriptionRequest(t, "PATCH", "2147483647", 200, `{"kind":"auditor","sectionJwId":2147483647}`, "subscription", "kind", "2147483647", "auditor", "--jq", ".sectionJwId")
	if got.Err != nil || strings.TrimSpace(got.Output) != "2147483647" {
		t.Fatalf("saved role = %+v", got)
	}
}

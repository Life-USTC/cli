package root

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTodoGetReadsOnlyTheRequestedDetail(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	t.Setenv("TZ", "America/New_York")
	const id = "study 1/2?%"
	const stamp = "2026-12-11T17:02:00.000Z"
	const notes = "复习\r\n\r\n\u001b[31mChapter 3\u001b[0m"
	item := map[string]any{
		"id": id, "title": stamp, "priority": "high", "completed": false, "content": notes,
		"createdAt": stamp, "updatedAt": stamp, "dueAt": stamp, "futureField": true,
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.RequestURI != "/api/workspace/todos/study%201%2F2%3F%25" ||
			r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Errorf("expected authenticated detail GET, got %s %s", r.Method, r.RequestURI)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(item)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	read := func(flags ...string) string {
		t.Helper()
		calls.Store(0)
		got := todoCommand(t, server.URL, append([]string{"get", id}, flags...)...)
		if got.Err != nil || calls.Load() != 1 {
			t.Fatalf("detail failed: %v, requests=%d", got.Err, calls.Load())
		}
		return got.Output
	}
	human := read()
	for _, want := range []string{stamp, "ID: " + id, "Pending", "high", "2026-12-12 01:02 (Shanghai)", "复习\n  \n  Chapter 3"} {
		if !strings.Contains(human, want) || strings.Contains(human, "\x1b") {
			t.Errorf("expected readable %q in %q", want, human)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(read("--json")), &doc); err != nil || !reflect.DeepEqual(doc, item) {
		t.Errorf("changed detail JSON: %v, %v", doc, err)
	}
	if got := read("--jq", ".content"); got != notes+"\n" {
		t.Errorf("changed notes: %q", got)
	}
}

func TestTodoGetEmptyAndUnavailable(t *testing.T) {
	const item = `{"id":"7","title":"Read","priority":"low","completed":true,"content":null,"dueAt":null,"createdAt":"2026-09-01T10:00:00Z","updatedAt":"2026-09-02T10:00:00Z"}`
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"no deadline", 200, item, ""},
		{"missing", 404, `{"error":"Private task from another account"}`, "current account"},
		{"unavailable", 500, "Private server diagnostic", "HTTP 500"},
		{"mismatch", 200, strings.Replace(item, `"7"`, `"other"`, 1), "invalid todo response"},
		{"missing completion", 200, strings.Replace(item, `"completed":true,`, "", 1), "invalid todo response"},
		{"missing notes", 200, strings.Replace(item, `"content":null,`, "", 1), "invalid todo response"},
		{"missing deadline", 200, strings.Replace(item, `"dueAt":null,`, "", 1), "invalid todo response"},
		{"invalid deadline", 200, strings.Replace(item, `"dueAt":null`, `"dueAt":"Private"`, 1), "could not read todo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/todos/7" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			for _, args := range [][]string{{"get", "7"}, {"get", "7", "--jq", "[.content, .dueAt]"}} {
				calls.Store(0)
				got := todoCommand(t, server.URL, args...)
				switch {
				case calls.Load() != 1:
					t.Fatalf("expected one request, got %d", calls.Load())
				case tc.want != "":
					if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) ||
						strings.Contains(got.Err.Error(), "Private") || got.Output != "" {
						t.Errorf("expected only %q guidance: %+v", tc.want, got)
					}
				case len(args) == 2:
					if got.Err != nil || !strings.Contains(got.Output, "Completed") ||
						!strings.Contains(got.Output, "No deadline") || strings.Contains(got.Output, "Notes") {
						t.Errorf("unexpected empty detail: %+v", got)
					}
				default:
					if got.Err != nil || strings.TrimSpace(got.Output) != "[null,null]" {
						t.Errorf("expected explicit nulls: %+v", got)
					}
				}
			}
		})
	}
}

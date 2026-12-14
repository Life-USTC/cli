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
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
)

func todoCommand(t *testing.T, url string, args ...string) specification.Observation {
	t.Helper()
	return specification.Execute(t, NewCmdRoot(), specification.Input{
		Arguments: append([]string{"workspace", "todo", "--server", url}, args...),
	})
}

func saveTestCredentials(t *testing.T, url string) {
	t.Helper()
	cred := &config.Credential{AccessToken: "fixture-token", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}
	if err := config.SaveCredentials(url, cred); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidTodoInputStopsBeforeCredentialsAndRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()

	cases := [][]string{
		{"get"}, {"get", "a", "b"}, {"get", "  "}, {"get", "."}, {"get", ".."}, {"get", "bad\nid"},
		{"list", "extra"}, {"list", "--pending", "--done"}, {"list", "--sort", "invalid"},
		{"--limit", "-1"}, {"list", "--page", "-1"}, {"list", "--page", "2"},
		{"create", "extra", "--title", "unexpected"}, {"create", "--title", "  "},
		{"create", "--title", strings.Repeat("😀", 101)},
		{"create", "--title", "x", "--content", strings.Repeat("a", 4001)},
		{"create", "--title", "x", "--due", "2026-02-29"},
		{"update", "a", "--due", "2027-01-01T25:00:00Z"},
		{"update", "a", "--completed", "--not-completed"},
		{"update", "a", "--title", "Review", "--completed=true", "--not-completed=true"},
		{"update", "a", "--not-completed=false"},
		{"update", "a", "--title", "  ", "--completed"},
		{"update", "a", "--priority", "mistyped"}, {"update", "a"},
		{"update", "a", "--clear-content", "--content", "notes"},
		{"update", "a", "--clear-due", "--due", "2027-01-01"},
		{"update", "a", "--clear-content", "--due", " "},
		{"update", "a", "--clear-due", "--content", " "},
		{"update", "a", "--title", "Review", "--content", ""},
		{"update", "a", "--title", "Review", "--content", "  "},
		{"update", "a", "--title", "Review", "--due", ""},
		{"update", "a", "--clear-content=false", "--clear-due=false"},
		{"update", "a", "--clear-content", "--priority", ""},
		{"complete", "a", " a "}, {"reopen", "  "}, {"complete", "a", ""},
		{"delete", "a", "--json"}, {"delete", "a", "--jq", ".success"},
	}
	for _, signedIn := range []bool{false, true} {
		if signedIn {
			saveTestCredentials(t, server.URL)
		}
		for _, args := range cases {
			got := todoCommand(t, server.URL, args...)
			if got.Err == nil || strings.Contains(got.Err.Error(), "not logged in") || got.Output != "" {
				t.Errorf("signedIn=%t %q: wanted local validation only, got %+v", signedIn, args[0], got)
			}
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("invalid input sent %d requests", requests.Load())
	}
}

func TestTodoUpdateBlankValuesExplainHowToClear(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, name := range []string{"content", "due"} {
		for _, value := range []string{"", "  "} {
			got := todoCommand(t, "http://127.0.0.1", "update", "a", "--title", "Review", "--"+name, value)
			if got.Err == nil || !strings.Contains(got.Err.Error(), "--clear-"+name) || got.Output != "" {
				t.Errorf("blank --%s should suggest explicit clearing, got %+v", name, got)
			}
		}
	}
}

func TestTodoUpdateSendsOnlyRequestedChanges(t *testing.T) {
	const deadline = "2027-06-17T18:40:57+08:00"
	cases := []struct {
		name string
		args []string
		want map[string]any
	}{
		{"title only", []string{"--title", " Review "}, map[string]any{"title": "Review"}},
		{"remove deadline", []string{"--clear-due"}, map[string]any{"dueAt": nil}},
		{"remove description", []string{"--clear-content"}, map[string]any{"content": nil}},
		{"replace description", []string{"--content", "Pack notes", "--clear-due"}, map[string]any{"content": "Pack notes", "dueAt": nil}},
		{"replace deadline", []string{"--due", deadline, "--clear-content"}, map[string]any{"dueAt": deadline, "content": nil}},
		{"disabled flags", []string{"--completed", "--clear-content=false", "--clear-due=false"}, map[string]any{"completed": true}},
		{"explicit false", []string{"--completed=false"}, map[string]any{"completed": false}},
		{"reopen with rename", []string{"--completed=false", "--title", "Review"}, map[string]any{"completed": false, "title": "Review"}},
		{"disabled inverse", []string{"--not-completed=false", "--title", "Review"}, map[string]any{"title": "Review"}},
		{"agreeing flags", []string{"--completed=false", "--not-completed"}, map[string]any{"completed": false}},
		{"clear both", []string{"--clear-content", "--clear-due", "--priority", "low", "--not-completed"},
			map[string]any{"content": nil, "dueAt": nil, "priority": "low", "completed": false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				requests.Add(1)
				if req.Method != http.MethodPatch || req.URL.Path != "/api/workspace/todos/a" {
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
				}
				var got map[string]any
				if err := json.NewDecoder(req.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("patch = %#v, want %#v (decode error %v)", got, tc.want, err)
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := fmt.Fprint(w, `{"success":true,"todo":{"id":"a"}}`); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := todoCommand(t, server.URL, append([]string{"update", "a", "--jq", ".todo.id"}, tc.args...)...)
			if got.Err != nil || strings.TrimSpace(got.Output) != "a" || requests.Load() != 1 {
				t.Fatalf("got %+v, expected one successful PATCH, requests=%d", got, requests.Load())
			}
		})
	}
}

func TestTodoWritesRespectJSONAndJQ(t *testing.T) {
	const item = `{"id":"a","title":"Review notes","content":null,"priority":"high","completed":true,"dueAt":null,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"}`
	cases := []struct {
		args                         []string
		method, path, response, want string
		wantError                    bool
	}{
		{[]string{"create", "--title", "Review notes", "--due", "2027-01-08 18:30", "--jq", ".id"},
			"POST", "", `{"id":"a"}`, "a", false},
		{[]string{"create", "--title", "Review notes", "--due", "2027-01-08 18:30", "--jq", "error"},
			"POST", "", `{"id":"a"}`, "", true},
		{[]string{"update", "a", "--priority", "high", "--jq", ".todo.id"},
			"PATCH", "/a", `{"success":true,"todo":` + item + `}`, "a", false},
		{[]string{"update", "a", "--clear-due"},
			"PATCH", "/a", `{"success":true}`, "", true},
		{[]string{"update", "a", "--clear-due", "--json"},
			"PATCH", "/a", `{"success":true,"todo":{"id":"other","title":"Unrelated"}}`, "", true},
		{[]string{"update", "a", "--clear-due", "--jq", ".todo.id"},
			"PATCH", "/a", `{"success":true,"todo":{"id":""}}`, "", true},
		{[]string{"update", "a", "--clear-due", "--jq", ".todo.id"},
			"PATCH", "/a", `{"success":false,"todo":` + item + `}`, "", true},
		{[]string{"complete", "a", "--jq", ".results[0].todoId"},
			"PATCH", "/batch", `{"results":[{"todoId":"a","success":true,"completed":true,"todo":` + item + `}]}`, "a", false},
		{[]string{"reopen", "a", "b", "--jq", ".results[] | select(.success == false) | .todoId"},
			"PATCH", "/batch", `{"results":[{"todoId":"a","success":true,"completed":false},{"todoId":"b","success":false,"error":{"message":"gone","code":"not_found"}}]}`, "b", true},
		{[]string{"delete", "a", "--yes", "--json"},
			"DELETE", "/a", `{"success":true}`, "{\n  \"success\": true\n}", false},
		{[]string{"complete", "a", "--json"}, "PATCH", "/batch", `{"results":[]}`, "", true},
	}
	for i, tt := range cases {
		t.Run(fmt.Sprintf("%s-%d", tt.args[0], i), func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != tt.method || r.URL.Path != "/api/workspace/todos"+tt.path {
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
				if r.Method == "POST" {
					var body struct{ DueAt string }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.DueAt != "2027-01-08 18:30" {
						t.Errorf("deadline changed: %q, %v", body.DueAt, err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, tt.response)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := todoCommand(t, server.URL, tt.args...)
			unconfirmed := tt.args[0] == "update" && tt.wantError
			if (unconfirmed || tt.args[len(tt.args)-1] == "error") && (got.Err == nil || !strings.Contains(got.Err.Error(), "before retrying")) {
				t.Errorf("expected write recovery advice, got %v", got.Err)
			}
			if (got.Err != nil) != tt.wantError || strings.TrimSpace(got.Output) != tt.want || requests.Load() != 1 {
				t.Errorf("expected output %q, error=%t, one request. Got %+v, requests=%d", tt.want, tt.wantError, got, requests.Load())
			}
		})
	}
}

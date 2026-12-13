package root

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		{"list", "extra"}, {"list", "--pending", "--done"}, {"list", "--sort", "invalid"},
		{"--limit", "-1"}, {"list", "--page", "-1"}, {"list", "--page", "2"},
		{"create", "extra", "--title", "unexpected"}, {"create", "--title", "  "},
		{"create", "--title", strings.Repeat("😀", 101)},
		{"create", "--title", "x", "--content", strings.Repeat("a", 4001)},
		{"create", "--title", "x", "--due", "2026-02-29"},
		{"update", "a", "--due", "2027-01-01T25:00:00Z"},
		{"update", "a", "--completed", "--not-completed"},
		{"update", "a", "--title", "  ", "--completed"},
		{"update", "a", "--priority", "mistyped"}, {"update", "a"},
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
			if tt.args[len(tt.args)-1] == "error" && (got.Err == nil || !strings.Contains(got.Err.Error(), "before retrying")) {
				t.Errorf("expected write recovery advice, got %v", got.Err)
			}
			if (got.Err != nil) != tt.wantError || strings.TrimSpace(got.Output) != tt.want || requests.Load() != 1 {
				t.Errorf("expected output %q, error=%t, one request. Got %+v, requests=%d", tt.want, tt.wantError, got, requests.Load())
			}
		})
	}
}

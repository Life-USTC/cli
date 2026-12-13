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

func TestYoungDetailHelpExplainsScriptCompatibility(t *testing.T) {
	got := helpResult(t, "help", "catalog", "young-event", "get", "--json")
	var topic helpTopic
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &topic) != nil {
		t.Fatalf("help failed: %+v", got)
	}
	for _, detail := range []string{"rawJson", "--structured", "404"} {
		if !strings.Contains(topic.Description, detail) {
			t.Errorf("missing %q in %q", detail, topic.Description)
		}
	}
	for _, example := range []string{".data[0].youngId // empty", `get "$id"`, "--structured", "--jq"} {
		if !strings.Contains(topic.Examples, example) {
			t.Errorf("missing %q in %q", example, topic.Examples)
		}
	}
}

// Exercise the real root flags. In particular, --jq selects JSON output even
// when the caller omits both --json and --format.
func TestYoungDetailOutputSelectsRequestPath(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const legacy = "/api/catalog/young-events/event-42"
	const structured = "/api/catalog/young-events/by-id/event-42"
	for _, tc := range []struct {
		name, command string
		flags         []string
		byIDStatus    int
		paths         []string
		wantRaw       bool
		wantText      string
	}{
		{"terminal", "get", nil, 200, []string{structured}, false, "East Campus"},
		{"JSON", "get", []string{"--json"}, 0, []string{legacy}, true, ""},
		{"format", "show", []string{"--format", "json"}, 0, []string{legacy}, true, ""},
		{"jq", "get", []string{"--jq", ".rawJson.id"}, 0, []string{legacy}, true, "source-42"},
		{"structured", "get", []string{"--structured", "--json"}, 200, []string{structured}, false, ""},
		{"structured jq", "get", []string{"--structured", "--jq", `.location // "TBD"`}, 200, []string{structured}, false, "East Campus"},
		{"older server", "get", []string{"--structured", "--json"}, 404, []string{structured, legacy}, false, ""},
		{"older server jq", "show", []string{"--structured", "--jq", `has("rawJson")`}, 404, []string{structured, legacy}, false, "false"},
		{"bad gateway", "get", []string{"--structured", "--json"}, 502, []string{structured}, false, ""},
		{"unavailable", "get", []string{"--structured", "--jq", ".location"}, 503, []string{structured}, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if i >= len(tc.paths) || r.Method != http.MethodGet || r.URL.Path != tc.paths[i] || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == legacy {
					_, _ = io.WriteString(w, `{"youngId":"event-42","location":"East Campus","rawJson":{"id":"source-42"}}`)
					return
				}
				w.WriteHeader(tc.byIDStatus)
				_, _ = io.WriteString(w, `{"youngId":"event-42","location":"East Campus"}`)
			}))
			defer server.Close()
			args := []string{"catalog", "young-event", tc.command, "event-42", "--server", server.URL}
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, tc.flags...)})
			if (got.Err != nil) != (tc.byIDStatus >= 500) || int(calls.Load()) != len(tc.paths) {
				t.Fatalf("requests = %d, error = %v", calls.Load(), got.Err)
			}
			if got.Err != nil {
				if got.Output != "" {
					t.Errorf("failure printed %q", got.Output)
				}
				return
			}
			if len(tc.flags) == 0 {
				if !strings.Contains(got.Output, tc.wantText) {
					t.Fatalf("expected %q in %q", tc.wantText, got.Output)
				}
				return
			}
			if tc.wantText != "" {
				if strings.TrimSpace(got.Output) != tc.wantText {
					t.Errorf("jq output = %q, want %q", got.Output, tc.wantText)
				}
				return
			}
			var event map[string]any
			if err := json.Unmarshal([]byte(got.Output), &event); err != nil {
				t.Fatal(err)
			}
			_, hasRaw := event["rawJson"]
			if event["location"] != "East Campus" || hasRaw != tc.wantRaw {
				t.Fatalf("unexpected detail: %s", got.Output)
			}
		})
	}
}

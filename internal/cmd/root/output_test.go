package root

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestOutputOptionsAreValidatedBeforeWrites(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/workspace/todos" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"item":{"id":42}}`))
	}))
	defer server.Close()

	run := func(t *testing.T, flags ...string) specification.Observation {
		args := []string{"api", "workspace/todos", "-X", "POST", "--server", server.URL}
		return specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, flags...)})
	}
	for _, flags := range [][]string{
		{"--jq", "["},
		{"--jq", "missing_function"},
		{"--jq", ""},
		{"--jq", "   "},
		{"--format", "txt"},
		{"--format", "txt", "--json"},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			got := run(t, flags...)
			if got.Err == nil || !strings.Contains(got.Err.Error(), flags[0]) || got.Output != "" {
				t.Fatalf("expected %s error without stdout, got %+v", flags[0], got)
			}
			if requests.Load() != 0 {
				t.Fatal("invalid output options sent a write request")
			}
		})
	}

	got := run(t, "--jq", ".item.id")
	if got.Err != nil || got.Output != "42\n" || requests.Load() != 1 {
		t.Fatalf("expected one request and the filtered ID, got %+v with %d requests", got, requests.Load())
	}
}

func TestHelpUsesCurrentPathsAndRelatedCommands(t *testing.T) {
	cmd := NewCmdRoot()
	var rootHelp, leafHelp strings.Builder
	helpWriter{Writer: &rootHelp}.render(cmd)
	helpWriter{Writer: &leafHelp}.render(findCommand(cmd, "catalog", "bus", "next"))
	for _, example := range []string{"life-ustc catalog semester current", "life-ustc api catalog/semesters/current --jq '.id'", "life-ustc account login"} {
		if !strings.Contains(rootHelp.String(), example) {
			t.Errorf("missing example %q", example)
		}
	}
	if !strings.Contains(leafHelp.String(), "life-ustc catalog bus --help") {
		t.Errorf("missing link back to bus commands in %s", leafHelp.String())
	}
}

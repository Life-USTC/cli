package root

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/cobra"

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
		{"--template", ""},
		{"--template", "{{"},
		{"--template", "{{badfunc .}}"},
		{"--template", "{{.}}", "--jq", "."},
		{"--format", "txt"},
		{"--format", "txt", "--json"},
		{"--fields", "id,,name"},
		{"--fields", "id,name,id"},
		{"--fields", " ", "--json"},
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

func TestJSONFieldOptionsKeepPositionalsAndLargeIntegers(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog/example" {
			t.Errorf("unexpected request path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"name":"example","id":18446744073709551615,"extra":true}`)
	}))
	defer server.Close()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--json", "catalog/example"}, `{"extra":true,"id":18446744073709551615,"name":"example"}`},
		{[]string{"catalog/example", "--json=id,name"}, `{"id":18446744073709551615,"name":"example"}`},
		{[]string{"catalog/example", "--fields", "name", "-q", ".name"}, "example"},
		{[]string{"catalog/example", "--fields", "id", "-q", ".id + 1"}, "18446744073709551616"},
		{[]string{"catalog/example", "--json=id", "-q", ".extra"}, "null"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			args := append([]string{"api", "--server", server.URL}, tc.args...)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			value := strings.TrimSpace(got.Output)
			if strings.HasPrefix(tc.want, "{") {
				var compact bytes.Buffer
				if err := json.Compact(&compact, []byte(value)); err != nil {
					t.Fatal(err)
				}
				value = compact.String()
			}
			if value != tc.want {
				t.Errorf("got %s, want %s", value, tc.want)
			}
		})
	}
}

func TestSearchKeepsItsExistingShortcutWithJQ(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog/links" || r.URL.Query().Get("query") != "library" {
			t.Errorf("unexpected search %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"links":[]}`)
	}))
	defer server.Close()
	args := []string{"catalog", "link", "--server", server.URL, "-q", "library", "--jq", ".links | length"}
	got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
	if got.Err != nil || got.Output != "0\n" {
		t.Fatalf("search with jq failed: %+v", got)
	}
}

func TestSpaceSeparatedJSONFieldsForNoArgsCommand(t *testing.T) {
	var jsonSpec, jsonArg, jq string
	root := &cobra.Command{Use: "cli"}
	jsonSpec = "false"
	root.PersistentFlags().Var(jsonFlagValue{&jsonSpec}, "json", "")
	root.AddCommand(&cobra.Command{
		Use:         "query",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"json-fields-argument": "true"},
		RunE: func(_ *cobra.Command, args []string) error {
			parts := strings.Split(jsonArg, ",")
			if len(parts) != 2 || parts[0] != "id" || parts[1] != "name" || len(args) != 0 {
				t.Fatal("JSON selection was not caught before argument validation")
			}
			return nil
		},
	})
	configureOutputFlags(root, &jq, "", &jsonSpec, &jsonArg)
	root.SetArgs([]string{"query", "--json", "id,name"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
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

func TestNonInteractiveStopsBeforeSignInOrPrompt(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, params := range [][]string{
		{"account", "login", "--device"},
		{"catalog", "course", "list", "--interactive"},
		{"catalog", "bus", "--web"},
	} {
		args := append([]string{"--no-input"}, params...)
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if got.Err == nil || !strings.Contains(got.Err.Error(), "--no-input") || got.Output != "" {
			t.Errorf("unexpected non-interactive result for %v: %+v", params, got)
		}
	}
}

func TestTemplatedHelpRequiresNoAccount(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: []string{
		"help", "workspace", "todo", "list", "--no-input", "--template", "{{.command}}",
	}})
	if got.Err != nil || got.Output != "life-ustc workspace todo list" {
		t.Fatalf("templated help: %+v", got)
	}
}

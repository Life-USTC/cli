package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/spf13/cobra"
)

func validateCommandOutput(t *testing.T, path []string, body string) {
	t.Helper()
	result := helpResult(t, append([]string{"schema"}, path...)...)
	if result.Err != nil {
		t.Fatalf("schema %s: %v", strings.Join(path, " "), result.Err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(result.Output), &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	var instance any
	if err := json.Unmarshal([]byte(body), &instance); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(instance); err != nil {
		t.Fatalf("output does not match schema %s: %v", strings.Join(path, " "), err)
	}
}

func TestBusinessJSONOutputSchemas(t *testing.T) {
	root := NewCmdRoot()
	for path, spec := range commandOutputSpecs {
		t.Run(path, func(t *testing.T) {
			cmd := findCommand(root, strings.Fields(path)...)
			if cmd == nil {
				t.Fatalf("missing command %s", path)
			}
			fields := jsonFields(cmd)
			if len(fields) == 0 {
				t.Fatal("missing selectable fields")
			}
			if spec.items != "" && len(jsonItemFields(cmd)) == 0 {
				t.Fatalf("no item fields for list %s", spec.items)
			}
			schema, err := commandSchema(cmd)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := schema.Resolve(nil); err != nil {
				t.Fatal(err)
			}
			if len(schema.AnyOf) != 0 {
				schema = schema.AnyOf[0]
			}
			if schema.Items != nil {
				schema = schema.Items
			}
			for _, field := range fields {
				if schema.Properties[field] == nil {
					t.Errorf("missing %q in schema", field)
				}
			}
		})
	}
}

func TestJSONSchemaCommandExposesTodoEnvelopeAndItemFields(t *testing.T) {
	st := helpResult(t, "schema", "workspace", "todo", "ls", "--jq", ".properties.todos.items.properties.title.type")
	if st.Err != nil || st.Output != "string\n" {
		t.Fatalf("unexpected schema result %+v", st)
	}
	cmd := helpResult(t, "help", "workspace", "todo", "list", "--jq", ".jsonItems, (.jsonItemFields[] | select(. == \"completed\"))")
	if cmd.Err != nil || cmd.Output != "todos\ncompleted\n" {
		t.Fatalf("missing item fields in JSON help: %+v", cmd)
	}
}

func TestAccountJSONOutputMatchesSchema(t *testing.T) {
	const server = "https://example.test"
	for _, tc := range []struct {
		name    string
		command string
		save    bool
		want    string
	}{
		{"signed out", "session", false, `{"authenticated":false,"server":"https://example.test"}`},
		{"signed in", "session", true, `{"authenticated":true,"expired":false,"hasRefreshToken":false,"scope":"","server":"https://example.test"}`},
		{"token", "token", true, `{"accessToken":"fixture-token"}`},
		{"removed", "logout", true, `{"removed":true,"server":"https://example.test"}`},
		{"absent", "logout", false, `{"removed":false,"server":"https://example.test"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			if tc.save {
				saveTestCredentials(t, server)
			}
			path := []string{"account", tc.command}
			got := helpResult(t, slices.Concat(path, []string{"--server", server, "--json"})...)
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			var actual map[string]any
			if err := json.Unmarshal([]byte(got.Output), &actual); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(actual)
			if err != nil || string(encoded) != tc.want {
				t.Fatalf("unexpected output fields or values for %s", tc.command)
			}
			validateCommandOutput(t, path, got.Output)
		})
	}
}

func TestTodoFieldSelectionUsesTheRequestedLevel(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/workspace/todos" || r.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
		  "todos": [{"id":"t1","title":"sample","completed":false,"dueAt":null,"content":null,"priority":"low",
		             "createdAt":"2025-01-01T00:00:00Z","updatedAt":"2025-01-01T00:00:00Z"}],
		  "counts": {"completed":0,"incomplete":1,"overdue":0}
		}`))
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	prefix := []string{"workspace", "todo", "list", "--server", server.URL}
	for _, fields := range []string{"titel", "title,counts"} {
		before := calls.Load()
		got := helpResult(t, append(slices.Clone(prefix), "--json="+fields)...)
		if got.Err == nil || before != calls.Load() {
			t.Fatalf("invalid field selection reached server: %+v", got)
		}
	}
	got := helpResult(t, append(slices.Clone(prefix), "--json", "id,title,completed", "--jq", ".[] | [.id,.title,.completed]")...)
	if got.Err != nil || got.Output != "[\"t1\",\"sample\",false]\n" {
		t.Fatalf("list projection failed: %+v", got)
	}
	got = helpResult(t, append(slices.Clone(prefix), "--json=counts", "--jq", ".counts.incomplete")...)
	if got.Err != nil || got.Output != "1\n" {
		t.Fatalf("top-level projection failed: %+v", got)
	}
	got = helpResult(t, append(slices.Clone(prefix), "--json=todos")...)
	var envelope map[string]json.RawMessage
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &envelope) != nil || len(envelope) != 1 || len(envelope["todos"]) == 0 {
		t.Fatalf("top-level list selection must preserve the envelope: %+v", got)
	}
}

func TestNestedJQCompletionAndTodoFlagValues(t *testing.T) {
	for _, tc := range []struct {
		path, flag, prefix, want string
	}{
		{"workspace todo list", "jq", ".todos[].tit", ".todos[].title"},
		{"workspace todo list", "jq", ".todos[0].tit", ".todos[0].title"},
		{"workspace todo list", "jq", ".todos[", ".todos[]"},
		{"workspace schedule", "jq", ".schedules[].tim", ".schedules[].timeRange"},
		{"workspace todo list", "jq", ". | .counts.in", ". | .counts.incomplete"},
		{"workspace todo list", "priority", "m", "medium"},
		{"workspace todo list", "fields", "id,t", "id,title"},
		{"workspace todo list", "fields", "counts,to", "counts,todos"},
		{"catalog bus campuses", "jq", ".[].na", ".[].namePrimary"},
		{"community comment replies", "jq", ".thread[].replies[].bod", ".thread[].replies[].body"},
	} {
		t.Run(tc.path+" "+tc.flag+" "+tc.prefix, func(t *testing.T) {
			root := NewCmdRoot()
			cmd := findCommand(root, strings.Fields(tc.path)...)
			f, ok := cmd.GetFlagCompletionFunc(tc.flag)
			if !ok {
				// Global flag callbacks are registered on the root.
				f, ok = root.GetFlagCompletionFunc(tc.flag)
			}
			if !ok {
				t.Fatalf("no completion for --%s", tc.flag)
			}
			results, directive := f(cmd, nil, tc.prefix)
			if directive&cobra.ShellCompDirectiveNoFileComp == 0 || !slices.ContainsFunc(results, func(r string) bool {
				candidate, _, _ := strings.Cut(r, "\t")
				return candidate == tc.want
			}) {
				t.Fatalf("expected %q in %q", tc.want, results)
			}
		})
	}
}

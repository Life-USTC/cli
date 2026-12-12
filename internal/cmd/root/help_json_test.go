package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func helpResult(t *testing.T, args ...string) specification.Observation {
	t.Helper()
	return specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
}

func TestHelpJSONDescribesCommandsWithoutRunningThem(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"help", "workspace", "todo", "new", "--server", server.URL, "--json"},
		{"workspace", "todo", "create", "--title", "private-title", "--server", server.URL, "--help", "--format", "json"},
	} {
		got := helpResult(t, args...)
		if got.Err != nil || requests.Load() != 0 || strings.Contains(got.Output, server.URL) || strings.Contains(got.Output, "private-title") {
			t.Fatalf("help must be offline and exclude current flag values: %v, requests=%d", got.Err, requests.Load())
		}
		var doc helpTopic
		if err := json.Unmarshal([]byte(got.Output), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Command != "life-ustc workspace todo create" || !slices.Contains(doc.Aliases, "new") || !strings.Contains(doc.Examples, "--title") {
			t.Errorf("unexpected create command: %+v", doc)
		}
	}
}

func TestHelpMetadataMatchesDirectHelpAndFlagDeclarations(t *testing.T) {
	var first helpTopic
	for i, args := range [][]string{
		{"help", "catalog", "bus", "next", "--json"},
		{"catalog", "bus", "next", "--help", "--json"},
	} {
		got := helpResult(t, args...)
		var doc helpTopic
		if got.Err != nil || json.Unmarshal([]byte(got.Output), &doc) != nil {
			t.Fatalf("help failed: %+v", got)
		}
		if i == 0 {
			first = doc
		} else if !reflect.DeepEqual(doc, first) {
			t.Fatal("help command and --help flag disagree")
		}
	}
	if first.Commands == nil || len(first.Commands) != 0 {
		t.Fatal("leaf command should have an empty command array")
	}
	flags := map[string]helpFlag{}
	for _, flag := range first.Flags {
		flags[flag.Name] = flag
	}
	if !flags["from"].Required || !flags["to"].Required || flags["from"].Inherited ||
		!flags["format"].Inherited || flags["format"].Default != "table" {
		t.Fatalf("required, inherited or default flag metadata missing: %+v", flags)
	}

	jq := helpResult(t, "help", "catalog", "bus", "next", "--jq", ".flags[] | select(.required) | .name")
	if jq.Err != nil || jq.Output != "from\nto\n" {
		t.Fatalf("required flag lookup failed: %+v", jq)
	}
}

func TestHelpRejectsUnknownTopicsAndInvalidFilters(t *testing.T) {
	for _, args := range [][]string{
		{"help", "catalog", "does-not-exist", "--json"},
		{"help", "catalog", "bus", "next", "extra"},
		{"help", "catalog", "--jq", "missing_function"},
	} {
		got := helpResult(t, args...)
		if got.Err == nil || got.Output != "" {
			t.Errorf("%v must fail without stdout, got %+v", args, got)
		}
	}
}

func TestHelpDoesNotExposeHiddenCommandsOrFlags(t *testing.T) {
	root := NewCmdRoot()
	root.AddCommand(&cobra.Command{Use: "internal-command", Hidden: true})
	root.Flags().String("internal-flag", "sensitive", "")
	if err := root.Flags().MarkHidden("internal-flag"); err != nil {
		t.Fatal(err)
	}
	got := specification.Execute(t, root, specification.Input{Arguments: []string{"help", "--json"}})
	if got.Err != nil || !strings.Contains(got.Output, `"name": "catalog"`) || strings.Contains(got.Output, "internal-") || strings.Contains(got.Output, "sensitive") {
		t.Fatalf("unexpected root help: %+v", got)
	}
}

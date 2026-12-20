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
	return specification.Capture(t, "table", func() error {
		_, err := Execute(args)
		return err
	})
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
		{"workspace", "todo", "new", "--title", "private-title", "--server", server.URL, "-h", "--jq", "."},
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

func TestFavoriteAliasesShareSavedItemHelp(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, name := range []string{"saved-item", "saved", "favorite", "favorites"} {
		got := helpResult(t, "help", "workspace", name, "--json")
		if got.Err != nil {
			t.Fatalf("%s help: %v", name, got.Err)
		}
		var doc helpTopic
		if err := json.Unmarshal([]byte(got.Output), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Command != "life-ustc workspace saved-item" || (name != "saved-item" && !slices.Contains(doc.Aliases, name)) {
			t.Errorf("%s resolved to %q with aliases %v", name, doc.Command, doc.Aliases)
		}
		list := helpResult(t, "workspace", name, "ls", "--help", "--jq", `.flags[] | select(.name == "type") | .usage`)
		if list.Err != nil || !strings.Contains(list.Output, "organizer") {
			t.Errorf("%s list help is missing the organizer filter: %+v", name, list)
		}
	}
}

func TestCatalogPageHelpLeavesPagingToServer(t *testing.T) {
	for _, topic := range []string{"semester", "course", "section", "teacher"} {
		got := helpResult(t, "help", "catalog", topic, "list", "--json")
		if got.Err != nil {
			t.Fatalf("%s help: %v", topic, got.Err)
		}
		var doc helpTopic
		if err := json.Unmarshal([]byte(got.Output), &doc); err != nil {
			t.Fatal(err)
		}
		var paging []string
		for _, flag := range doc.Flags {
			if flag.Name == "limit" || flag.Name == "page" {
				paging = append(paging, flag.Name)
				if flag.Default != "" || flag.Required || !strings.Contains(flag.Usage, "1-100") {
					t.Errorf("%s misleading paging flag: %+v", topic, flag)
				}
			}
		}
		if !slices.Contains(paging, "limit") || !slices.Contains(paging, "page") {
			t.Errorf("%s missing paging flags: %v", topic, paging)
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

	for _, args := range [][]string{
		{"help", "catalog", "bus", "next"},
		{"catalog", "bus", "next", "--help"},
	} {
		jq := helpResult(t, append(args, "--jq", ".flags[] | select(.required) | .name")...)
		if jq.Err != nil || jq.Output != "from\nto\n" {
			t.Fatalf("required flag lookup for %v failed: %+v", args, jq)
		}
	}
}

func TestInlineHelpParsesFilterAfterBooleanFlag(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		got := helpResult(t, flag, "--jq", ".command")
		if got.Err != nil || got.Output != "life-ustc\n" {
			t.Fatalf("root %s: %+v", flag, got)
		}
		// The filter matches an existing subcommand. It must still reach jq.
		got = helpResult(t, "catalog", "bus", flag, "--jq", "next")
		if got.Err == nil || !strings.Contains(got.Err.Error(), "invalid --jq") || got.Output != "" {
			t.Fatalf("nested %s: %+v", flag, got)
		}
	}
}

func TestHelpRejectsUnknownTopicsAndInvalidFilters(t *testing.T) {
	for _, args := range [][]string{
		{"help", "catalog", "does-not-exist", "--json"},
		{"help", "catalog", "bus", "next", "extra"},
		{"help", "catalog", "--jq", "missing_function"},
		{"catalog", "--help", "--jq", "missing_function"},
		{"catalog", "--help", "--jq", "["},
		{"catalog", "--help", "--jq", "  "},
		{"catalog", "--help", "--jq", `error("runtime")`},
		{"catalog", "--help", "--format", "invalid", "--json"},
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

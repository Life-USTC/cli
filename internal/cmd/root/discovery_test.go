package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestHelpSearchFindsChineseEnglishAndPreviousCommands(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"班车", []string{"catalog bus", "portal bus schedule", "workspace bus-preferences"}},
		{"补全", []string{"completion install"}},
		{"门户登录", []string{"portal auth login"}},
		{"同步", []string{"sync curriculum", "sync homework", "workspace school sync", "workspace school homework sync"}},
		{"SHUTTLE", []string{"catalog bus", "workspace bus-preferences"}},
		{"bus set-preferences", []string{"workspace bus-preferences set"}},
		{"life-ustc calendar import-codes", []string{"workspace subscription import"}},
		{"成绩", []string{"portal academic scores", "workspace school score"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			got := helpResult(t, "help", "search", tc.query, "--jq", ".[].command", "--server", server.URL)
			if got.Err != nil || requests.Load() != 0 || strings.Contains(got.Output, server.URL) {
				t.Fatalf("offline search failed: %+v, requests=%d", got, requests.Load())
			}
			commands := strings.Split(strings.TrimSpace(got.Output), "\n")
			for _, want := range tc.want {
				if !slices.Contains(commands, "life-ustc "+want) {
					t.Errorf("missing %q in %v", want, commands)
				}
			}
		})
	}
}

func TestHelpSearchEmptyResultsAreAnArray(t *testing.T) {
	got := helpResult(t, "help", "search", "does-not-match-any-command", "--json")
	if got.Err != nil || strings.TrimSpace(got.Output) != "[]" {
		t.Fatalf("empty search returned %+v", got)
	}
}

func TestHelpTreeShowsCanonicalVisibleCommands(t *testing.T) {
	got := helpResult(t, "help", "tree", "catalog", "bus")
	for _, line := range []string{"life-ustc catalog bus", "├── timetable", "└── campuses"} {
		if got.Err != nil || !strings.Contains(got.Output, line) {
			t.Errorf("missing %q in %+v", line, got)
		}
	}
	root := NewCmdRoot()
	bus := findCommand(root, "catalog", "bus")
	bus.AddCommand(&cobra.Command{Use: "internal-command", Hidden: true, Run: func(*cobra.Command, []string) {
		t.Fatal("help executed an internal command")
	}})
	doc := specification.Execute(t, root, specification.Input{Arguments: []string{"help", "tree", "catalog", "bus", "q", "--json"}})
	var tree commandTree
	if doc.Err != nil || json.Unmarshal([]byte(doc.Output), &tree) != nil {
		t.Fatalf("invalid tree output: %+v", doc)
	}
	if tree.Command != "life-ustc catalog bus timetable" || tree.Commands == nil || len(tree.Commands) != 0 {
		t.Fatalf("wrong canonical leaf: %+v", tree)
	}
	for _, action := range [][]string{
		{"help", "tree", "catalog", "bus", "--json"},
		{"help", "search", "internal-command", "--json"},
	} {
		got := specification.Execute(t, root, specification.Input{Arguments: action})
		if got.Err != nil || strings.Contains(got.Output, "internal-command") {
			t.Fatalf("hidden command leaked in %+v", got)
		}
	}
}

func TestHelpTreeFiltersSubcommandsThroughJQ(t *testing.T) {
	got := helpResult(t, "help", "tree", "catalog", "bus", "--jq", ".commands[].name")
	if got.Err != nil || got.Output != "timetable\nnext\ncampuses\n" {
		t.Fatalf("unexpected tree JSON: %+v", got)
	}
}

func TestOldCommandsSuggestReplacementWithoutRunningIt(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	for _, tc := range []struct {
		old  []string
		want string
	}{
		{[]string{"bus"}, "life-ustc catalog bus"},
		{[]string{"bus", "query"}, "life-ustc catalog bus timetable"},
		{[]string{"bus", "preferences"}, "life-ustc workspace bus-preferences get"},
		{[]string{"bus", "--no-color", "set-preferences"}, "life-ustc workspace bus-preferences set"},
		{[]string{"auth", "login"}, "life-ustc account login"},
		{[]string{"course", "view"}, "life-ustc catalog course get"},
		{[]string{"calendar", "set"}, "life-ustc workspace subscription add"},
		{[]string{"todo", "delete", "private-id"}, "life-ustc workspace todo delete"},
	} {
		t.Run(strings.Join(tc.old, " "), func(t *testing.T) {
			args := append([]string{"--server", server.URL}, tc.old...)
			cmd, err := Execute(args)
			hint := LegacyCommandHint(cmd, args)
			if err == nil || requests.Load() != 0 || !strings.Contains(hint, "'"+tc.want+"'") ||
				strings.Contains(hint, server.URL) || strings.Contains(hint, "private-id") {
				t.Fatalf("err=%v, hint=%q, requests=%d", err, hint, requests.Load())
			}
		})
	}
}

func TestOldCommandHelpSuggestsSafeHelp(t *testing.T) {
	got := helpResult(t, "help", "bus", "set-preferences")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "life-ustc workspace bus-preferences set --help") || got.Output != "" {
		t.Fatalf("old help path returned %+v", got)
	}
}

func TestMigrationIgnoresFlagValuesAsCommands(t *testing.T) {
	root := NewCmdRoot()
	for _, args := range [][]string{
		{"--server", "bus", "unknown"},
		{"--jq", "bus", "unknown"},
		{"workspace", "todo", "bus"},
		{"auth", "status"},
	} {
		if hint := LegacyCommandHint(root, args); hint != "" {
			t.Errorf("%v produced unexpected hint %s", args, hint)
		}
	}
}

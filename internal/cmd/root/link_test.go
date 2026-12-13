package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestCatalogLinkSearch(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tt := range []struct {
		name          string
		flags         []string
		query, locale string
	}{
		{"default", []string{"--json"}, "", ""},
		{"pinyin", []string{"-q", " tushuguan ", "--locale", "zh-cn", "--json"}, "tushuguan", "zh-cn"},
		{"unicode and symbols", []string{"--query", "图书馆 + A&B", "--json"}, "图书馆 + A&B", ""},
		{"English", []string{"--locale", "en-US", "--json"}, "", "en-us"},
		{"filter", []string{"--query", "library", "--locale", "en-us", "--jq", ".links[].url"}, "library", "en-us"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				q := r.URL.Query()
				if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/links" || r.Header.Get("Authorization") != "" ||
					q.Get("query") != tt.query || q.Has("query") != (tt.query != "") || q.Get("locale") != tt.locale || q.Has("locale") != (tt.locale != "") {
					t.Errorf("unexpected public request %s %s", r.Method, r.URL)
				}
				if tt.name == "default" && r.URL.RawQuery != "" {
					t.Error("unfiltered listing sent query parameters")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"links":[{"title":"Library","slug":"library","url":"https://lib.example/"}]}`))
			}))
			t.Cleanup(srv.Close)
			args := append([]string{"catalog", "link", "--server", srv.URL}, tt.flags...)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			if got.Err != nil || calls.Load() != 1 {
				t.Fatalf("calls=%d error=%v", calls.Load(), got.Err)
			}
			if tt.name == "filter" {
				if got.Output != "https://lib.example/\n" {
					t.Fatalf("filtered output = %q", got.Output)
				}
			} else if !json.Valid([]byte(got.Output)) || !strings.Contains(got.Output, `"library"`) {
				t.Fatalf("JSON output = %q", got.Output)
			}
		})
	}
}

func TestCatalogLinkRejectsMalformedFiltersBeforeReading(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	for _, flags := range [][]string{{"--locale", "fr-fr"}, {"--locale", ""}, {"--query", " \t "}} {
		args := append([]string{"catalog", "link", "--server", srv.URL}, flags...)
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if got.Err == nil || !strings.Contains(got.Err.Error(), flags[0]) || got.Output != "" || calls.Load() != 0 {
			t.Fatalf("%v calls=%d result=%+v", flags, calls.Load(), got)
		}
	}
}

func TestLocaleCompletion(t *testing.T) {
	root := NewCmdRoot()
	for _, path := range []string{
		"catalog link", "catalog metadata", "catalog section", "catalog section list", "catalog section get",
		"catalog course", "catalog course list", "catalog course get",
		"catalog teacher", "catalog teacher list", "catalog teacher get",
		"catalog section schedules", "catalog schedule", "catalog schedule list", "workspace schedule",
	} {
		cmd := findCommand(root, strings.Fields(path)...)
		if cmd == nil {
			t.Fatalf("missing command %s", path)
		}
		complete, ok := cmd.GetFlagCompletionFunc("locale")
		if !ok {
			t.Fatalf("%s missing --locale completion", path)
		}
		values, directive := complete(cmd, nil, "EN")
		if len(values) != 1 || !strings.HasPrefix(values[0], "en-us\t") || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Fatalf("%s locale completion=%v directive=%v", path, values, directive)
		}
		values, directive = complete(cmd, nil, "fr")
		if len(values) != 1 || !strings.Contains(values[0], "zh-cn or en-us") || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Fatalf("%s unknown locale guidance=%v directive=%v", path, values, directive)
		}
	}
}

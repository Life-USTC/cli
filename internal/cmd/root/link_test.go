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

func TestCatalogLinkKeepsWholeURLAndSlug(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	address := "https://lib.example/" + strings.Repeat("%e5%9b%be", 18) + "?ref=a&lang=zh"
	const slug = "west-study-room-booking"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("public catalog unexpectedly used a saved session")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"links":[{"title":"图书馆\u001b[2J","group":"study","slug":"` + slug + `","url":"` + address + `"}]}`))
	}))
	t.Cleanup(srv.Close)
	saveTestCredentials(t, srv.URL)
	got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: []string{"catalog", "link", "--server", srv.URL}})
	if got.Err != nil || !strings.Contains(got.Output, "图书馆 · Study") || strings.Contains(got.Output, "\x1b") ||
		!strings.Contains(got.Output, "\n"+address+"\nSlug: "+slug+"\n") {
		t.Fatalf("output=%q error=%v", got.Output, got.Err)
	}
}

func TestWorkspaceLinkPins(t *testing.T) {
	const saved = `{"pinnedSlugs":["library","study"],"maxPinnedLinks":2,"error":null}`
	const removed = `{"pinnedSlugs":[],"maxPinnedLinks":2,"error":null}`
	for _, tt := range []struct {
		name           string
		args           []string
		response, want string
	}{
		{"ordered list", []string{"list"}, saved, "Pinned websites (2 of 2)\n  library\n  study\n"},
		{"existing pin keeps its place", []string{"pin", " library "}, saved, "Pinned library\nPinned websites (2 of 2)\n  library\n  study\n"},
		{"last pin removed", []string{"unpin", "library"}, removed, "Unpinned library\nPinned websites (0 of 2)\n"},
		{"filter", []string{"pin", "library", "--jq", ".pinnedSlugs[]"}, saved, "library\nstudy\n"},
		{"JSON", []string{"unpin", "library", "--json"}, removed, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := runLinkPins(t, tt.args, http.StatusOK, tt.response)
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			if tt.want != "" {
				if !strings.HasSuffix(got.Output, tt.want) {
					t.Fatalf("output=%q, want %q", got.Output, tt.want)
				}
				return
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(got.Output), &fields); err != nil || len(fields) != 3 ||
				string(fields["pinnedSlugs"]) != "[]" || string(fields["maxPinnedLinks"]) != "2" || string(fields["error"]) != "null" {
				t.Fatalf("incomplete JSON %q", got.Output)
			}
		})
	}
}

func TestWorkspaceLinkPinFailures(t *testing.T) {
	const hint = "life-ustc workspace link-pin list"
	for _, tt := range []struct {
		name, action string
		status       int
		body, want   string
	}{
		{"invalid slug", "pin", 400, `{"error":"sensitive"}`, "catalog link"},
		{"timeout", "pin", 408, "sensitive", hint},
		{"lost response", "unpin", 503, "sensitive", hint},
		{"malformed response", "pin", 200, "sensitive", hint},
		{"missing status", "pin", 200, `{"pinnedSlugs":["library"],"maxPinnedLinks":4}`, hint},
		{"error status", "pin", 200, `{"pinnedSlugs":["library"],"maxPinnedLinks":4,"error":"sensitive"}`, hint},
		{"missing state", "unpin", 200, `{"maxPinnedLinks":4,"error":null}`, hint},
		{"null state", "unpin", 200, `{"pinnedSlugs":null,"maxPinnedLinks":4,"error":null}`, hint},
		{"missing capacity", "unpin", 200, `{"pinnedSlugs":[],"error":null}`, hint},
		{"over capacity", "pin", 200, `{"pinnedSlugs":["library","other"],"maxPinnedLinks":1,"error":null}`, hint},
		{"duplicate", "pin", 200, `{"pinnedSlugs":["library","library"],"maxPinnedLinks":4,"error":null}`, hint},
		{"absent after pin", "pin", 200, `{"pinnedSlugs":["sensitive"],"maxPinnedLinks":4,"error":null}`, hint},
		{"present after unpin", "unpin", 200, `{"pinnedSlugs":["library"],"maxPinnedLinks":4,"error":null}`, hint},
		{"unsafe list", "list", 200, `{"pinnedSlugs":["sensitive\n"],"maxPinnedLinks":4,"error":null}`, "could not verify"},
		{"read failure", "list", 500, "sensitive", "could not read"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{tt.action}
			if tt.action != "list" {
				args = append(args, "library", "--json")
			}
			got := runLinkPins(t, args, tt.status, tt.body)
			if got.Output != "" || got.Err == nil || strings.Contains(got.Err.Error(), "sensitive") || !strings.Contains(got.Err.Error(), tt.want) {
				t.Fatalf("output=%q error=%v", got.Output, got.Err)
			}
		})
	}
}

func runLinkPins(t *testing.T, args []string, status int, response string) specification.Observation {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.RequestURI() != "/api/workspace/link-pins" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Error("wrong endpoint or session")
		}
		if args[0] == "list" {
			if r.Method != http.MethodGet {
				t.Errorf("list method=%s", r.Method)
			}
		} else if r.Method != http.MethodPost || r.Header.Get("Accept") != "application/json" ||
			r.ParseForm() != nil || len(r.PostForm) != 3 || r.PostForm.Get("action") != args[0] ||
			r.PostForm.Get("slug") != "library" || r.PostForm.Get("returnTo") != "/" {
			t.Errorf("invalid pin request %s %v", r.Method, r.PostForm)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)
	saveTestCredentials(t, srv.URL)
	input := append([]string{"workspace", "link-pin", "--server", srv.URL}, args...)
	got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: input})
	if calls.Load() != 1 {
		t.Fatalf("expected one request, got %d", calls.Load())
	}
	return got
}

func TestWorkspaceLinkPinRejectsIncompleteSlugsBeforeAuthentication(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, args := range [][]string{{"pin", " "}, {"pin", "library…"}, {"unpin", "lib\nrary"}} {
		input := append([]string{"workspace", "link-pin"}, args...)
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: input})
		if got.Err == nil || !strings.Contains(got.Err.Error(), "copy a complete slug") {
			t.Fatalf("%q: error=%v", args, got.Err)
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

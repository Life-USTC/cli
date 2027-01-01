package root

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/cmd/account"
	"github.com/Life-USTC/CLI/internal/cmd/catalog"
	"github.com/Life-USTC/CLI/internal/cmd/community"
	"github.com/Life-USTC/CLI/internal/cmd/workspace"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/spf13/cobra"
)

func testWebRoot(open func(context.Context, string) error) *cobra.Command {
	root := &cobra.Command{Use: "life-ustc", SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().String("server", "", "")
	root.PersistentFlags().Bool("json", false, "")
	root.PersistentFlags().String("jq", "", "")
	root.PersistentFlags().String("fields", "", "")
	root.PersistentFlags().String("format", "table", "")
	root.PersistentFlags().String("template", "", "")
	root.PersistentFlags().Bool("no-input", false, "")
	root.AddCommand(catalog.NewCmdCatalog(), workspace.NewCmdWorkspace(), community.NewCmdCommunity(), account.NewCmdAccount())
	registerWebWithOpener(root, open)
	return root
}

func TestWebBuildsPageWithoutAPIRead(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer server.Close()
	for _, tc := range []struct {
		command []string
		want    string
	}{
		{[]string{"catalog", "bus"}, "/catalog/bus"},
		{[]string{"catalog", "bus", "next", "--from", "1", "--to", "2"}, "/catalog/bus?from=1&to=2"},
		{[]string{"catalog", "bus", "timetable", "--date", "2027-01-02"}, "/catalog/bus?date=2027-01-02"},
		{[]string{"catalog", "course", "show", "000123"}, "/catalog/courses/123"},
		{[]string{"catalog", "section", "schedules", "42"}, "/catalog/sections/42/schedule"},
		{[]string{"catalog", "room", "map", "A1&date=anything"}, "/campus/map?room=A1%26date%3Danything"},
		{[]string{"catalog", "young-organizer", "get", "a#b?"}, "/catalog/young-organizers/a%23b%3F"},
		{[]string{"workspace", "todo", "get", "todo &+?="}, "/workspace/todos#todo=todo+%26%2B%3F%3D"},
		{[]string{"workspace", "saved-item", "list"}, "/search?list=saved"},
		{[]string{"workspace", "link-pin", "list"}, "/catalog/links?list=pinned"},
		{[]string{"account", "profile"}, "/account/settings/profile"},
		{[]string{"community", "comment", "get", "comment-id"}, "/community/comments/comment-id"},
	} {
		t.Run(strings.Join(tc.command, " "), func(t *testing.T) {
			var targets []string
			root := testWebRoot(func(_ context.Context, target string) error {
				targets = append(targets, target)
				return nil
			})
			root.SetArgs(append(tc.command, "--web", "--server", server.URL+"/"))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if len(targets) != 1 || targets[0] != server.URL+tc.want {
				t.Fatalf("launched %q, want %q", targets, server.URL+tc.want)
			}
			if strings.Contains(tc.want, "#") {
				parsed, err := url.Parse(targets[0])
				if err != nil || parsed.RequestURI() != "/workspace/todos" || parsed.RawFragment == "" {
					t.Fatalf("todo ID escaped the fragment: %q", targets[0])
				}
			}
		})
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("--web triggered %d API requests", got)
	}
}

func TestWebUsesConfiguredOrigin(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	t.Setenv("LIFE_USTC_SERVER", "")
	if err := config.SaveConfig(&config.Config{Server: "https://life.example:8443"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		explicit string
		want     string
	}{
		{"", "https://life.example:8443/catalog/bus"},
		{"http://localhost:8100", "http://localhost:8100/catalog/bus"},
	} {
		var target string
		root := testWebRoot(func(_ context.Context, next string) error {
			target = next
			return nil
		})
		args := []string{"catalog", "bus", "--web", "--json=false"}
		if tc.explicit != "" {
			args = append(args, "--server", tc.explicit)
		}
		root.SetArgs(args)
		if err := root.Execute(); err != nil || target != tc.want {
			t.Fatalf("launch = %q, err = %v, want %q", target, err, tc.want)
		}
	}
}

func TestWebRejectsAmbiguousFlagsAndUnsafeURLs(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct {
		command []string
		extra   []string
		want    string
	}{
		{[]string{"catalog", "bus"}, []string{"--server", "https://secret-marker@localhost"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--server", "https://localhost/?q=secret-marker"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--server", "https://localhost/#secret-marker"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--server", "https://localhost/secret-marker"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--server", "file:///secret-marker"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--server", "https://localhost:65536"}, "server origin"},
		{[]string{"catalog", "bus"}, []string{"--json"}, "with --json"},
		{[]string{"catalog", "bus"}, []string{"--format=json"}, "with --format=json"},
		{[]string{"catalog", "bus"}, []string{"--jq", "."}, "with --jq"},
		{[]string{"catalog", "bus"}, []string{"--fields", "routes"}, "with --fields"},
		{[]string{"catalog", "bus"}, []string{"--template", "{{ . }}"}, "with --template"},
		{[]string{"catalog", "bus"}, []string{"--no-input"}, "with --no-input"},
		{[]string{"catalog", "course"}, []string{"--interactive"}, "with --interactive"},
		{[]string{"catalog", "bus"}, []string{"--from", "1", "--to", "1"}, "different campuses"},
		{[]string{"catalog", "bus", "timetable"}, []string{"--date", "secret-marker"}, "YYYY-MM-DD"},
		{[]string{"catalog", "bus", "next"}, []string{"--to", "2"}, "required"},
		{[]string{"catalog", "publication", "get", "../secret-marker"}, nil, "invalid record identifier"},
		{[]string{"workspace", "todo", "get", "."}, nil, "invalid record identifier"},
		{[]string{"catalog", "teacher", "get", "secret-marker"}, nil, "decimal integer"},
	} {
		t.Run(strings.Join(tc.command, " ")+" "+strings.Join(tc.extra, " "), func(t *testing.T) {
			root := testWebRoot(func(_ context.Context, _ string) error {
				t.Fatal("invalid command launched the browser")
				return nil
			})
			root.SetArgs(append(append(tc.command, "--web"), tc.extra...))
			err := root.Execute()
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret-marker") {
				t.Fatalf("error = %v, want sanitized error containing %q", err, tc.want)
			}
		})
	}
}

func TestWebFlagOnlyAffectsMappedQueries(t *testing.T) {
	root := testWebRoot(launchWebBrowser)
	for _, path := range []string{
		"account login", "account token", "account logout",
		"workspace todo create", "workspace todo delete", "workspace upload download",
		"workspace calendar export", "workspace subscription add", "community comment create",
	} {
		if cmd := findCommand(root, strings.Fields(path)...); cmd == nil || cmd.Flags().Lookup("web") != nil {
			t.Fatalf("unexpected --web on %q", path)
		}
	}
	original := errors.New("regular query")
	cmd := &cobra.Command{RunE: func(*cobra.Command, []string) error { return original }}
	addWebFlag(cmd, nil, func(_ context.Context, _ string) error {
		t.Fatal("a bare query launched the browser")
		return nil
	})
	if err := cmd.RunE(cmd, nil); !errors.Is(err, original) {
		t.Fatalf("regular query = %v", err)
	}
}

package young_organizer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestBuildListParamsMapsSearchAndPagination(t *testing.T) {
	params, err := buildListParams(listOpts{search: "学生会", page: 2, pageSize: 25})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"search": "学生会", "page": "2", "pageSize": "25"} {
		if got := params.Get(key); got != want {
			t.Errorf("params[%s] = %q, want %q", key, got, want)
		}
	}
}

func TestBuildListParamsRejectsNegativePagination(t *testing.T) {
	if _, err := buildListParams(listOpts{page: -1}); err == nil {
		t.Fatal("negative page accepted")
	}
	if _, err := buildListParams(listOpts{pageSize: -1}); err == nil {
		t.Fatal("negative limit accepted")
	}
}

func TestOrganizerListUsesPublicEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-organizers" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		if got := r.URL.Query().Get("search"); got != "学生会" {
			t.Fatalf("search = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"pageSize":20,"total":0,"totalPages":1}}`)
	}))
	defer server.Close()
	client, err := api.NewTypedClient(server.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	params, err := buildListParams(listOpts{search: "学生会"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fetchOrganizerPage(t.Context(), client, params); err != nil {
		t.Fatal(err)
	}
}

func TestOrganizerListKeepsLiteralIDsAndCounts(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const id = "2026-12-14T01:20:00Z"
	const name = "中国科学技术大学青年志愿服务与科普实践活动招募暨总结表彰大会"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-organizers" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"`+id+`","name":"\u001b[31m`+name+`\u001b[0m","totalCount":61,"activeCount":23,"upcomingCount":11,"historyCount":38}],"pagination":{"page":1,"pageSize":5,"total":1,"totalPages":1}}`)
	}))
	defer server.Close()
	run := func(format string) string {
		got := specification.Execute(t, NewCmdYoungOrganizer(), specification.Input{
			ServerURL: server.URL, Format: format, Arguments: []string{"list", "--limit", "5"},
		})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		return got.Output
	}
	out := run("table")
	for _, value := range []string{name, "Organizer ID", id, "Total", "61", "Signup list", "23", "Upcoming", "11", "History", "38"} {
		if !strings.Contains(out, value) {
			t.Errorf("missing %q in %q", value, out)
		}
	}
	if strings.Contains(out, "\x1b[31m") || !strings.Contains(run("json"), `\u001b[31m`+name) {
		t.Fatalf("expected control characters only in the raw JSON, got %q", out)
	}
}

func TestOrganizerGetUsesMetadataWithoutEmbeddedEvents(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/catalog/young-organizers/org-1":
			_, _ = io.WriteString(w, `{"id":"org-1","name":"Students Union","normalizedName":"students union","totalCount":1,"activeCount":1,"upcomingCount":1,"historyCount":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := &cobra.Command{Use: "test"}
	root.PersistentFlags().String("server", server.URL, "")
	root.AddCommand(NewCmdYoungOrganizer())
	root.SetArgs([]string{"young-organizer", "get", "org-1"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
}

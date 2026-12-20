package workspace

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"
)

func savedCommand(t *testing.T, handler http.HandlerFunc) func(...string) error {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Error("missing access token")
		}
		if got := r.Header.Get("Accept"); got != openapi.FavoritesMediaType+", application/json;q=0.9" {
			t.Errorf("unexpected Accept header %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	if err := config.SaveCredentials(server.URL, &config.Credential{AccessToken: "access-token", ExpiresAt: float64(time.Now().Add(time.Hour).Unix())}); err != nil {
		t.Fatal(err)
	}
	return func(args ...string) error {
		root := &cobra.Command{Use: "test", SilenceUsage: true, SilenceErrors: true}
		root.PersistentFlags().String("server", server.URL, "")
		root.AddCommand(NewCmdWorkspace())
		root.SetArgs(append([]string{"workspace", "saved-item"}, args...))
		return root.Execute()
	}
}

func TestSavedItemMethodsAndPublicIDs(t *testing.T) {
	for _, tc := range []struct {
		action, kind, id, canonical, method string
		saved                               bool
	}{
		{"get", "section", "9902001", "9902001", "GET", false},
		{"add", "course", "9901002", "9901002", "PUT", true},
		{"remove", "teacher", "2", "2", "DELETE", false},
		{"add", "event", "01讲座%20", "01讲座%20", "PUT", true},
		{"get", "organizer", "club-2", "club-2", "GET", false},
		{"add", "organizer", "school:fixture-%25", "school:fixture-%25", "PUT", true},
		{"remove", "organizer", "school:%E6%A0%A1%2F1", "school:%E6%A0%A1%2F1", "DELETE", false},
		{"get", "publication", "007", "007", "GET", true},
		{"add", "room", "３a204", "3A204", "PUT", true},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var count atomic.Int32
			run := savedCommand(t, func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				expected := "/api/workspace/saved-items/" + tc.kind + "/" + url.PathEscape(tc.canonical)
				if r.Method != tc.method || r.URL.RequestURI() != expected || r.ContentLength != 0 {
					t.Errorf("request %s %s", r.Method, r.URL)
				}
				if tc.kind == "organizer" {
					w.Header().Set("Content-Type", openapi.FavoritesMediaType)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"id": tc.canonical, "type": tc.kind, "saved": tc.saved})
			})
			if err := run(tc.action, tc.kind, tc.id); err != nil {
				t.Fatal(err)
			}
			if count.Load() != 1 {
				t.Error("expected exactly one request")
			}
		})
	}
}

func TestSavedItemSearchPaginationUsesTheWholeRecordPath(t *testing.T) {
	var calls atomic.Int32
	run := savedCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/workspace/saved-items" || r.Method != "GET" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		q := r.URL.Query()
		if q.Get("search") != "信息 + 安全" {
			t.Errorf("search %s", q)
		}
		switch calls.Add(1) {
		case 1, 2:
			kind, directory := "event", "young-events"
			p := q.Get("page")
			if p == "2" {
				kind, directory = "course", "courses"
			} else if p != "1" {
				t.Errorf("page %q", p)
			}
			if q.Get("pageSize") != "100" || q.Has("type") {
				t.Errorf("unexpected query %s", q)
			}
			_, _ = fmt.Fprintf(w, `{"data":[{"id":"1","type":"%s","title":"信息","path":"/catalog/%s/1","subtitle":null,"savedAt":"2026-12-20T09:10:11Z"}],"pagination":{"page":%s,"pageSize":100,"total":2,"totalPages":2}}`, kind, directory, p)
		case 3:
			if q.Get("type") != "section" || q.Get("page") != "2" || q.Get("pageSize") != "10" {
				t.Errorf("unexpected query %s", q)
			}
			_, _ = fmt.Fprint(w, `{"data":[],"pagination":{"page":2,"pageSize":10,"total":10,"totalPages":1}}`)
		default:
			t.Error("unexpected extra page")
		}
	})
	for _, args := range [][]string{{"list", "--search", "信息 + 安全"}, {"list", "--type", "section", "--search", "信息 + 安全", "--page", "2", "--limit", "10"}} {
		if err := run(args...); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 3 {
		t.Error("expected two pages and one bounded request")
	}
}

func TestSavedOrganizerFilter(t *testing.T) {
	run := savedCommand(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("type") != "organizer" || r.Method != "GET" || r.URL.Path != "/api/workspace/saved-items" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", openapi.FavoritesMediaType)
		_, _ = fmt.Fprint(w, `{"data":[{"id":"school:fixture-%25","type":"organizer","title":"学生会","path":"/catalog/young-organizers/school%3Afixture-%2525","subtitle":null,"savedAt":"2026-12-20T09:10:11Z"}],"pagination":{"page":1,"pageSize":10,"total":1,"totalPages":1}}`)
	})
	if err := run("list", "--type", "organizer", "--limit", "10"); err != nil {
		t.Fatal(err)
	}
}

func TestSavedItemRejectsInvalidQueriesBeforeSending(t *testing.T) {
	run := savedCommand(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid request was sent") })
	for _, args := range [][]string{{"list", "--page", "101"}, {"list", "--limit", "101"}, {"list", "--search", strings.Repeat("校", 201)}, {"list", "--type", "unknown"}, {"get", "organizer", "school:"}, {"add", "organizer", "school:%"}, {"remove", "organizer", "school:%FF"}, {"add", "section", "001"}, {"remove", "teacher", "-1"}, {"get", "course", "2147483648"}, {"get", "unknown", "1"}, {"add", "room", "A--B"}, {"add", "event", "a/b"}, {"get", "publication", ".."}} {
		if run(args...) == nil {
			t.Errorf("accepted invalid %q", args)
		}
	}
}

func TestSavedItemNeverConfirmsUnrelatedOrUnverifiedReplies(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{200, `{"id":"1","type":"teacher","saved":true}`},
		{200, `{"id":"2","type":"course","saved":true}`},
		{200, `{"id":"1","type":"course","saved":false}`},
		{200, `{"id":"1","type":"course"}`},
		{401, `{"error":"private-details"}`}, {403, `{"error":"private-details"}`}, {500, `{"error":"private-details"}`},
	} {
		run := savedCommand(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code); _, _ = fmt.Fprint(w, tc.body) })
		if tc.code == 200 && tc.body == `{"id":"1","type":"course"}` {
			if err := run("remove", "course", "1"); err == nil {
				t.Error("missing saved field must not confirm removal")
			}
		}
		err := run("add", "course", "1")
		if err == nil || strings.Contains(err.Error(), "private-details") {
			t.Fatalf("unexpected reply %v", err)
		}
		if (tc.code == 401 || tc.code == 403) && !strings.Contains(err.Error(), "account login") {
			t.Error("no permissions recovery")
		}
	}
}

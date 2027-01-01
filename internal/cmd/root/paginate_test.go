package root

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestPaginateCommandsReadMultiplePages(t *testing.T) {
	for _, tc := range []struct {
		cmd, path, queryKey, queryValue string
		auth                            bool
	}{
		{"catalog course list --locale en-us", "/api/catalog/courses", "locale", "en-us", false},
		{"catalog section --semester-id 9", "/api/catalog/sections", "semesterId", "9", false},
		{"catalog teacher ls --search 陈", "/api/catalog/teachers", "name", "陈", false},
		{"workspace saved-item list --type course", "/api/workspace/saved-items", "type", "course", true},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := int(calls.Add(1))
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != tc.path || q.Get("page") != strconv.Itoa(page) ||
					q.Get("pageSize") != "100" || q.Get(tc.queryKey) != tc.queryValue {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				if (r.Header.Get("Authorization") != "") != tc.auth {
					t.Error("unexpected request authentication")
				}
				doc := map[string]any{
					"data": []map[string]any{{
						"id": page, "jwId": page,
						"path": fmt.Sprintf("/catalog/courses/%d", page), "namePrimary": "Course",
					}},
					"pagination": map[string]int{"page": page, "pageSize": 100, "total": 3, "totalPages": 3},
				}
				w.Header().Set("Content-Type", "application/json")
				if tc.auth {
					row := doc["data"].([]map[string]any)[0]
					row["id"] = strconv.Itoa(page)
					row["type"] = "course"
				}
				if err := json.NewEncoder(w).Encode(doc); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			args := append(strings.Fields(tc.cmd), "--paginate", "--server", server.URL, "--jq", "[.data|length]")
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			var result []int
			if got.Err != nil || json.Unmarshal([]byte(got.Output), &result) != nil ||
				len(result) != 1 || result[0] != 3 || calls.Load() != 3 {
				t.Fatalf("got %+v and %d requests", got, calls.Load())
			}
		})
	}
}

func TestTodoPaginateLimitIsTotal(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := int(calls.Add(1))
		q := r.URL.Query()
		if r.URL.Path != "/api/workspace/todos" || q.Get("page") != strconv.Itoa(page) || q.Get("pageSize") != "100" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(todoPage(page, 100)); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	got := todoCommand(t, server.URL, "list", "--paginate", "--limit", "120", "--jq", "[.todos[-1].id, (.todos|length), .pagination.total]")
	var result []any
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &result) != nil ||
		len(result) != 3 || result[0] != "t-120" || result[1] != float64(120) || result[2] != float64(205) ||
		calls.Load() != 2 {
		t.Fatalf("got %+v and %d requests", got, calls.Load())
	}
}

func TestPaginateRejectsConflictsBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()
	for _, cmd := range []string{
		"catalog course list --paginate --page 2",
		"catalog teacher --interactive --paginate",
		"catalog young-event --paginate --limit 0",
		"workspace todo --paginate --page 1",
		"workspace saved-item list --paginate --limit 0",
		"workspace calendar events --paginate --page 2",
	} {
		args := append(strings.Fields(cmd), "--server", server.URL)
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if got.Err == nil || !strings.Contains(got.Err.Error(), "--paginate") {
			t.Errorf("%s got %+v", cmd, got)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid arguments sent %d requests", calls.Load())
	}
}

func TestClientActivityPaginatePreservesResumeCursor(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := int(calls.Add(1))
		query := r.URL.Query()
		size := 50
		cursor := "initial"
		if page == 2 {
			size = 2
			cursor = "next-1"
		}
		if r.URL.Path != "/api/account/client-activity" || query.Get("limit") != strconv.Itoa(size) ||
			query.Get("cursor") != cursor || r.Header.Get("Authorization") == "" {
			t.Errorf("unexpected request %s", r.URL)
		}
		items := make([]map[string]any, size)
		for i := range items {
			items[i] = map[string]any{"id": fmt.Sprintf("entry-%d-%d", page, i)}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"items": items, "nextCursor": fmt.Sprintf("next-%d", page),
		}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	got := runAccount(t, "client", "activity", "--server", server.URL, "--paginate",
		"--limit", "52", "--cursor", "initial", "--jq", "[(.items|length), .nextCursor]")
	var result []any
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &result) != nil ||
		len(result) != 2 || result[0] != float64(52) || result[1] != "next-2" || calls.Load() != 2 {
		t.Fatalf("got %+v and %d requests", got, calls.Load())
	}
}

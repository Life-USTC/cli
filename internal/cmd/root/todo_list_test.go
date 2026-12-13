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
)

// The fixture has 205 matching tasks plus 32 completed ones. Only task 205
// is high priority. The legacy reply would stop after the first 100.
func todoPage(page, size int) map[string]any {
	first := (page-1)*size + 1
	rows := []map[string]any{}
	for id := first; id <= min(first+size-1, 205); id++ {
		priority := "medium"
		if id == 205 {
			priority = "high"
		}
		rows = append(rows, map[string]any{
			"id": fmt.Sprintf("t-%d", id), "title": fmt.Sprintf("Lecture %d", id),
			"priority": priority, "futureField": "kept",
		})
	}
	return map[string]any{
		"data":       rows,
		"meta":       map[string]any{"counts": map[string]int{"incomplete": 205, "completed": 32, "overdue": 0}},
		"pagination": map[string]int{"total": 205, "page": page, "pageSize": size, "totalPages": (205 + size - 1) / size},
	}
}

func TestTodoListFollowsFilteredPages(t *testing.T) {
	for _, tt := range []struct {
		name               string
		args               []string
		first, size, calls int
		contains           []string
	}{
		{"all", []string{"--jq", ".todos | length"}, 1, 100, 3, []string{"205"}},
		{"sort first", []string{"--sort", "priority", "--limit", "1", "--jq", ".todos[0].id"}, 1, 100, 3, []string{"t-205"}},
		{"large page", []string{"--page", "2", "--limit", "200", "--jq", ".todos[].id"}, 1, 100, 3, []string{"t-201", "t-205"}},
		{"last page", []string{"--page", "11", "--limit", "20"}, 11, 20, 1, []string{"Showing 5 of 205 · page 11 of 11", "Lecture 201", "Lecture 205"}},
		{"json", []string{"--page", "11", "--limit", "20", "--json"}, 11, 20, 1, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := tt.first + int(calls.Add(1)) - 1
				q := r.URL.Query()
				if r.Method != http.MethodGet || r.URL.Path != "/api/workspace/todos" ||
					q.Get("page") != strconv.Itoa(page) || q.Get("pageSize") != strconv.Itoa(tt.size) ||
					q.Has("limit") || q.Get("completed") != "false" ||
					q.Get("dueAfter") != "2026-12-13T00:00:00+08:00" || q.Get("dueBefore") != "2026-12-14T00:00:00+08:00" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(todoPage(page, tt.size)); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			args := append([]string{"list", "--pending", "--after", "2026-12-13", "--before", "2026-12-13"}, tt.args...)
			got := todoCommand(t, server.URL, args...)
			if got.Err != nil || int(calls.Load()) != tt.calls {
				t.Fatalf("err=%v, calls=%d", got.Err, calls.Load())
			}
			for _, want := range tt.contains {
				if !strings.Contains(got.Output, want) {
					t.Errorf("missing %q from %q", want, got.Output)
				}
			}
			if tt.name == "json" {
				var doc struct {
					Todos      []struct{ ID, FutureField string }
					Counts     struct{ Incomplete, Completed int }
					Pagination struct{ Page, Total int }
				}
				if err := json.Unmarshal([]byte(got.Output), &doc); err != nil {
					t.Fatal(err)
				}
				if len(doc.Todos) != 5 || doc.Todos[4].ID != "t-205" || doc.Todos[4].FutureField != "kept" ||
					doc.Counts.Incomplete != 205 || doc.Counts.Completed != 32 ||
					doc.Pagination.Page != 11 || doc.Pagination.Total != 205 || strings.Contains(got.Output, `"totalPages"`) {
					t.Errorf("script contract changed: %q", got.Output)
				}
			}
		})
	}
}

func TestTodoListAcceptsEmptyAndLegacyResults(t *testing.T) {
	for _, tt := range []struct{ reply, want string }{
		{`{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1},"meta":{"counts":{"completed":0,"incomplete":0,"overdue":0}}}`, "0"},
		{`{"todos":[{"id":"one"},{"id":"two"}]}`, "2"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, tt.reply)
		}))
		t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
		saveTestCredentials(t, server.URL)
		got := todoCommand(t, server.URL, "--jq", ".todos | length")
		server.Close()
		if got.Err != nil || strings.TrimSpace(got.Output) != tt.want {
			t.Errorf("response %s yielded %+v", tt.reply, got)
		}
	}
}

func TestTodoListRejectsIncompleteReads(t *testing.T) {
	for _, fault := range []string{"missing list", "repeated rows", "wrong page", "failed read", "short page", "no counts"} {
		t.Run(fault, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := int(calls.Add(1))
				doc := todoPage(page, 100)
				if fault == "missing list" {
					doc = map[string]any{"counts": map[string]int{}}
				}
				if page == 2 {
					switch fault {
					case "repeated rows":
						doc["data"] = todoPage(1, 100)["data"]
					case "wrong page":
						doc = todoPage(1, 100)
					case "failed read":
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					case "short page":
						doc["data"] = []any{}
					case "no counts":
						delete(doc, "meta")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(doc); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := todoCommand(t, server.URL, "--json")
			want := int32(2)
			if fault == "missing list" {
				want = 1
			}
			if got.Err == nil || got.Output != "" || calls.Load() != want {
				t.Errorf("err=%v, output bytes=%d, calls=%d", got.Err, len(got.Output), calls.Load())
			}
		})
	}
}

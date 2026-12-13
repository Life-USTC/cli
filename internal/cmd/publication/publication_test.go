package publication

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestFetchListMapsCanonicalFiltersAndKeepsJSON(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/publications" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request = %s %s", r.Method, r.URL)
		}
		query := r.URL.Query()
		for key, want := range map[string]string{
			"type": "notice", "source": "official,ustc-news,ustc.edu", "query": "计院 讲座", "page": "2", "pageSize": "20",
		} {
			if len(query[key]) != 1 || query.Get(key) != want {
				t.Errorf("%s = %q, want %q", key, query[key], want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"data": [{
				"id": "cmrzh5r3402d7vblp4c0jse7k",
				"publicationType": "notice",
				"source": {"id":"ustc-news", "name":"中国科学技术大学新闻网"},
				"revision": {
					"title": "计算机学院关于近期学术讲座报名及日程安排的通知",
					"summary": "list summary",
					"publishedAt": "2026-12-08T21:50:00+08:00"
				}
			}],
			"pagination": {"page":2, "pageSize":20, "total":21, "totalPages":2}
		}`)
	}))
	defer server.Close()
	for _, alias := range []string{"", "list", "ls"} {
		args := []string{
			"--type", "notice", "--query", "  计院 讲座  ", "--page", "2", "--limit", "20",
			"--source", "official, ustc-news", "--source", "official,ustc.edu",
		}
		if alias != "" {
			args = append([]string{alias}, args...)
		}
		for _, format := range []string{"table", "json"} {
			got := specification.Execute(t, NewCmdPublication(), specification.Input{ServerURL: server.URL, Arguments: args, Format: format})
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			const id = "cmrzh5r3402d7vblp4c0jse7k"
			if format == "table" {
				for _, want := range []string{
					id, "计算机学院关于近期学术讲座报名及日程安排的通知",
					"中国科学技术大学新闻网", "2026-12-08 21:50", "page 2 of 2\n",
				} {
					if !strings.Contains(got.Output, want) {
						t.Errorf("missing %q in %s", want, got.Output)
					}
				}
				continue
			}
			var result struct {
				Data []struct {
					ID       string
					Revision struct{ Summary string }
				}
			}
			if err := json.Unmarshal([]byte(got.Output), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Data) != 1 || result.Data[0].ID != id || result.Data[0].Revision.Summary != "list summary" {
				t.Fatalf("unexpected JSON: %s", got.Output)
			}
		}
	}
	if calls.Load() != 6 {
		t.Fatalf("expected one request per listing, got %d", calls.Load())
	}
}

func TestFetchGetEscapesIdentifierAndReportsHTTPError(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/api/publications/a%2Fb" {
			t.Errorf("escaped path = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"publication not found"}`)
	}))
	defer server.Close()

	client, err := api.NewTypedClient(server.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fetchGet(t.Context(), client, "a/b")
	if err == nil || !strings.Contains(err.Error(), "GET /api/publications/a/b → 404: publication not found") {
		t.Fatalf("fetchGet error = %v", err)
	}
}

func TestInvalidPublicationFiltersStopBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	sources := make([]string, 21)
	for i := range sources {
		sources[i] = "publication-" + strconv.Itoa(i)
	}
	for _, args := range [][]string{
		{"--query", "计院", "讲座"}, {"list", "--query", "计院", "讲座"}, {"ls", "stray"},
		{"--query", " "}, {"list", "--query", ""}, {"-q", strings.Repeat("🧑", 100) + "x"},
		{"--type", "press-release"}, {"--type="}, {"--source", ", ,"}, {"--source", "official", "--source="},
		{"--source", "invalid source"}, {"--source", strings.Repeat("x", 65)}, {"--source", strings.Join(sources, ",")},
		{"list", "--page", "-1"}, {"--page", "0"}, {"--page", "100001"},
		{"list", "--limit", "-1"}, {"--limit", "0"}, {"--limit", "51"},
		{"get", " "}, {"get", strings.Repeat("x", 129)},
	} {
		got := specification.Execute(t, NewCmdPublication(), specification.Input{ServerURL: server.URL, Arguments: args, Format: "json"})
		if got.Err == nil || got.Output != "" || calls.Load() != 0 {
			t.Fatalf("args=%v err=%v output=%q requests=%d", args, got.Err, got.Output, calls.Load())
		}
	}
}

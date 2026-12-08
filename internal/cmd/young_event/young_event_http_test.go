package young_event

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/spf13/cobra"
)

func TestFetchListMapsAllServerFilters(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-events" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		query := r.URL.Query()
		for key, want := range map[string]string{
			"active": "true", "category": "系列项目", "search": "robotics", "page": "2", "pageSize": "20",
		} {
			if got := query.Get(key); got != want {
				t.Errorf("query %s = %q, want %q", key, got, want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":2,"pageSize":20,"total":0,"totalPages":0}}`)
	}))
	defer server.Close()
	client, err := api.NewTypedClient(server.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	params, err := buildListParams(listOpts{
		active:   "true",
		category: "系列项目",
		search:   "robotics",
		page:     2,
		pageSize: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fetchList(context.Background(), client, params); err != nil {
		t.Fatal(err)
	}
}

func TestFetchYoungDetailUsesStructuredRouteAndPreservesLegacyOutput(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const legacy = "/api/catalog/young-events/event-42"
	const structured = "/api/catalog/young-events/by-id/event-42"
	for _, tc := range []struct {
		name           string
		compact        bool
		responseStatus int
		wantPaths      []string
		wantRaw        bool
		wantError      bool
	}{
		{name: "structured", compact: true, responseStatus: http.StatusOK, wantPaths: []string{structured}},
		{name: "legacy JSON", wantPaths: []string{legacy}, wantRaw: true},
		{name: "older Server fallback", compact: true, responseStatus: http.StatusNotFound, wantPaths: []string{structured, legacy}},
		{name: "server error", compact: true, responseStatus: http.StatusBadGateway, wantPaths: []string{structured}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				paths = append(paths, r.URL.Path)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == legacy {
					_, _ = io.WriteString(w, `{"youngId":"event-42","location":"East Campus","rawJson":{"id":"event-42"}}`)
					return
				}
				w.WriteHeader(tc.responseStatus)
				_, _ = io.WriteString(w, `{"youngId":"event-42","location":"East Campus"}`)
			}))
			defer server.Close()
			client, err := api.NewTypedClient(server.URL, false)
			if err != nil {
				t.Fatal(err)
			}
			result, err := fetchYoungDetail(context.Background(), client, "event-42", tc.compact)
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(paths, tc.wantPaths) {
				t.Fatalf("paths = %v, want %v", paths, tc.wantPaths)
			}
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, want error %v", err, tc.wantError)
			}
			if tc.wantError {
				return
			}
			event := result.(map[string]any)
			_, gotRaw := event["rawJson"]
			if event["location"] != "East Campus" || gotRaw != tc.wantRaw {
				t.Fatalf("event = %#v, want East Campus and rawJson present = %v", event, tc.wantRaw)
			}
		})
	}
}

func TestGetStructuredJSONUsesTheNewDetailPath(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog/young-events/by-id/event-42" {
			t.Errorf("path = %s, want structured detail path", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"youngId":"event-42","location":"East Campus"}`)
	}))
	defer server.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "output.json"))
	if err != nil {
		t.Fatal(err)
	}
	oldStdout, oldOutput := os.Stdout, output.Current
	os.Stdout, output.Current = file, &output.Opts{Format: "json", NoColor: true}
	t.Cleanup(func() { os.Stdout, output.Current = oldStdout, oldOutput; _ = file.Close() })

	cmd := newCmdGet()
	cmd.PersistentFlags().String("server", server.URL, "")
	cmd.SetArgs([]string{"event-42", "--structured"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if _, present := result["rawJson"]; result["location"] != "East Campus" || present {
		t.Fatalf("unexpected structured output: %s", body)
	}
}

func TestDateViewUnknownDateHintPreservesFilters(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := map[string][]string{
			"active": {"false"}, "category": {"Science & Tech"}, "search": {"freshmen's fair"},
			"organizerId": {"org/科大+1"}, "timeBasis": {"registration"},
			"dateFrom": {"2026-09-15"}, "dateTo": {"2026-09-15"}, "page": {"1"}, "pageSize": {"100"},
		}
		if r.URL.Path != "/api/catalog/young-events" || !reflect.DeepEqual(map[string][]string(r.URL.Query()), want) {
			t.Errorf("request = %s, want filters %#v", r.URL, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1},"meta":{"unknownDateCount":2,"source":{"status":"unknown","lastSyncedAt":null}}}`)
	}))
	defer server.Close()
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	cmd.PersistentFlags().String("server", server.URL, "")
	file, err := os.Create(filepath.Join(t.TempDir(), "output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	oldStdout, oldOutput := os.Stdout, output.Current
	os.Stdout, output.Current = file, &output.Opts{Format: "table", NoColor: true}
	t.Cleanup(func() { os.Stdout, output.Current = oldStdout, oldOutput; _ = file.Close() })
	if err := runDateView(cmd, youngutil.DateDay, "2026-09-15", dateOpts{
		active: "false", category: "Science & Tech", search: "freshmen's fair",
		organizerID: "org/科大+1", timeBasis: "registration",
	}); err != nil {
		t.Fatal(err)
	}
	printed, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	want := "Unknown-date activities: life-ustc catalog young-event list --date-unknown true --active 'false' --category 'Science & Tech' --search 'freshmen'\\''s fair' --organizer-id 'org/科大+1' --time-basis 'registration'\n"
	if !strings.Contains(string(printed), want) {
		t.Fatalf("output = %s\nwant hint = %s", printed, want)
	}
}

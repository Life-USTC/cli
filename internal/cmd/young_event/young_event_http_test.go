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
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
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
			"active": "true", "category": "系列项目", "module": "智", "activityLevel": "校级", "search": "robotics", "page": "2", "pageSize": "20",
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
		category: "系列项目", module: "智", activityLevel: "校级",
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
			"active": {"false"}, "category": {"Science & Tech"}, "module": {"智"}, "activityLevel": {"校级"}, "search": {"freshmen's fair"},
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
	if err := runDateView(cmd, youngutil.DateDay, "2026-09-15", listOpts{
		active: "false", category: "Science & Tech", module: "智", activityLevel: "校级", search: "freshmen's fair",
		organizerID: "org/科大+1", timeBasis: "registration",
	}); err != nil {
		t.Fatal(err)
	}
	printed, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	want := "Unknown-date activities: life-ustc catalog young-event list --date-unknown true --active 'false' --category 'Science & Tech' --module '智' --activity-level '校级' --search 'freshmen'\\''s fair' --organizer-id 'org/科大+1' --time-basis 'registration'\n"
	if !strings.Contains(string(printed), want) {
		t.Fatalf("output = %s\nwant hint = %s", printed, want)
	}
}

func TestYoungResultsShowMatchedFieldsAndPutSelectedTimeFirst(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-events" ||
			r.URL.Query().Get("search") != "计院 摄影" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"data": [{
				"youngId": "dev-young-photo-workshop",
				"name": "构图与光影 · 摄影入门",
				"location": "西区图书馆",
				"organizingUnit": {"sourceId":"dept-1","name":"计算机学院"},
				"department": "stale department",
				"organizer": "摄影协会",
				"status": "报名已结束",
				"isActive": true,
				"startAt": "2026-12-20T15:30:00Z", "endAt": "2026-12-20T16:30:00Z",
				"applyStartAt": "2026-12-01T00:00:00Z", "applyEndAt": "2026-12-10T04:00:00Z"
			}],
			"pagination": {"page":1, "pageSize":5, "total":1, "totalPages":1}
		}`)
	}))
	defer server.Close()

	const activity = "2026-12-20 23:30–2026-12-21 00:30"
	const signup = "2026-12-01 08:00–2026-12-10 12:00"
	for _, tc := range []struct {
		args          []string
		first, second string
	}{
		{[]string{"--limit", "5"}, activity, signup},
		{[]string{"list", "--limit", "5", "--time-basis", "registration"}, signup, activity},
		{[]string{"date", "day", "2026-12-10", "--time-basis", "registration"}, signup, activity},
	} {
		input := specification.Input{ServerURL: server.URL, Arguments: append(tc.args, "--search", "计院 摄影")}
		before := calls.Load()
		got := specification.Execute(t, NewCmdYoungEvent(), input)
		if got.Err != nil || calls.Load()-before != 1 {
			t.Fatalf("args %q made %d requests, error %v", input.Arguments, calls.Load()-before, got.Err)
		}
		for _, want := range []string{
			"构图与光影 · 摄影入门", "西区图书馆", "计算机学院", "摄影协会", "报名已结束", "Signup list",
			"dev-young-photo-workshop", "Asia/Shanghai", tc.first, tc.second,
		} {
			if !strings.Contains(got.Output, want) {
				t.Errorf("missing %q in %s", want, got.Output)
			}
		}
		if strings.Contains(got.Output, "stale department") ||
			strings.Index(got.Output, tc.first) > strings.Index(got.Output, tc.second) {
			t.Errorf("incorrect department or time order in %s", got.Output)
		}
	}
}

func TestSourceListPresentationAndJSON(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/catalog/young-events" || q.Get("module") != "智" || q.Get("activityLevel") != "校级" || q.Get("pageSize") != "5" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"name":"First","youngId":"1","isActive":true,"requiresSignup":false},{"name":"Second","youngId":"2","isActive":false},{"name":"Third","youngId":"3","isActive":true,"sourceMissing":true}],"pagination":{"page":1,"pageSize":5,"total":3,"totalPages":1}}`)
	}))
	defer server.Close()
	input := specification.Input{Arguments: []string{"list", "--module", " 智 ", "--activity-level", "校级", "--limit", "5"}, ServerURL: server.URL}
	got := specification.Execute(t, NewCmdYoungEvent(), input)
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, part := range []string{"SOURCE LIST", "Signup", "History", "Missing"} {
		if !strings.Contains(got.Output, part) {
			t.Errorf("missing %q in %q", part, got.Output)
		}
	}
	input.Format = "json"
	got = specification.Execute(t, NewCmdYoungEvent(), input)
	if got.Err != nil || !json.Valid([]byte(got.Output)) || !strings.Contains(got.Output, `"isActive": true`) || strings.Contains(got.Output, `"sourceList"`) {
		t.Fatalf("server fields changed: %+v", got)
	}
}

func TestYoungFilterBoundsFailBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	for _, args := range [][]string{
		{"--limit", "0"}, {"--page", "0"}, {"--limit", "101"}, {"list", "--page", "1001"},
		{"--date-from", ""}, {"--date-to", " "},
		{"--active", " "}, {"list", "--module", " "}, {"date", "week", "--module", ""},
		{"date", "month", "--activity-level", strings.Repeat("😀", 51)},
	} {
		got := specification.Execute(t, NewCmdYoungEvent(), specification.Input{ServerURL: server.URL, Arguments: args})
		if got.Err == nil || !strings.Contains(got.Err.Error(), args[len(args)-2]) || got.Output != "" {
			t.Errorf("%q result=%+v", args, got)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid input made %d requests", calls.Load())
	}
}

func TestYoungFilterHelpAndCompletions(t *testing.T) {
	for _, path := range [][]string{nil, {"list"}, {"date", "day"}, {"date", "week"}, {"date", "month"}} {
		cmd, _, err := NewCmdYoungEvent().Find(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(cmd.Flags().Lookup("active").Usage, "Source list") || strings.Contains(cmd.Example, "currently open") {
			t.Errorf("%q describes source membership as registration availability", path)
		}
		completion, ok := cmd.GetFlagCompletionFunc("module")
		if !ok {
			t.Fatalf("missing module completions on %q", path)
		}
		got, directive := completion(cmd, nil, "")
		if !reflect.DeepEqual(got, []string{"德", "智", "体", "美", "劳"}) || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%q completions=%v directive=%v", path, got, directive)
		}
	}
}

package young_event

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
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
	got := specification.Capture(t, "table", func() error {
		return runDateView(cmd, youngutil.DateDay, "2026-09-15", listOpts{
			active: "false", category: "Science & Tech", module: "智", activityLevel: "校级", search: "freshmen's fair",
			organizerID: "org/科大+1", timeBasis: "registration",
		})
	})
	if got.Err != nil {
		t.Fatal(got.Err)
	}
	want := "Unknown-date activities: life-ustc catalog young-event list --date-unknown true --active 'false' --category 'Science & Tech' --module '智' --activity-level '校级' --search 'freshmen'\\''s fair' --organizer-id 'org/科大+1' --time-basis 'registration'\n"
	if !strings.Contains(got.Output, want) {
		t.Fatalf("output = %s\nwant hint = %s", got.Output, want)
	}
}

func TestRelativeDateViewsDisplayTheirShanghaiScope(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	originalClock := timeNow
	t.Cleanup(func() { timeNow = originalClock })
	timeNow = func() time.Time { return time.Date(2026, 12, 31, 16, 8, 0, 0, time.UTC) }

	for _, tc := range []struct {
		view, from, to, basis, label, dates string
	}{
		{"day", "2027-01-01", "2027-01-01", "activity", "Activity", "2027-01-01"},
		{"week", "2026-12-28", "2027-01-03", "registration", "Signup", "2026-12-28 – 2027-01-03"},
		{"month", "2027-01-01", "2027-01-31", "activity", "Activity", "2027-01-01 – 2027-01-31"},
	} {
		t.Run(tc.view, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-events" ||
					query.Get("dateFrom") != tc.from || query.Get("dateTo") != tc.to || query.Get("timeBasis") != tc.basis {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"pageSize":100,"total":0,"totalPages":1}}`)
			}))
			defer server.Close()
			input := specification.Input{ServerURL: server.URL, Arguments: []string{"date", tc.view, "--time-basis", tc.basis}}
			got := specification.Execute(t, NewCmdYoungEvent(), input)
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			for _, want := range []string{"Young calendar (Asia/Shanghai)", "Dates:", "Time basis:", tc.dates, tc.label, "No results found"} {
				if !strings.Contains(got.Output, want) {
					t.Errorf("missing %q in %s", want, got.Output)
				}
			}
			input.Format = "json"
			machine := specification.Execute(t, NewCmdYoungEvent(), input)
			if machine.Err != nil || !json.Valid([]byte(machine.Output)) || strings.Contains(machine.Output, "Young calendar") {
				t.Fatalf("structured output changed: %+v", machine)
			}
		})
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
			"pagination": {"page":1, "pageSize":5, "total":1, "totalPages":1},
			"meta": {"source":{"status":"stale","lastSyncedAt":"2026-12-09T16:08:00Z"}}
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
			"2026-12-10 00:08", "may be out of date", "Check with the school",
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

func TestCatalogSyncAcrossActivityViews(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const stale = `"source":{"status":"stale","lastSyncedAt":"2026-12-31T16:08:00Z"}`
	const recent = `"source":{"status":"fresh","lastSyncedAt":"2027-01-03T08:10:00+08:00"}`
	const unknown = `"source":{"status":"unknown","lastSyncedAt":null}`
	for _, tc := range []struct {
		name    string
		args    []string
		source  string
		want    []string
		without []string
	}{
		{"default", nil, recent, []string{"Times in Asia/Shanghai", "Last sync 2027-01-03 08:10"}, []string{"out of date", "unknown"}},
		{"empty search", []string{"list", "--search", "astronomy"}, stale, []string{"Times in Asia/Shanghai", "2027-01-01 00:08", "may be out of date", "No results found"}, nil},
		{"date", []string{"date", "day", "2027-01-03"}, stale, []string{"Times in Asia/Shanghai", "2027-01-01 00:08", "may be out of date", "Unknown dates", "--date-unknown true"}, nil},
		{"unknown", []string{"list", "--limit", "5"}, unknown, []string{"Last sync time unavailable", "Check with the school"}, []string{"0001-", "00:00"}},
		{"unknown with time", nil, `"source":{"status":"unknown","lastSyncedAt":"2026-12-31T16:08:00Z"}`, []string{"2027-01-01 00:08", "status unknown"}, []string{"time unavailable"}},
		{"legacy", []string{"list"}, "", []string{"No results found"}, []string{"Last sync", "out of date", "unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/young-events" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"pageSize":5,"total":0,"totalPages":1},"meta":{`+tc.source+`}}`)
			}))
			defer server.Close()
			input := specification.Input{Arguments: tc.args, ServerURL: server.URL}
			got := specification.Execute(t, NewCmdYoungEvent(), input)
			if got.Err != nil || calls.Load() != 1 {
				t.Fatalf("requests=%d error=%v", calls.Load(), got.Err)
			}
			for _, want := range tc.want {
				if strings.Count(got.Output, want) != 1 {
					t.Errorf("expected %q once in %q", want, got.Output)
				}
			}
			for _, unwanted := range tc.without {
				if strings.Contains(got.Output, unwanted) {
					t.Errorf("unexpected %q in %q", unwanted, got.Output)
				}
			}
		})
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

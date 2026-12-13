package section

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
	openapi "github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"
)

const scheduleTeacherOneJSON = `{
	"id":11,"jwId":9011,"personId":1011,"code":"T11",
	"nameCn":"示例教师一","nameEn":"Teacher One",
	"namePrimary":"Teacher One","nameSecondary":"示例教师一","department":null
}`

const scheduleTeacherTwoJSON = `{
	"id":12,"jwId":9012,"personId":null,"code":null,
	"nameCn":"示例教师二","nameEn":null,
	"namePrimary":"示例教师二","nameSecondary":null,"department":null
}`

const sectionSchedulesJSON = `[{
	"id":101,"date":"2026-09-24T08:00:00+08:00","weekday":4,"weekIndex":4,
	"startTime":"09:00","endTime":"10:40","startUnit":1,"endUnit":2,
	"periods":2.5,"roomId":null,"room":null,"customPlace":"Teaching Building 1",
	"sectionId":301,"scheduleGroupId":201,
	"experiment":null,"exerciseClass":false,"lessonType":null,
	"teachers":[` + scheduleTeacherOneJSON + `,` + scheduleTeacherTwoJSON + `],
	"teacherParticipations":[
		{"teacher":` + scheduleTeacherOneJSON + `,"periods":2,"exerciseClass":false},
		{"teacher":` + scheduleTeacherTwoJSON + `,"periods":0.5,"exerciseClass":true}
	],
	"scheduleGroup":{
		"id":201,"jwId":9201,"no":1,"limitCount":60,"stdCount":45,
		"actualPeriods":32,"isDefault":true,"sectionId":301
	}
}]`

func TestSchedulesCommandUsesCanonicalRouteAndPreservesOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format string
		body   string
		status int
	}{
		{name: "array JSON", format: "json", body: sectionSchedulesJSON, status: http.StatusOK},
		{name: "array table", format: "table", body: sectionSchedulesJSON, status: http.StatusOK},
		{name: "empty JSON", format: "json", body: `[]`, status: http.StatusOK},
		{name: "empty table", format: "table", body: `[]`, status: http.StatusOK},
		{name: "not found", format: "json", body: `{"message":"Section not found"}`, status: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/sections/12345/schedules" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if r.URL.RawQuery != "" {
					t.Errorf("query = %q, want no pagination or filters", r.URL.RawQuery)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()

			printed, err := runSchedulesCommand(t, server.URL, tc.format)
			if got := requests.Load(); got != 1 {
				t.Fatalf("requests = %d, want 1", got)
			}
			if tc.status == http.StatusNotFound {
				const want = "GET /api/catalog/sections/12345/schedules → 404: Section not found"
				if err == nil || err.Error() != want {
					t.Fatalf("error = %v, want %q", err, want)
				}
				if printed != "" {
					t.Fatalf("failed command printed success output: %q", printed)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}

			if tc.format == "json" {
				var got, want []map[string]any
				if err := json.Unmarshal([]byte(printed), &got); err != nil {
					t.Fatalf("decode command output: %v\n%s", err, printed)
				}
				if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
					t.Fatal(err)
				}
				if len(want) > 0 {
					// The command already normalizes weekdays in JSON as well as tables.
					want[0]["weekday"] = "Thu"
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("JSON output = %#v, want %#v", got, want)
				}
				return
			}

			if tc.body == `[]` {
				if !strings.Contains(printed, "No results found.") {
					t.Fatalf("empty table output = %q", printed)
				}
				return
			}
			for _, want := range []string{"MEETING ID", "DAY", "START", "END", "PLACE", "101", "2026-09-24", "Thu", "09:00", "10:40", "Teaching Building 1"} {
				if !strings.Contains(printed, want) {
					t.Errorf("table output missing %q:\n%s", want, printed)
				}
			}
		})
	}
}

func TestSectionSchedulesUsesDatesAndResolvesRoomNames(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/catalog/sections/178547/schedules":
			if r.URL.Query().Encode() != "dateFrom=2026-09-01&dateTo=2026-09-30" {
				t.Errorf("unexpected query %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"date":"2026-09-03T16:00:00Z","weekday":5,"roomId":4570,"room":{"namePrimary":"GH-206"}}]`)
		case "/api/catalog/sections/178547":
			_, _ = io.WriteString(w, `{"jwId":178547,"schedules":[{"date":"2026-09-03T16:00:00Z","weekday":5,"roomId":4570}]}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()
	run := func(args ...string) specification.Observation {
		return specification.Execute(t, NewCmdSection(), specification.Input{ServerURL: server.URL, Arguments: args, Format: "table"})
	}
	bad := run("schedules", "178547", "--date-from", "2026-10-01", "--date-to", "2026-09-30")
	if bad.Err == nil || requests.Load() != 0 {
		t.Fatalf("reversed dates accepted: %+v", bad)
	}
	detail := run("get", "178547")
	if detail.Err != nil || !strings.Contains(detail.Output, "Room ID 4570") || !strings.Contains(detail.Output, "life-ustc catalog section schedules 178547") || requests.Load() != 1 {
		t.Fatalf("expected one detail request and a room lookup hint: %+v", detail)
	}
	meetings := run("schedules", "178547", "--date-from", "2026-09-01", "--date-to", "2026-09-30")
	if meetings.Err != nil || !strings.Contains(meetings.Output, "2026-09-04") || !strings.Contains(meetings.Output, "GH-206") || requests.Load() != 2 {
		t.Fatalf("expected a dated meeting with room name: %+v", meetings)
	}
}

func TestSectionDetailUsesPublishedRoomsAndOrdersOnlyTheDisplay(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/catalog/sections/178547?locale=en-us" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("public section detail sent credentials")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"jwId":178547, "campus":{"namePrimary":"East Campus","nameCn":"东区"},
			"teachers":[{"id":24,"namePrimary":"Lin Ming","nameSecondary":"林明",
				"department":{"namePrimary":"Computing","nameCn":"计算机学院"}}],
			"schedules":[
				{"id":3,"date":"2026-12-04T00:00:00+08:00","weekday":5,"startTime":"09:45","endTime":"12:10","roomId":4570,
					"room":{"namePrimary":"Room 301","nameCn":"三教301"}},
				{"id":1,"date":"2026-09-19T16:00:00Z","weekday":7,"startTime":"14:00","endTime":"16:00",
					"roomId":4570,"room":{"namePrimary":"Room 301"},"customPlace":"  Sports Field  "},
				{"id":2,"date":"2026-09-20T08:00:00+08:00","weekday":7,"startTime":"08:00","endTime":"10:00",
					"roomId":4569,"room":{"namePrimary":"Room 205"},"customPlace":"   "}
			]}`)
	}))
	defer server.Close()
	run := func(format string) string {
		before := calls.Load()
		got := specification.Execute(t, NewCmdSection(), specification.Input{
			ServerURL: server.URL, Format: format, Arguments: []string{"get", "178547", "--locale", " EN-US "},
		})
		if got.Err != nil || calls.Load() != before+1 {
			t.Fatalf("expected one detail request for %s, calls=%d err=%v", format, calls.Load()-before, got.Err)
		}
		return got.Output
	}
	table := run("table")
	for _, want := range []string{"East Campus", "Lin Ming", "林明", "Computing", "Room 205", "Sports Field", "Room 301"} {
		if strings.Count(table, want) != 1 {
			t.Errorf("want %q once in %s", want, table)
		}
	}
	for _, wrong := range []string{"Room ID ", "Room names:", "NAME (EN)", "计算机学院", "三教301"} {
		if strings.Contains(table, wrong) {
			t.Errorf("unexpected %q in %s", wrong, table)
		}
	}
	field := strings.Index(table, "Sports Field")
	if strings.Index(table, "Room 205") > field || field > strings.Index(table, "Room 301") {
		t.Errorf("meetings not displayed by Shanghai date and start: %s", table)
	}
	var detail struct {
		Schedules []struct {
			ID          int
			Room        struct{ NamePrimary string }
			CustomPlace *string
		}
	}
	if err := json.Unmarshal([]byte(run("json")), &detail); err != nil {
		t.Fatal(err)
	}
	rows := detail.Schedules
	if len(rows) != 3 || rows[0].ID != 3 || rows[1].ID != 1 || rows[2].ID != 2 {
		t.Fatalf("JSON changed the original response order: %+v", rows)
	}
	if rows[1].Room.NamePrimary != "Room 301" || rows[1].CustomPlace == nil || *rows[1].CustomPlace != "  Sports Field  " {
		t.Errorf("JSON lost the published room or custom place: %+v", rows[1])
	}
}

func TestSectionTeacherDisplayKeepsLongNamesWithoutClipping(t *testing.T) {
	department := strings.Repeat("网络空间安全学院", 12)
	got := specification.Capture(t, "table", func() error {
		return printSectionTeachers([]map[string]any{
			{"id": 21, "namePrimary": "Lin Ming", "nameSecondary": "林明", "department": map[string]any{"namePrimary": department}},
			{"id": 22, "namePrimary": "李晓", "nameSecondary": nil, "department": nil},
		})
	})
	for _, want := range []string{"Lin Ming · 林明 · ID 21", department, "李晓 · ID 22"} {
		if got.Err != nil || !strings.Contains(got.Output, want) {
			t.Errorf("missing %q from teacher display %q, error %v", want, got.Output, got.Err)
		}
	}
}

func TestSectionLocalesUseTypedQueriesAndRejectInvalidFlagsBeforeReading(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("locale") != "zh-cn" {
			t.Errorf("expected locale on %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/catalog/sections":
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/api/catalog/sections/1/schedules":
			_, _ = io.WriteString(w, `[]`)
		case "/api/catalog/sections/1":
			_, _ = io.WriteString(w, `{"jwId":1,"schedules":[{"roomId":19}]}`)
		default:
			t.Errorf("unexpected route %s", r.URL)
		}
	}))
	defer server.Close()
	for _, args := range [][]string{{"list"}, {"get", "1"}, {"schedules", "1"}} {
		for _, locale := range []string{"", "   ", "es", "zh-cn"} {
			before := calls.Load()
			got := specification.Execute(t, NewCmdSection(), specification.Input{
				ServerURL: server.URL, Arguments: append(args, "--locale="+locale), Format: "table",
			})
			if locale != "zh-cn" {
				if got.Err == nil || !strings.Contains(got.Err.Error(), "--locale") || calls.Load() != before {
					t.Errorf("invalid locale %q for %v caused a request or no useful error: %+v", locale, args, got)
				}
				continue
			}
			if got.Err != nil || calls.Load() != before+1 {
				t.Errorf("expected one request for %v, got %+v", args, got)
			}
			if args[0] == "get" && !strings.Contains(got.Output, "life-ustc catalog section schedules 1 --locale zh-cn") {
				t.Errorf("old-server lookup lost the locale: %q", got.Output)
			}
		}
	}
}

func TestSchedulesResponseDecodesArrayAndPaginatedContracts(t *testing.T) {
	page, pageSize := int64(2), int64(1)
	for _, tc := range []struct {
		name      string
		params    openapi.GetSectionSchedulesParams
		query     url.Values
		body      string
		wantTotal int
		wantPage  int
	}{
		{
			name: "array", params: openapi.GetSectionSchedulesParams{},
			query: url.Values{}, body: sectionSchedulesJSON,
		},
		{
			name: "paginated", params: openapi.GetSectionSchedulesParams{Page: &page, PageSize: &pageSize},
			query:     url.Values{"page": {"2"}, "pageSize": {"1"}},
			body:      `{"data":` + sectionSchedulesJSON + `,"pagination":{"page":2,"pageSize":1,"total":2,"totalPages":2}}`,
			wantTotal: 2, wantPage: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/sections/12345/schedules" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if !reflect.DeepEqual(r.URL.Query(), tc.query) {
					t.Errorf("query = %v, want %v", r.URL.Query(), tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client, err := api.NewTypedClient(server.URL, false)
			if err != nil {
				t.Fatal(err)
			}
			data, err := api.ParseResponse[openapi.SectionSchedulesReadResponseSchema](client.GetSectionSchedules(t.Context(), 12345, &tc.params))
			if err != nil {
				t.Fatal(err)
			}
			if got := requests.Load(); got != 1 {
				t.Fatalf("requests = %d, want 1", got)
			}
			var want any
			if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(data, want) {
				t.Fatalf("decoded response = %#v, want %#v", data, want)
			}
			_, rows, total, gotPage := cmdutil.ExtractList(data)
			if len(rows) != 1 || rows[0]["id"] != float64(101) || total != tc.wantTotal || gotPage != tc.wantPage {
				t.Fatalf("list = %#v, total = %d, page = %d", rows, total, gotPage)
			}
		})
	}
}

func runSchedulesCommand(t *testing.T, server, format string) (string, error) {
	t.Helper()
	printed, err := os.CreateTemp(t.TempDir(), "schedules-output-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = printed.Close() }()
	previousStdout, previousOutput := os.Stdout, output.Current
	os.Stdout = printed
	output.Current = &output.Opts{Format: format, NoColor: true}
	defer func() {
		os.Stdout = previousStdout
		output.Current = previousOutput
	}()

	root := &cobra.Command{Use: "test", SilenceErrors: true, SilenceUsage: true}
	root.PersistentFlags().String("server", server, "")
	root.AddCommand(NewCmdSection())
	root.SetArgs([]string{"section", "schedules", "12345"})
	commandErr := root.Execute()
	if _, err := printed.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(printed)
	if err != nil {
		t.Fatal(err)
	}
	return string(body), commandErr
}

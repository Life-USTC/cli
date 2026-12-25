package bus

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/output"
)

const timetable = `{
  "campuses": [{"id":1,"namePrimary":"东区"},{"id":2,"nameCn":"西区"}],
  "routes": [
    {"id":1,"nameCn":"东区 → 北区 → 西区","stops":[
      {"campus":{"id":1},"stopOrder":0},{"campus":{"id":3},"stopOrder":1},{"campus":{"id":2},"stopOrder":2}]},
    {"id":8,"descriptionPrimary":"East Express","stops":[
      {"campus":{"id":1},"stopOrder":0},{"campus":{"id":2},"stopOrder":1}]},
    {"id":9,"stops":[{"campus":{"id":2},"stopOrder":0},{"campus":{"id":1},"stopOrder":1}]}
  ],
  "trips": [
    {"id":6946,"routeId":1,"dayType":"weekday","departureMinutes":450,"departureTime":"07:30"},
    {"id":7051,"routeId":1,"dayType":"saturday","departureMinutes":450,"departureTime":"07:30","arrivalTime":"07:40",
     "stopTimes":[{"campusId":1,"campusName":"East","minutesSinceMidnight":450},
       {"campusId":3,"campusName":"North","isPassThrough":true},{"campusId":2,"campusName":"West","minutesSinceMidnight":460}]},
    {"id":7052,"routeId":1,"dayType":"saturday","departureMinutes":660,"departureTime":"11:00",
     "stopTimes":[{"campusId":3,"campusName":"North","minutesSinceMidnight":665}]},
    {"id":7081,"routeId":8,"dayType":"saturday","departureMinutes":410,"departureTime":"06:50"},
    {"id":7130,"routeId":8,"dayType":"sunday","departureMinutes":410,"departureTime":"06:50"},
    {"id":7311,"routeId":9,"dayType":"saturday","departureMinutes":400,"departureTime":"06:40"}
  ],
  "notice":{"message":"Check the holiday timetable."}
}`

const overnight = `{
  "timeZone":"Asia/Shanghai","atTime":"2026-12-12T15:50:00Z","dayType":"saturday","departures":[],
  "nextDeparture":{"tripId":7130,"serviceDate":"2026-12-13","dayType":"sunday","status":"upcoming",
    "originCampus":{"id":1,"namePrimary":"东区"},"destinationCampus":{"id":2,"namePrimary":"西区"},
    "route":{"id":8,"nameCn":"高新班车"},"departureTime":"06:50","arrivalTime":"07:00","arrivalEstimated":true,
    "minutesUntilDeparture":420,"departureAtMs":1797115800000,"arrivalAtMs":1797116400000}
}`

func executeBus(t *testing.T, response string, opts output.Opts, args ...string) (string, error) {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if response == "" {
			t.Error("invalid input reached the server")
		}
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
			t.Error("expected a public GET")
		}
		if len(args) != 0 && args[0] == "next" {
			query := r.URL.Query()
			if r.URL.Path != "/api/catalog/bus/calendar/next" || query.Get("originCampusId") != "1" ||
				query.Get("destinationCampusId") != "2" || query.Get("limit") != "1" {
				t.Errorf("unexpected next request %s", r.URL)
			}
			var wantTime string
			if i := slices.Index(args, "--now"); i >= 0 {
				wantTime = args[i+1]
			}
			if query.Get("atTime") != wantTime || query.Has("atTime") != (wantTime != "") {
				t.Errorf("unexpected atTime in %s", r.URL)
			}
		} else {
			expected := ""
			if i := slices.Index(args, "--date"); i >= 0 {
				expected = args[i+1]
			} else if i := slices.Index(args, "--day-type"); i >= 0 && args[i+1] == "auto" {
				ref := time.Now()
				if j := slices.Index(args, "--now"); j >= 0 {
					var err error
					ref, err = time.Parse(time.RFC3339, args[j+1])
					if err != nil {
						ref, err = time.Parse(time.DateOnly, args[j+1])
					}
					if err != nil {
						t.Errorf("invalid test time: %v", err)
					}
				}
				expected = ref.In(time.FixedZone("Shanghai", 8*3600)).Format(time.DateOnly)
			}
			if r.URL.Path != "/api/catalog/bus/calendar" || r.URL.Query().Get("serviceDate") != expected || r.URL.Query().Has("serviceDate") != (expected != "") {
				t.Errorf("unexpected timetable request %s, want date %q", r.URL, expected)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()

	file, err := os.CreateTemp(t.TempDir(), "bus")
	if err != nil {
		t.Fatal(err)
	}
	stdout, current := os.Stdout, output.Current
	os.Stdout, output.Current = file, &opts
	defer func() { os.Stdout, output.Current = stdout, current; _ = file.Close() }()

	cmd := NewCmdBus()
	cmd.PersistentFlags().String("server", server.URL, "")
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs(args)
	err = cmd.Execute()
	body, readErr := os.ReadFile(file.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(body), err
}

func TestCampusesUseShuttleIDs(t *testing.T) {
	out, err := executeBus(t, timetable, output.Opts{}, "campuses")
	if err != nil || !strings.Contains(out, "东区") || !strings.Contains(out, "西区") {
		t.Fatalf("campus list = %q, err = %v", out, err)
	}
	out, err = executeBus(t, timetable, output.Opts{JQ: "[.[].id]"}, "campuses")
	if err != nil || strings.TrimSpace(out) != "[1,2]" {
		t.Fatalf("campus IDs = %q, err = %v", out, err)
	}
}

func TestTimetableServiceDays(t *testing.T) {
	for _, tc := range []struct {
		name string
		day  string
		now  string
		want string
	}{
		{"Saturday", "auto", "2026-12-12T06:00:00+08:00", "[7081,7051,7052]"},
		{"Friday UTC", "auto", "2026-12-11T22:00:00Z", "[7081,7051,7052]"},
		{"Sunday", "auto", "2026-12-12T22:00:00Z", "[7130]"},
		{"Monday", "auto", "2026-12-13T22:00:00Z", "[6946]"},
		{"Saturday only", "saturday", "2026-12-13", "[7081,7051,7052]"},
		{"Sunday only", "sunday", "2026-12-12", "[7130]"},
		{"Both weekend days", "weekend", "2026-12-12", "[7081,7130,7051,7052]"},
		{"Sunday still complete late Friday", "sunday", "2026-12-11T15:50:00Z", "[7130]"},
		{"Weekend applies the clock only to Saturday", "weekend", "2026-12-12T10:00:00+08:00", "[7130,7052]"},
		{"All service days apply the clock only to Sunday", "all", "2026-12-13T23:50:00+08:00", "[7081,6946,7051,7052]"},
		{"Explicit current Sunday after hours", "sunday", "2026-12-13T23:50:00+08:00", "[]"},
		{"At departure", "auto", "2026-12-11T22:50:00Z", "[7081,7051,7052]"},
		{"Just departed", "auto", "2026-12-11T22:50:01Z", "[7051,7052]"},
		{"After hours", "auto", "2026-12-12T23:50:00+08:00", "[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := executeBus(t, timetable, output.Opts{JQ: "[.trips[].id]"}, "timetable", "--from", "1", "--to", "2",
				"--now", tc.now, "--day-type", tc.day)
			if err != nil || strings.TrimSpace(out) != tc.want {
				t.Fatalf("trips = %q, err = %v, want %s", out, err, tc.want)
			}
		})
	}
}

func TestCampusTimeUsesShanghaiWithoutOverride(t *testing.T) {
	now := time.Date(2026, 12, 11, 22, 0, 0, 0, time.UTC)
	got, err := campusTime("", now)
	if err != nil || got.Location().String() != "Asia/Shanghai" || got.Weekday() != time.Saturday || got.Hour() != 6 {
		t.Fatalf("campus time = %v, err = %v", got, err)
	}
}

func TestTimetableFiltersBeforeLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"bus includes all days by default", []string{"--from", "1", "--to", "2", "--now", "2026-12-12"}, "[7081,7130,6946,7051,7052]"},
		{"earliest across routes", []string{"timetable", "--day-type", "auto", "--from", "1", "--to", "2", "--now", "2026-12-12", "--limit", "1"}, "[7081]"},
		{"reverse direction", []string{"timetable", "--from", "2", "--to", "1", "--all"}, "[7311]"},
		{"show departed", []string{"q", "--from", "1", "--to", "2", "--day-type", "saturday", "--now", "2026-12-12T23:50:00+08:00", "--show-departed"}, "[7081,7051,7052]"},
		{"intermediate boarding", []string{"timetable", "--from", "3", "--to", "2", "--day-type", "saturday", "--now", "2026-12-12T11:02:00+08:00", "--limit", "1"}, "[7052]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := executeBus(t, timetable, output.Opts{JQ: "[.trips[].id]"}, tc.args...)
			if err != nil || strings.TrimSpace(got) != tc.want {
				t.Fatalf("trips = %q, err = %v, want %s", got, err, tc.want)
			}
		})
	}
}

func TestTimetableShowsDayAndGroupsFullRoutes(t *testing.T) {
	out, err := executeBus(t, timetable, output.Opts{}, "timetable", "--day-type", "saturday", "--all")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"东区 → 北区 → 西区", "East Express", "Route 9", "07:30 → 07:40", "11:00", "saturday", "(East → West)", "Check the holiday timetable."} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "East → North") || strings.Count(out, "东区 → 北区 → 西区") != 1 {
		t.Errorf("unexpected stop or duplicate route in %q", out)
	}
}

func TestNextUsesDatedTripAfterServiceEnds(t *testing.T) {
	args := []string{"next", "--from", "1", "--to", "2", "--now", "2026-12-12T23:50:00+08:00"}
	out, err := executeBus(t, overnight, output.Opts{}, args...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"东区 → 西区", "2026-12-13", "06:50 → 07:00 (estimated)", "Asia/Shanghai", "420 min", "高新班车"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	out, err = executeBus(t, overnight, output.Opts{Format: "json"}, args...)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		NextDeparture struct {
			ServiceDate                string
			TripID                     int
			DepartureAtMs, ArrivalAtMs int64
		}
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	trip := result.NextDeparture
	if trip.ServiceDate != "2026-12-13" || trip.TripID != 7130 || trip.DepartureAtMs != 1797115800000 || trip.ArrivalAtMs != 1797116400000 {
		t.Fatalf("lost dated fields in %s", out)
	}
}

func TestNextShowsTheShanghaiArrivalDateAfterMidnight(t *testing.T) {
	response := `{
  "timeZone":"Asia/Shanghai",
  "nextDeparture":{"tripId":7130,"serviceDate":"2026-12-12","dayType":"saturday",
    "departureTime":"23:40","departureAtMs":1797090000000,"arrivalTime":"00:20",
    "arrivalAtMs":1797092400000,"arrivalEstimated":true,"minutesUntilDeparture":10}
}`
	args := []string{"next", "--from", "1", "--to", "2", "--now", "2026-12-12T23:30:00+08:00"}
	out, err := executeBus(t, response, output.Opts{}, args...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Depart  2026-12-12  23:40", "Arrive  2026-12-13  00:20 (estimated)", "(Asia/Shanghai)  in 10 min"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	out, err = executeBus(t, response, output.Opts{JQ: "[.nextDeparture.serviceDate, .nextDeparture.arrivalAtMs]"}, args...)
	if err != nil || strings.TrimSpace(out) != `["2026-12-12",1797092400000]` {
		t.Fatalf("next trip JSON = %q, err = %v", out, err)
	}
}

func TestNextEmptyAndUndatedResults(t *testing.T) {
	args := []string{"next", "--from", "1", "--to", "2"}
	out, err := executeBus(t, `{"timeZone":"Asia/Shanghai","nextDeparture":null,"message":"No matching route."}`, output.Opts{}, args...)
	if err != nil || !strings.Contains(out, "No matching route.") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	for _, response := range []string{`{"departures":[]}`, `{"timeZone":"Asia/Shanghai","nextDeparture":{"departureTime":"06:50"}}`} {
		out, err := executeBus(t, response, output.Opts{Format: "json"}, args...)
		if err == nil || out != "" {
			t.Fatalf("undated result should fail, got %q, %v", out, err)
		}
	}
}

func TestInvalidBusInputNeverCallsServer(t *testing.T) {
	for _, args := range [][]string{
		{"next", "--from", "1"}, {"next", "--from", "0", "--to", "1"}, {"next", "--from", "1", "--to", "1"},
		{"next", "--from", "1", "--to", "2", "--now", "yesterday"}, {"timetable", "--day-type", "holiday"},
		{"timetable", "--limit", "-1"}, {"timetable", "--to", "-2"}, {"--now", "2026-02-30"},
		{"timetable", "--date", "2026-02-30"}, {"timetable", "--date", ""},
		{"timetable", "--date", "2026-12-21T00:00:00Z"}, {"timetable", "--date", "2026-12-21", "--now", "2026-12-20"},
		{"timetable", "--date", "2026-12-21", "--day-type", "saturday"},
	} {
		if _, err := executeBus(t, "", output.Opts{}, args...); err == nil {
			t.Errorf("accepted invalid arguments %v", args)
		}
	}
}

func TestDatedTimetable(t *testing.T) {
	const actual = `{
      "service":{"date":"2026-10-10","dayType":"saturday","season":"term","kind":"makeup","status":"scheduled","tables":[{"routeIds":[1],"title":"East Express","pattern":"weekday","boarding":"South Gate","url":"https://www.ustc.edu.cn/info/1029/26296.htm"}]},
      "routes":[{"id":1,"nameCn":"East -> West","stops":[{"campus":{"id":1}},{"campus":{"id":2}}]}],
      "trips":[{"id":1,"routeId":1,"dayType":"saturday","departureTime":"07:20","departureMinutes":440,"arrivalTime":"07:40","stopTimes":[{"campusId":1},{"campusId":2,"estimated":true}],"serviceInfo":{"added":true,"via":"Via North Gate"}}]
    }`
	args := []string{"timetable", "--date", "2026-10-10", "--from", "1", "--to", "2"}
	out, err := executeBus(t, actual, output.Opts{}, args...)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-10-10", "In term", "Makeup workday", "07:20", "07:40 (estimated)", "New departure", "Via North Gate", "South Gate", "26296.htm"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	jsonOut, err := executeBus(t, actual, output.Opts{JQ: "[.service.date, .trips[0].stopTimes[1].estimated, .trips[0].serviceInfo.via]"}, args...)
	if err != nil || strings.TrimSpace(jsonOut) != `["2026-10-10",true,"Via North Gate"]` {
		t.Fatalf("date JSON %q %v", jsonOut, err)
	}
	for _, bad := range []string{timetable, strings.Replace(actual, "2026-10-10", "2026-10-11", 1)} {
		if _, err := executeBus(t, bad, output.Opts{}, args...); err == nil {
			t.Error("accepted an unconfirmed or wrong service date")
		}
	}
}

func TestHolidayAndUnpublishedTimetables(t *testing.T) {
	suspended := `{"service":{"date":"2026-10-01","kind":"holiday","season":"term","dayType":"weekday","status":"scheduled","tables":[{"routeIds":[16],"title":"Finance Institute","pattern":"off"}]},"routes":[{"id":16,"stops":[{"campus":{"id":1}},{"campus":{"id":8}}]}],"trips":[]}`
	out, err := executeBus(t, suspended, output.Opts{}, "timetable", "--date", "2026-10-01", "--from", "1", "--to", "8")
	if err != nil || !strings.Contains(out, "Holiday") || !strings.Contains(out, "suspended") || strings.Contains(out, "No bus schedules") {
		t.Fatalf("%s %v", out, err)
	}
	unpublished := `{"service":{"date":"2027-01-16","dayType":"saturday","status":"unpublished","tables":[]},"routes":[],"trips":[]}`
	out, err = executeBus(t, unpublished, output.Opts{}, "timetable", "--date", "2027-01-16")
	if err != nil || !strings.Contains(out, "not been published") || strings.Contains(out, "suspended") {
		t.Fatalf("%s %v", out, err)
	}
}

func TestNextShuttleExplainsServiceChange(t *testing.T) {
	reply := `{"timeZone":"Asia/Shanghai","service":{"date":"2026-12-20","status":"suspended"},"nextService":{"date":"2026-12-21","dayType":"weekday","season":"term","status":"scheduled"},"nextDeparture":{"serviceDate":"2026-12-21","departureTime":"07:10","serviceInfo":{"extra":true,"boarding":"North Gate","sourceUrl":"https://www.ustc.edu.cn/info/1029/26295.htm"}}}`
	out, err := executeBus(t, reply, output.Opts{}, "next", "--from", "1", "--to", "2", "--now", "2026-12-20T23:59:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"suspended", "2026-12-21", "07:10", "Extra service", "In term", "North Gate", "26295.htm"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

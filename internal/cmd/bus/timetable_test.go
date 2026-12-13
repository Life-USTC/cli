package bus

import (
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
)

// Saturday trips 7081 and 7082. The institute has no published stop time.
const gaoxinTimetable = `{
  "routes":[{"id":8,"nameCn":"东区 -> 西区 -> 先研院 -> 高新","stops":[
    {"campus":{"id":1,"nameCn":"东区"},"stopOrder":0},
    {"campus":{"id":2,"nameCn":"西区"},"stopOrder":1},
    {"campus":{"id":5,"nameCn":"先研院"},"stopOrder":2},
    {"campus":{"id":6,"nameCn":"高新"},"stopOrder":3}]}],
  "trips":[
    {"id":7081,"dayType":"saturday","routeId":8,"departureTime":"06:50","departureMinutes":410,
     "arrivalTime":"07:40","arrivalMinutes":460,"stopTimes":[
       {"campusId":1,"time":"06:50","minutesSinceMidnight":410},
       {"campusId":2,"time":"07:00","minutesSinceMidnight":420},
       {"campusId":5,"time":null,"minutesSinceMidnight":null,"isPassThrough":true},
       {"campusId":6,"time":"07:40","minutesSinceMidnight":460}]},
    {"id":7082,"dayType":"saturday","routeId":8,"departureTime":"12:50","departureMinutes":770,
     "arrivalTime":"13:40","arrivalMinutes":820,"stopTimes":[
       {"campusId":1,"time":"12:50","minutesSinceMidnight":770},
       {"campusId":2,"time":"13:00","minutesSinceMidnight":780},
       {"campusId":5,"time":null,"minutesSinceMidnight":null,"isPassThrough":true},
       {"campusId":6,"time":"13:40","minutesSinceMidnight":820}]}
  ]
}`

func TestTimetableSelectedStopTimes(t *testing.T) {
	for _, tc := range []struct {
		from, to, at, segment, clocks string
	}{
		{"5", "6", "08:00:00", "先研院 → 高新", "13:20 (estimated) → 13:40"},
		{"2", "6", "06:55:00", "西区 → 高新", "07:00 → 07:40"},
		{"1", "5", "06:00:00", "东区 → 先研院", "06:50 → 07:20 (estimated)"},
		{"5", "6", "07:20:00", "先研院 → 高新", "07:20 (estimated) → 07:40"},
		{"5", "6", "07:20:00.001", "先研院 → 高新", "13:20 (estimated) → 13:40"},
	} {
		t.Run(tc.segment+" "+tc.at, func(t *testing.T) {
			out, err := executeBus(t, gaoxinTimetable, output.Opts{}, "timetable", "--from", tc.from,
				"--to", tc.to, "--now", "2026-12-12T"+tc.at+"+08:00", "--day-type", "auto", "--limit", "1")
			if err != nil || !strings.Contains(out, tc.segment) || !strings.Contains(out, tc.clocks) ||
				strings.Count(out, "saturday") != 1 || strings.Contains(out, "06:50 → 07:40") {
				t.Fatalf("timetable = %q, err = %v", out, err)
			}
		})
	}
}

func TestTimetableEstimatesSelectTripsWithoutChangingJSON(t *testing.T) {
	const query = "[.trips[] | [.id,.departureTime,.stopTimes[2].time,.stopTimes[2].minutesSinceMidnight]]"
	for _, tc := range []struct {
		now, want string
	}{
		{"2026-12-12T00:00:00Z", `[[7082,"12:50",null,null]]`},
		{"2026-12-12T13:20:00.001+08:00", `[]`},
		{"2026-12-13", `[]`},
	} {
		out, err := executeBus(t, gaoxinTimetable, output.Opts{JQ: query}, "--from", "5", "--to", "6",
			"--day-type", "auto", "--now", tc.now, "--limit", "1")
		if err != nil || strings.TrimSpace(out) != tc.want {
			t.Errorf("at %s got %q, err = %v, want %s", tc.now, out, err, tc.want)
		}
	}
}

func TestTimetableUnknownStopsStayLast(t *testing.T) {
	// Unknown and midnight-crossing stops must not borrow the first stop's
	// departure. Trip 3 has two gaps between 07:00 and 07:05.
	const data = `{
	  "routes":[{"id":8,"stops":[
	    {"campus":{"id":1}},{"campus":{"id":2}},{"campus":{"id":5}},{"campus":{"id":6}}]}],
	  "trips":[
	    {"id":1,"routeId":8,"departureMinutes":10,"stopTimes":[
	      {"campusId":1,"minutesSinceMidnight":10},{"campusId":5},{"campusId":6}]},
	    {"id":2,"routeId":8,"departureMinutes":1430,"stopTimes":[
	      {"campusId":1,"minutesSinceMidnight":1430},{"campusId":5},{"campusId":6,"minutesSinceMidnight":10}]},
	    {"id":3,"routeId":8,"departureMinutes":420,"stopTimes":[
	      {"campusId":1,"minutesSinceMidnight":420},{"campusId":2},{"campusId":5},{"campusId":6,"minutesSinceMidnight":425}]},
	    {"id":4,"routeId":8,"departureMinutes":410,"stopTimes":[{"campusId":1,"minutesSinceMidnight":410}]}
	  ]
	}`
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--from", "5", "--all"}, "[3,1,2,4]"},
		{[]string{"--from", "5", "--now", "2026-12-12T07:03:00+08:00", "--limit", "1"}, "[3]"},
		{[]string{"--from", "5", "--now", "2026-12-12T07:03:01+08:00"}, "[1,2,4]"},
		{[]string{"--from", "6", "--all"}, "[]"},
		{[]string{"--to", "1", "--all"}, "[]"},
		{[]string{"--from", "6", "--to", "5", "--all"}, "[]"},
	} {
		out, err := executeBus(t, data, output.Opts{JQ: "[.trips[].id]"}, tc.args...)
		if err != nil || strings.TrimSpace(out) != tc.want {
			t.Errorf("args %v got %q, err = %v, want %s", tc.args, out, err, tc.want)
		}
	}
}

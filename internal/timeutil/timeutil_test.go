package timeutil

import (
	"testing"
	"time"
)

func TestParseAPI(t *testing.T) {
	for _, raw := range []string{
		"2025-06-01T12:30:45.123456789Z",
		"2025-06-01T12:30:45+08:00",
		"2025-06-01T12:30:45",
	} {
		if _, ok := ParseAPI(raw); !ok {
			t.Fatalf("ParseAPI(%q) failed", raw)
		}
	}

	if _, ok := ParseAPI("2025-06-01"); ok {
		t.Fatal("ParseAPI accepted date-only input")
	}
	if _, ok := ParseAPI(time.Now().Format(time.DateOnly)); ok {
		t.Fatal("ParseAPI accepted DateOnly layout")
	}
}

func TestParseDeadlineBoundAcceptsDateOnly(t *testing.T) {
	start, err := ParseDeadlineBound("2025-06-01", false)
	if err != nil {
		t.Fatalf("ParseDeadlineBound start: %v", err)
	}
	if got := start.Format("2006-01-02T15:04:05Z07:00"); got != "2025-06-01T00:00:00+08:00" {
		t.Fatalf("start = %s", got)
	}

	end, err := ParseDeadlineBound("2025-06-01", true)
	if err != nil {
		t.Fatalf("ParseDeadlineBound end: %v", err)
	}
	want := time.Date(2025, 6, 1, 16, 0, 0, 0, time.UTC)
	if !end.Equal(want) {
		t.Fatalf("end = %v, want %v", end, want)
	}
}

func TestDateOnlyString(t *testing.T) {
	if got := DateOnlyString("2025-06-01T00:00:00Z"); got != "2025-06-01" {
		t.Fatalf("DateOnlyString = %q, want date", got)
	}
	if got := DateOnlyString("short"); got != "short" {
		t.Fatalf("DateOnlyString short = %q", got)
	}
}

func TestDeadlineBoundPreservesMillisecondsAndCampusYear(t *testing.T) {
	for _, tc := range []struct {
		input string
		upper bool
		want  string
	}{
		{"2026-12-31", true, "2027-01-01T00:00:00+08:00"},
		{"2028-02-29", false, "2028-02-29T00:00:00+08:00"},
		{"2026-12-31T16:30:00.001Z", true, "2026-12-31T16:30:00.001Z"},
	} {
		got, err := ParseDeadlineBound(tc.input, tc.upper)
		if err != nil || got.Format(time.RFC3339Nano) != tc.want {
			t.Errorf("ParseDeadlineBound(%q, %t) = %v, %v", tc.input, tc.upper, got, err)
		}
	}
	for _, invalid := range []string{"2026-02-29", "2026-11-01T09:30:00+24:00", "2026-11-01T09:30:00+08:60", "2026-11-01T09:30:00.1234Z"} {
		if _, err := ParseDeadlineBound(invalid, false); err == nil {
			t.Errorf("accepted invalid deadline %q", invalid)
		}
	}
}

func TestWriteDateMatchesServerSemantics(t *testing.T) {
	for input, utc := range map[string]string{
		"2027-01-01":                   "2027-01-01T00:00:00Z",
		"2027-01-01 00:15":             "2026-12-31T16:15:00Z",
		"2027-01-01T08:15:30.01+08:00": "2027-01-01T00:15:30.01Z",
		"2027-01-01T12:20z":            "2027-01-01T12:20:00Z",
	} {
		got, err := ParseWriteDate(input)
		if err != nil || got.UTC().Format(time.RFC3339Nano) != utc {
			t.Errorf("ParseWriteDate(%q) = %v, %v, want %s", input, got, err, utc)
		}
	}
}

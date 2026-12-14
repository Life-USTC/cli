package schedule

import "testing"

func TestSchedulePlaceRetainsContextForShortenedVenueNames(t *testing.T) {
	for _, test := range []struct {
		name, code, label, customPlace, want string
	}{
		{"shortened English venue", "西区电三楼计院机房516 519", "516 519", "", "西区电三楼计院机房516 519"},
		{"full Chinese venue", "西区电三楼计院机房516 519", "西区电三楼计院机房516 519", "", "西区电三楼计院机房516 519"},
		{"different room numbers", "西区电三楼计院机房517", "516", "", "516"},
		{"Latin venue", "West Campus Lab 516", "516", "", "West Campus Lab 516"},
		{"number is only a suffix of another number", "West Campus Lab 1516", "516", "", "516"},
		{"translated venue", "西区电三楼计院机房516 519", "West Campus Labs 516 and 519", "", "West Campus Labs 516 and 519"},
		{"mapped room", "5306", "5306", "", "5306"},
		{"mapped room with abbreviated label", "GT-B110", "B110", "", "B110"},
		{"fullwidth room code", "ＧＴ-B１１０", "B１１０", "", "B１１０"},
		{"custom venue", "West Campus Lab 516", "516", "  Online studio  ", "Online studio"},
	} {
		t.Run(test.name, func(t *testing.T) {
			meeting := map[string]any{
				"customPlace": test.customPlace,
				"room":        map[string]any{"code": test.code, "namePrimary": test.label},
			}
			if got, idOnly := schedulePlace(meeting); got != test.want || idOnly {
				t.Errorf("schedulePlace() = %q, %t, want %q, false", got, idOnly, test.want)
			}
		})
	}
}

func TestNormalizeScheduleListRowFormatsWeekdayAndTimeRange(t *testing.T) {
	row := map[string]any{
		"weekday":   "3",
		"startTime": "08:30",
		"endTime":   "10:10",
	}

	normalizeScheduleListRow(row)

	if got := row["weekday"]; got != "Wed" {
		t.Fatalf("weekday = %v, want Wed", got)
	}
	if got := row["timeRange"]; got != "08:30-10:10" {
		t.Fatalf("timeRange = %v, want 08:30-10:10", got)
	}
}

func TestNormalizeScheduleListRowFormatsFloatWeekday(t *testing.T) {
	row := map[string]any{"weekday": float64(7)}

	normalizeScheduleListRow(row)

	if got := row["weekday"]; got != "Sun" {
		t.Fatalf("weekday = %v, want Sun", got)
	}
}

func TestNormalizeScheduleListRowUsesRoomFallback(t *testing.T) {
	row := map[string]any{
		"customPlace": nil,
		"room": map[string]any{
			"namePrimary": "Teaching Building 101",
		},
	}

	normalizeScheduleListRow(row)

	if got := row["customPlace"]; got != "Teaching Building 101" {
		t.Fatalf("customPlace = %v, want room name", got)
	}
}

func TestNormalizeScheduleListRowFormatsNumericTimes(t *testing.T) {
	row := map[string]any{
		"startTime": float64(830),
		"endTime":   float64(1010),
	}

	normalizeScheduleListRow(row)

	if got := row["timeRange"]; got != "08:30-10:10" {
		t.Fatalf("timeRange = %v, want 08:30-10:10", got)
	}
}

func TestNormalizeScheduleListRowFormatsIntTimes(t *testing.T) {
	row := map[string]any{
		"startTime": 830,
		"endTime":   1010,
	}

	normalizeScheduleListRow(row)

	if got := row["timeRange"]; got != "08:30-10:10" {
		t.Fatalf("timeRange = %v, want 08:30-10:10", got)
	}
}

func TestNormalizeScheduleListRowFormatsStringNumericTimes(t *testing.T) {
	row := map[string]any{
		"startTime": "830",
		"endTime":   "1010",
	}

	normalizeScheduleListRow(row)

	if got := row["timeRange"]; got != "08:30-10:10" {
		t.Fatalf("timeRange = %v, want 08:30-10:10", got)
	}
}

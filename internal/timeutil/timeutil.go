package timeutil

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/Life-USTC/client-core/calendar"
)

// ParseAPI parses timestamp strings returned by the Life@USTC API.
func ParseAPI(s string) (time.Time, bool) {
	if len(s) < 19 || s[4] != '-' || s[7] != '-' || s[10] != 'T' || s[13] != ':' {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// The service accepts a calendar date, a Shanghai wall time, or an instant
// with an explicit offset. Preserve the original precision in the request.
var deadlineInput = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}([T ]([01][0-9]|2[0-3]):[0-5][0-9](:[0-5][0-9](\.[0-9]{1,3})?)?([Zz]|[+-]([01][0-9]|2[0-3]):[0-5][0-9])?)?$`)

// ParseWriteDate follows the service's date input rules. Date-only values use
// UTC midnight for storage. Wall times without an offset are Shanghai times.
func ParseWriteDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if !deadlineInput.MatchString(raw) {
		return time.Time{}, fmt.Errorf("invalid date or time")
	}
	if len(raw) == len(time.DateOnly) {
		return time.Parse(time.DateOnly, raw)
	}
	raw = strings.ToUpper(strings.Replace(raw, " ", "T", 1))
	layout := "2006-01-02T15:04"
	if len(raw) > len(layout) && raw[len(layout)] == ':' {
		layout += ":05"
	}
	if strings.ContainsAny(raw[len(time.DateOnly):], "Z+-") {
		layout += "Z07:00"
	}
	return time.ParseInLocation(layout, raw, shanghai)
}

// ParseDeadlineBound keeps explicit instants unchanged. A date covers a whole
// Shanghai day, so its exclusive upper bound is the following midnight.
func ParseDeadlineBound(raw string, upper bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if date, err := calendar.ParseDate(raw); err == nil {
		if upper {
			date = date.AddDate(0, 0, 1)
		}
		return date, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil && deadlineInput.MatchString(raw) {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("expected YYYY-MM-DD or an RFC3339 timestamp with up to 3 fractional digits")
}

var shanghai = func() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return location
}()

func FormatDeadline(t time.Time) string {
	return t.In(shanghai).Format("2006-01-02 15:04")
}

func DateOnlyString(value string) string {
	if len(value) >= len(time.DateOnly) {
		return value[:len(time.DateOnly)]
	}
	return value
}

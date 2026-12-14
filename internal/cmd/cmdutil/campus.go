package cmdutil

import (
	"fmt"
	"strings"

	"github.com/Life-USTC/client-core/calendar"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/timeutil"
)

func AddCampusDateFlags(cmd *cobra.Command, from, to *string) {
	cmd.Flags().StringVar(from, "date-from", "", "First day in Shanghai, inclusive (YYYY-MM-DD or ISO date/time)")
	cmd.Flags().StringVar(to, "date-to", "", "Last day in Shanghai, inclusive (YYYY-MM-DD or ISO date/time)")
}

// CampusDateBounds validates the inclusive date filters for classes and exams.
// The service compares Shanghai days, even when a timestamp has an offset.
func CampusDateBounds(cmd *cobra.Command, from, to string) (string, string, error) {
	bound := func(flag, value string) (string, error) {
		if !cmd.Flags().Changed(flag) {
			return "", nil
		}
		value = strings.TrimSpace(value)
		parsed, err := timeutil.ParseWriteDate(value)
		if err != nil {
			return "", fmt.Errorf("--%s requires YYYY-MM-DD or an ISO date/time", flag)
		}
		return calendar.ShanghaiDate(parsed), nil
	}
	start, err := bound("date-from", from)
	if err != nil {
		return "", "", err
	}
	end, err := bound("date-to", to)
	if err != nil {
		return "", "", err
	}
	if end != "" && start > end {
		return "", "", fmt.Errorf("--date-from must not follow --date-to in Asia/Shanghai")
	}
	return strings.TrimSpace(from), strings.TrimSpace(to), nil
}

// CampusDay formats a date or instant as a Shanghai calendar day.
func CampusDay(value any) string {
	raw, _ := value.(string)
	if instant, ok := timeutil.ParseAPI(raw); ok {
		return calendar.ShanghaiDate(instant)
	}
	if _, err := calendar.ParseDate(raw); err == nil {
		return raw
	}
	return "TBD"
}

// CampusTimeRange keeps genuine midnight distinct from an unknown clock.
func CampusTimeRange(startTime, endTime any) string {
	start, hasStart := FormatHHMM(startTime)
	end, hasEnd := FormatHHMM(endTime)
	switch {
	case !hasStart && !hasEnd:
		return "TBD"
	case !hasStart:
		return "…–" + end
	case !hasEnd:
		return start + "–…"
	case end < start:
		return start + "–" + end + " (+1)"
	default:
		return start + "–" + end
	}
}

// ExamRooms joins published room names without losing any assigned room.
func ExamRooms(value any) string {
	var rooms []string
	for _, room := range RowsFromAny(value) {
		name, _ := room["room"].(string)
		if name := strings.TrimSpace(name); name != "" {
			rooms = append(rooms, name)
		}
	}
	return strings.Join(rooms, ", ")
}

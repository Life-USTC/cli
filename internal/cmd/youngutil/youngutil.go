// Package youngutil contains the small amount of transport and date handling
// shared by Young catalog and workspace commands.
package youngutil

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/client-core/calendar"
)

const (
	EventsPath                      = "/api/catalog/young-events"
	OrganizersPath                  = "/api/catalog/young-organizers"
	YoungEventSubscriptionsPath     = "/api/workspace/young-event-subscriptions"
	YoungOrganizerSubscriptionsPath = "/api/workspace/young-organizer-subscriptions"
	YoungNotificationsPath          = "/api/workspace/young-notifications"
	PersonalCalendarEventsPath      = "/api/workspace/calendar/events"
)

var Shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

// PathID appends an opaque public identifier to a REST path safely.
func PathID(base, id string) string {
	return strings.TrimRight(base, "/") + "/" + url.PathEscape(id)
}

// PageParams validates CLI pagination flags and maps --limit to pageSize.
func PageParams(page, limit int) (url.Values, error) {
	if page < 0 {
		return nil, fmt.Errorf("--page must be zero or greater")
	}
	if limit < 0 {
		return nil, fmt.Errorf("--limit must be zero or greater")
	}
	params := url.Values{}
	if page > 0 {
		params.Set("page", strconv.Itoa(page))
	}
	if limit > 0 {
		params.Set("pageSize", strconv.Itoa(limit))
	}
	return params, nil
}

// FetchAllIfUnpaged follows every page when the caller did not explicitly
// select a page or page size. Explicit pagination remains server-side so the
// command can be used for bounded scripts as well as complete interactive
// listings.
func FetchAllIfUnpaged(
	ctx context.Context,
	fetch func(context.Context, url.Values) (any, error),
	path string,
	params url.Values,
	key string,
	pageSize int,
	identityKey string,
) (any, error) {
	if params.Get("page") == "" && params.Get("pageSize") == "" {
		return FetchAllPages(ctx, fetch, path, params, key, pageSize, identityKey)
	}
	return fetch(ctx, params)
}

// FetchList honors an explicit --paginate with a total limit. Other requests
// preserve each command's default or single-page behavior.
func FetchList(
	cmd *cobra.Command,
	fetch func(context.Context, url.Values) (any, error),
	params url.Values,
	opts cmdutil.PageOptions,
) (any, error) {
	if !cmdutil.Paginating(cmd) {
		return FetchAllIfUnpaged(cmd.Context(), fetch, opts.Path, params, opts.Key, opts.PageSize, opts.IdentityKey)
	}
	read := func(ctx context.Context, page, size int) (any, error) {
		query := cloneValues(params)
		query.Set("page", strconv.Itoa(page))
		query.Set("pageSize", strconv.Itoa(size))
		return fetch(ctx, query)
	}
	list, err := cmdutil.ReadPaginatedList(cmd.Context(), read, opts)
	return list.Raw, err
}

// RequireID trims a positional or path identifier and rejects an empty value.
// Cobra's argument count checks do not catch whitespace-only IDs.
func RequireID(value, flag string) (string, error) {
	id := strings.TrimSpace(value)
	if id == "" {
		return "", fmt.Errorf("%s must not be empty", flag)
	}
	return id, nil
}

func cloneValues(values url.Values) url.Values {
	clone := make(url.Values, len(values))
	for key, items := range values {
		clone[key] = append([]string(nil), items...)
	}
	return clone
}

// FetchAllPages reads every page of a standard {data, pagination} response.
// The returned response is rewritten as one complete page so table, JSON and
// jq output all describe the same result.
func FetchAllPages(
	ctx context.Context,
	fetch func(context.Context, url.Values) (any, error),
	path string,
	params url.Values,
	key string,
	pageSize int,
	identityKey string,
) (any, error) {
	if pageSize < 1 {
		return nil, fmt.Errorf("page size must be positive")
	}

	read := func(page int) (any, error) {
		pageParams := cloneValues(params)
		pageParams.Set("page", strconv.Itoa(page))
		pageParams.Set("pageSize", strconv.Itoa(pageSize))
		return fetch(ctx, pageParams)
	}
	first, err := read(1)
	if err != nil {
		return nil, err
	}
	rows, err := cmdutil.CollectPages(first, read, path, key, pageSize, identityKey)
	if err != nil {
		return nil, err
	}
	total := len(rows)
	result := cmdutil.WithListRows(first, key, rows, total, 1)
	pg := cmdutil.AsMap(cmdutil.AsMap(result)["pagination"])
	pg["pageSize"] = total
	if total == 0 {
		pg["pageSize"] = pageSize
	}
	pg["totalPages"] = 1
	return result, nil
}

type DateView string

const (
	DateDay   DateView = "day"
	DateWeek  DateView = "week"
	DateMonth DateView = "month"
)

// DateRange returns inclusive Shanghai calendar-date bounds for an anchor.
// An empty anchor means today in Asia/Shanghai.
func DateRange(view DateView, anchor string, now time.Time) (string, string, error) {
	date, err := anchorDate(anchor, now)
	if err != nil {
		return "", "", err
	}
	switch view {
	case DateDay, DateWeek, DateMonth:
	default:
		return "", "", fmt.Errorf("unsupported date view %q", view)
	}
	bounds, err := calendar.Bounds(calendar.Period(view), date, time.Monday)
	return bounds.From, bounds.To, err
}

func anchorDate(anchor string, now time.Time) (time.Time, error) {
	if strings.TrimSpace(anchor) == "" {
		now = now.In(Shanghai)
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, Shanghai), nil
	}
	date, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(anchor), Shanghai)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date %q (use YYYY-MM-DD)", anchor)
	}
	return date, nil
}

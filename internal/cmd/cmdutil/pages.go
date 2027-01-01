package cmdutil

import (
	"fmt"
	"strings"

	corepagination "github.com/Life-USTC/client-core/pagination"
)

// CollectPages continues a paginated read after a caller has checked the first
// response. It returns all rows in order or an error, never a partial result.
// Set identityKey to reject repeated IDs across pages.
func CollectPages(first any, read func(page int) (any, error), path, key string, pageSize int, identityKey string) ([]map[string]any, error) {
	return collectPages(first, read, PageOptions{
		Path: path, Key: key, IdentityKey: identityKey, PageSize: pageSize, MaxPage: 10000,
	}, false)
}

// CollectPagedRows is for consumers with their own page decoder and output envelope.
// The callback must validate the returned page number and size.
func CollectPagedRows(first any, read func(page int) (any, error), opts PageOptions) ([]map[string]any, error) {
	return collectPages(first, read, opts, true)
}

func collectPages(first any, read func(page int) (any, error), opts PageOptions, explicit bool) ([]map[string]any, error) {
	path, key, pageSize := opts.Path, opts.Key, opts.PageSize
	progress := corepagination.NewProgress(1)
	total, totalPages, err := pagination(first)
	if err != nil {
		return nil, err
	}
	rows := NewListResult(first, key).Rows
	if len(rows) > pageSize {
		return nil, fmt.Errorf("%s returned an oversized page", path)
	}
	var seen map[string]struct{}
	if opts.IdentityKey != "" {
		seen = make(map[string]struct{}, len(rows))
		if err := collectIDs(seen, rows, opts.IdentityKey, path); err != nil {
			return nil, err
		}
	}

	want := total
	if opts.Limit > 0 {
		want = min(want, opts.Limit)
	}
	// With a limit, the server can advertise a longer list than we'll read.
	if totalPages < 0 || (want == total && totalPages > opts.MaxPage) ||
		(explicit && total > 0 && (totalPages > total || totalPages < pageCount(total, pageSize))) {
		return nil, fmt.Errorf("%s returned an invalid page count", path)
	}
	if total == 0 {
		if len(rows) != 0 || totalPages > 1 {
			return nil, fmt.Errorf("%s returned inconsistent empty pagination", path)
		}
		progress = progress.AfterPage(len(rows), false)
	} else {
		if totalPages < 1 {
			return nil, fmt.Errorf("%s returned no pages for %d results", path, total)
		}
		progress = progress.AfterPage(len(rows), totalPages > 1)
		if explicit && len(rows) == 0 {
			return nil, fmt.Errorf("%s returned an empty page before all results", path)
		}
		for page := progress.NextPage(); page != 0 && (opts.Limit == 0 || len(rows) < want); page = progress.NextPage() {
			if page > opts.MaxPage {
				return nil, fmt.Errorf("%s exceeds the page limit. Narrow the filters or use a smaller --limit", path)
			}
			payload, fetchErr := read(page)
			if fetchErr != nil {
				return nil, fetchErr
			}
			pageTotal, pageCount, pageErr := pagination(payload)
			if pageErr != nil {
				return nil, pageErr
			}
			if pageTotal != total || pageCount != totalPages {
				return nil, fmt.Errorf("%s changed pagination between pages", path)
			}
			pageResult := NewListResult(payload, key)
			if explicit && len(pageResult.Rows) == 0 {
				return nil, fmt.Errorf("%s returned an empty page before all results", path)
			}
			if len(pageResult.Rows) > pageSize {
				return nil, fmt.Errorf("%s returned an oversized page", path)
			}
			if opts.IdentityKey != "" {
				if err := collectIDs(seen, pageResult.Rows, opts.IdentityKey, path); err != nil {
					return nil, err
				}
			}
			rows = append(rows, pageResult.Rows...)
			progress = progress.AfterPage(len(pageResult.Rows), page < totalPages)
		}
	}
	received := progress.ReceivedCount()
	if received < want || received > total || (progress.NextPage() == 0 && received != total) {
		return nil, fmt.Errorf("%s returned %d of %d results", path, received, total)
	}

	return rows[:want], nil
}

func pagination(data any) (total, totalPages int, err error) {
	m := AsMap(data)
	if m == nil {
		return 0, 0, fmt.Errorf("paginated response is not an object")
	}
	pg := AsMap(m["pagination"])
	if pg == nil {
		return 0, 0, fmt.Errorf("paginated response has no pagination")
	}
	total, ok := integer(pg["total"])
	if !ok || total < 0 {
		return 0, 0, fmt.Errorf("paginated response has an invalid total")
	}
	totalPages, ok = integer(pg["totalPages"])
	if !ok || totalPages < 0 {
		return 0, 0, fmt.Errorf("paginated response has an invalid totalPages")
	}
	return total, totalPages, nil
}

func integer(value any) (int, bool) {
	switch v := value.(type) {
	case float64:
		if v != float64(int(v)) {
			return 0, false
		}
		return int(v), true
	case int:
		return v, true
	case int64:
		return int(v), true
	default:
		return 0, false
	}
}

func collectIDs(seen map[string]struct{}, rows []map[string]any, key, path string) error {
	for _, row := range rows {
		value, ok := row[key]
		if !ok || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return fmt.Errorf("%s returned a row without %s", path, key)
		}
		id := fmt.Sprint(value)
		if _, exists := seen[id]; exists {
			return fmt.Errorf("%s returned duplicate %s", path, key)
		}
		seen[id] = struct{}{}
	}
	return nil
}

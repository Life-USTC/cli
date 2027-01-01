package cmdutil

import (
	"context"
	"errors"
	"maps"
)

// ReadCursorList collects consecutive pages from an opaque cursor. It keeps
// the server's final cursor so a capped read can be resumed without gaps.
func ReadCursorList(
	ctx context.Context,
	read func(context.Context, string, int) (any, error),
	key, start string,
	pageSize, limit int,
) (any, error) {
	if pageSize < 1 || limit < 0 {
		return nil, errors.New("invalid cursor pagination options")
	}
	const maxPages = 10000
	var result map[string]any
	rows := make([]any, 0)
	seenCursors := map[string]bool{start: true}
	seenIDs := make(map[string]struct{})
	cursor := start
	for page := 0; page < maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		size := pageSize
		if limit > 0 {
			size = min(size, limit-len(rows))
		}
		data, err := read(ctx, cursor, size)
		if err != nil {
			return nil, err
		}
		doc := AsMap(data)
		items, ok := doc[key].([]any)
		pageRows := toRows(items)
		if !ok || len(items) > size || len(pageRows) != len(items) {
			return nil, errors.New("invalid cursor page of results")
		}
		if err := collectIDs(seenIDs, pageRows, "id", "cursor page"); err != nil {
			return nil, err
		}
		rows = append(rows, items...)
		if result == nil {
			result = maps.Clone(doc)
		}
		next, isString := doc["nextCursor"].(string)
		if doc["nextCursor"] != nil && !isString {
			return nil, errors.New("invalid continuation cursor")
		}
		if next != "" && (seenCursors[next] || len(items) == 0) {
			return nil, errors.New("cursor pagination made no progress")
		}
		if next == "" || (limit > 0 && len(rows) == limit) {
			result[key] = rows
			result["nextCursor"] = doc["nextCursor"]
			return result, nil
		}
		seenCursors[next] = true
		cursor = next
	}
	return nil, errors.New("pagination exceeded the page limit")
}

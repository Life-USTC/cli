package cmdutil

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func paginationFixture(page, size, total, pages int, ids ...string) map[string]any {
	items := make([]any, 0, len(ids))
	for _, id := range ids {
		items = append(items, map[string]any{"id": id})
	}
	return map[string]any{
		"data": items,
		"pagination": map[string]any{
			"page": page, "pageSize": size, "total": total, "totalPages": pages,
		},
		"meta": map[string]any{"fixture": true},
	}
}

func TestReadPaginatedListLimitsAndPreservesTotal(t *testing.T) {
	var calls []int
	list, err := ReadPaginatedList(t.Context(), func(_ context.Context, page, size int) (any, error) {
		calls = append(calls, page)
		if size != 2 {
			t.Fatalf("page size = %d, want 2", size)
		}
		if page == 1 {
			return paginationFixture(1, 2, 5, 3, "a", "b"), nil
		}
		return paginationFixture(2, 2, 5, 3, "c", "d"), nil
	}, PageOptions{
		Path: "/test", Key: "data", IdentityKey: "id", PageSize: 2, MaxPage: 3, Limit: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	pg := AsMap(AsMap(list.Raw)["pagination"])
	if !reflect.DeepEqual(calls, []int{1, 2}) || list.Total != 5 || len(list.Rows) != 3 ||
		list.Rows[2]["id"] != "c" || pg["page"] != 1 || pg["pageSize"] != 3 ||
		pg["totalPages"] != 2 || AsMap(AsMap(list.Raw)["meta"])["fixture"] != true {
		t.Fatalf("calls %v, list %+v", calls, list)
	}
}

func TestReadPaginatedListRejectsInconsistentPages(t *testing.T) {
	const privateID = "do-not-print-this-id"
	tests := []struct {
		name string
		page any
		want string
	}{
		{"duplicate ID", paginationFixture(2, 2, 3, 2, privateID), "duplicate id"},
		{"wrong page", paginationFixture(1, 2, 3, 2, "different"), "inconsistent page metadata"},
		{"size changed", paginationFixture(2, 1, 3, 2, "different"), "inconsistent page metadata"},
		{"changed total", paginationFixture(2, 2, 4, 2, "different"), "changed pagination"},
		{"empty later", paginationFixture(2, 2, 3, 2), "empty page"},
		{"missing total", map[string]any{"data": []any{}, "pagination": map[string]any{"page": 2, "pageSize": 2}}, "invalid total"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			list, err := ReadPaginatedList(t.Context(), func(_ context.Context, page, _ int) (any, error) {
				if page == 1 {
					return paginationFixture(1, 2, 3, 2, privateID, "second"), nil
				}
				return tt.page, nil
			}, PageOptions{Path: "/test", Key: "data", IdentityKey: "id", PageSize: 2, MaxPage: 5})
			if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), privateID) || list.Raw != nil {
				t.Fatalf("wanted safe error %q with no output, got %v, %+v", tt.want, err, list)
			}
		})
	}
}

func TestReadPaginatedListStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	_, err := ReadPaginatedList(ctx, func(_ context.Context, page, _ int) (any, error) {
		calls++
		cancel()
		return paginationFixture(page, 1, 2, 2, "a"), nil
	}, PageOptions{Path: "/test", Key: "data", IdentityKey: "id", PageSize: 1, MaxPage: 2})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("calls = %d, err = %v", calls, err)
	}
}

func TestReadCursorListRejectsReplayWithoutOutput(t *testing.T) {
	_, err := ReadCursorList(t.Context(), func(_ context.Context, cursor string, _ int) (any, error) {
		return map[string]any{
			"items":      []any{map[string]any{"id": "fixture"}},
			"nextCursor": cursor,
		}, nil
	}, "items", "private-cursor", 50, 1)
	if err == nil || !strings.Contains(err.Error(), "no progress") || strings.Contains(err.Error(), "private-cursor") {
		t.Fatalf("expected safe error when cursor repeats, got %v", err)
	}
}

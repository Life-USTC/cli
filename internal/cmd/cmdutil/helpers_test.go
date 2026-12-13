package cmdutil

import (
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestPromptTextDiscardsPartialAndUnreadableInput(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() {
		os.Stdin = original
		_ = reader.Close()
		_ = writer.Close()
	})
	if _, err := io.WriteString(writer, "y"); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	if value, err := PromptText("Confirm"); !errors.Is(err, ErrPromptCancelled) || value != "" {
		t.Errorf("partial line returned %q, %v", value, err)
	}
	_ = reader.Close()
	if value, err := PromptText("Confirm"); !errors.Is(err, os.ErrClosed) || value != "" {
		t.Errorf("failed read returned %q, %v", value, err)
	}
}

func TestShouldUseInteractiveDisabled(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	use, err := ShouldUseInteractive(cmd, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if use {
		t.Fatal("disabled interactive should not be used")
	}
}

func TestCatalogSelectionKeepsCommandAndDecimalIDs(t *testing.T) {
	cmd := &cobra.Command{}
	row := map[string]any{"jwId": float64(9901003), "id": float64(2147483647)}
	for key, want := range map[string]string{"jwId": "9901003", "id": "2147483647"} {
		var got string
		open := OpenCatalogSelection(cmd, key, func(current *cobra.Command, id string) error {
			if current != cmd {
				t.Error("selection lost the command that owns the locale flag")
			}
			got = id
			return nil
		})
		if err := open(row); err != nil || got != want {
			t.Errorf("%s opened %q, want %q, error %v", key, got, want, err)
		}
	}
}

func TestFormatHHMMRejectsImpossibleExamClocks(t *testing.T) {
	for _, value := range []any{nil, 930.5, -1, 1260, 2401, "24:01", "12:60", "text"} {
		if clock, ok := FormatHHMM(value); ok || clock != "" {
			t.Errorf("FormatHHMM(%v) = %q, %v", value, clock, ok)
		}
	}
	for value, want := range map[any]string{0: "00:00", 930.0: "09:30", "1430": "14:30", "00:05": "00:05", 2400: "24:00"} {
		if got, ok := FormatHHMM(value); !ok || got != want {
			t.Errorf("FormatHHMM(%v) = %q, %v, want %q", value, got, ok, want)
		}
	}
}

func TestShouldUseInteractiveForceRequiresTTY(t *testing.T) {
	cmd := &cobra.Command{Use: "test"}
	if _, err := ShouldUseInteractive(cmd, true, false); err == nil {
		t.Fatal("expected force interactive to require a terminal")
	}
}

// ── ExtractList ───────────────────────────────────────────────────────────────

func TestExtractListNilInput(t *testing.T) {
	_, rows, total, page := ExtractList(nil)
	if len(rows) != 0 || total != 0 || page != 0 {
		t.Fatalf("nil: rows=%v total=%d page=%d", rows, total, page)
	}
}

func TestExtractListNonMapNonArray(t *testing.T) {
	_, rows, total, page := ExtractList("hello")
	if len(rows) != 0 || total != 0 || page != 0 {
		t.Fatalf("string: rows=%v total=%d page=%d", rows, total, page)
	}
}

func TestExtractListBareArray(t *testing.T) {
	input := []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}
	_, rows, total, page := ExtractList(input)
	if len(rows) != 2 || total != 0 || page != 0 {
		t.Fatalf("bare array: rows=%v total=%d page=%d", rows, total, page)
	}
	if rows[0]["id"] != "a" || rows[1]["id"] != "b" {
		t.Fatalf("bare array values wrong: %v", rows)
	}
}

func TestExtractListDataKey(t *testing.T) {
	input := map[string]any{
		"data": []any{map[string]any{"id": "1"}},
	}
	_, rows, _, _ := ExtractList(input)
	if len(rows) != 1 || rows[0]["id"] != "1" {
		t.Fatalf("data key: rows=%v", rows)
	}
}

func TestExtractListItemsKey(t *testing.T) {
	input := map[string]any{
		"items": []any{map[string]any{"id": "x"}},
	}
	_, rows, _, _ := ExtractList(input)
	if len(rows) != 1 || rows[0]["id"] != "x" {
		t.Fatalf("items key: rows=%v", rows)
	}
}

func TestExtractListCustomKey(t *testing.T) {
	input := map[string]any{
		"todos": []any{map[string]any{"id": "t1"}, map[string]any{"id": "t2"}},
	}
	_, rows, _, _ := ExtractList(input, "todos")
	if len(rows) != 2 {
		t.Fatalf("custom key 'todos': got %d rows, want 2", len(rows))
	}
}

func TestExtractListEmptyArray(t *testing.T) {
	input := map[string]any{
		"data": []any{},
	}
	_, rows, total, page := ExtractList(input)
	if rows == nil {
		t.Fatal("rows should not be nil for empty array (got nil slice)")
	}
	if len(rows) != 0 || total != 0 || page != 0 {
		t.Fatalf("empty array: rows=%v total=%d page=%d", rows, total, page)
	}
}

func TestExtractListNestedPagination(t *testing.T) {
	input := map[string]any{
		"data": []any{map[string]any{"id": "1"}},
		"pagination": map[string]any{
			"total": float64(42),
			"page":  float64(3),
		},
	}
	_, rows, total, page := ExtractList(input)
	if len(rows) != 1 {
		t.Fatalf("nested pagination: rows=%v", rows)
	}
	if total != 42 {
		t.Fatalf("nested pagination: total=%d, want 42", total)
	}
	if page != 3 {
		t.Fatalf("nested pagination: page=%d, want 3", page)
	}
}

func TestExtractListFlatPagination(t *testing.T) {
	input := map[string]any{
		"data":  []any{map[string]any{"id": "1"}},
		"total": float64(10),
		"page":  float64(2),
	}
	_, rows, total, page := ExtractList(input)
	if len(rows) != 1 {
		t.Fatalf("flat pagination: rows=%v", rows)
	}
	if total != 10 {
		t.Fatalf("flat pagination: total=%d, want 10", total)
	}
	if page != 2 {
		t.Fatalf("flat pagination: page=%d, want 2", page)
	}
}

// Maps without a recognized list key return empty rows and zero pagination.
func TestExtractListMapNoMatchingKey(t *testing.T) {
	input := map[string]any{"unrelated": "value"}
	_, rows, total, page := ExtractList(input)
	if len(rows) != 0 || total != 0 || page != 0 {
		t.Fatalf("map without recognized list key: rows=%v total=%d page=%d", rows, total, page)
	}
}

// ── PaginateRows ──────────────────────────────────────────────────────────────

func TestWithListRowsUsesJSONFriendlySlice(t *testing.T) {
	data := map[string]any{"todos": []any{}}
	out := WithListRows(data, "todos", []map[string]any{{"id": "a"}}, 1, 1)
	m := out.(map[string]any)
	if _, ok := m["todos"].([]any); !ok {
		t.Fatalf("todos has type %T, want []any", m["todos"])
	}
}

func TestListResultServerPagedClampsRows(t *testing.T) {
	data := map[string]any{
		"data": []any{
			map[string]any{"id": "1"},
			map[string]any{"id": "2"},
			map[string]any{"id": "3"},
		},
		"pagination": map[string]any{"total": float64(30), "page": float64(2)},
	}
	list := NewListResult(data, "data").FinalizeServerSide(2)
	if len(list.Rows) != 2 || list.Total != 30 || list.Page != 2 {
		t.Fatalf("rows=%v total=%d page=%d", list.Rows, list.Total, list.Page)
	}
	if got := list.Raw.(map[string]any)["data"].([]any); len(got) != 2 {
		t.Fatalf("raw data length = %d, want 2", len(got))
	}
}

func TestListResultClientSidePaginatesRows(t *testing.T) {
	data := map[string]any{
		"todos": []any{
			map[string]any{"id": "1"},
			map[string]any{"id": "2"},
			map[string]any{"id": "3"},
		},
	}
	list, err := NewListResult(data, "todos").FinalizeClientSide(2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Rows) != 1 || list.Rows[0]["id"] != "3" || list.Total != 3 || list.Page != 2 {
		t.Fatalf("rows=%v total=%d page=%d", list.Rows, list.Total, list.Page)
	}
	pagination := list.Raw.(map[string]any)["pagination"].(map[string]any)
	if pagination["total"] != 3 || pagination["page"] != 2 {
		t.Fatalf("pagination=%v", pagination)
	}
}

func TestListResultWithRowsPaginatesAndUpdatesRaw(t *testing.T) {
	data := map[string]any{"todos": []any{}}
	rows := []map[string]any{{"id": "1"}, {"id": "2"}, {"id": "3"}}

	list, err := NewListResult(data, "todos").WithRows(rows, 0, 0).FinalizeClientSide(2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Rows) != 1 || list.Rows[0]["id"] != "3" || list.Total != 3 || list.Page != 2 {
		t.Fatalf("rows=%v total=%d page=%d", list.Rows, list.Total, list.Page)
	}
	got := list.Raw.(map[string]any)["todos"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["id"] != "3" {
		t.Fatalf("raw todos=%v", got)
	}
}

func TestPaginateRows(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}}
	if _, _, _, err := PaginateRows(rows, 2, 0); err == nil {
		t.Fatal("PaginateRows accepted --page without --limit")
	}

	pageRows, total, page, err := PaginateRows(rows, 2, 2)
	if err != nil {
		t.Fatalf("PaginateRows: %v", err)
	}
	if total != 3 || page != 2 || len(pageRows) != 1 || pageRows[0]["id"] != 3 {
		t.Fatalf("rows=%v total=%d page=%d", pageRows, total, page)
	}
}

func TestPaginateRowsPage1(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}, {"id": 4}, {"id": 5}}
	got, total, page, err := PaginateRows(rows, 1, 2)
	if err != nil {
		t.Fatalf("PaginateRows page=1: %v", err)
	}
	if total != 5 || page != 1 || len(got) != 2 {
		t.Fatalf("page=1: rows=%v total=%d page=%d", got, total, page)
	}
	if got[0]["id"] != 1 || got[1]["id"] != 2 {
		t.Fatalf("page=1 values: %v", got)
	}
}

func TestPaginateRowsZeroPageTreatedAsOne(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}}
	// page=0 with limit>0 should be treated as page=1
	got, total, page, err := PaginateRows(rows, 0, 2)
	if err != nil {
		t.Fatalf("PaginateRows page=0,limit=2: %v", err)
	}
	if total != 3 || page != 1 || len(got) != 2 {
		t.Fatalf("page=0,limit=2: rows=%v total=%d page=%d", got, total, page)
	}
	if got[0]["id"] != 1 || got[1]["id"] != 2 {
		t.Fatalf("page=0,limit=2 values: %v", got)
	}
}

func TestPaginateRowsNoPagination(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}}
	got, total, page, err := PaginateRows(rows, 0, 0)
	if err != nil {
		t.Fatalf("PaginateRows no pagination: %v", err)
	}
	if total != 3 || page != 0 || len(got) != 3 {
		t.Fatalf("no pagination: rows=%v total=%d page=%d", got, total, page)
	}
}

func TestPaginateRowsOutOfBounds(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}}
	// 3 items, limit=2 → only pages 1 and 2 have data; page 3 is out of bounds
	got, total, page, err := PaginateRows(rows, 3, 2)
	if err != nil {
		t.Fatalf("PaginateRows out-of-bounds: %v", err)
	}
	if total != 3 || page != 3 || len(got) != 0 {
		t.Fatalf("out-of-bounds: rows=%v total=%d page=%d", got, total, page)
	}
}

func TestPaginateRowsNegativePage(t *testing.T) {
	rows := []map[string]any{{"id": 1}}
	if _, _, _, err := PaginateRows(rows, -1, 2); err == nil {
		t.Fatal("expected error for negative page")
	}
}

func TestPaginateRowsNegativeLimit(t *testing.T) {
	rows := []map[string]any{{"id": 1}}
	if _, _, _, err := PaginateRows(rows, 0, -1); err == nil {
		t.Fatal("expected error for negative limit")
	}
}

// ── WithListRows ──────────────────────────────────────────────────────────────

func TestWithListRowsNonMapData(t *testing.T) {
	// When data is not a map, WithListRows should return the items slice directly.
	out := WithListRows("not-a-map", "data", []map[string]any{{"id": "1"}}, 1, 1)
	items, ok := out.([]any)
	if !ok {
		t.Fatalf("non-map data: got %T, want []any", out)
	}
	if len(items) != 1 {
		t.Fatalf("non-map data: got %d items, want 1", len(items))
	}
}

func TestWithListRowsPreservesOtherFields(t *testing.T) {
	data := map[string]any{
		"status": "ok",
		"todos":  []any{},
	}
	out := WithListRows(data, "todos", []map[string]any{{"id": "t1"}}, 5, 2)
	m := out.(map[string]any)
	if m["status"] != "ok" {
		t.Fatalf("status field lost: %v", m["status"])
	}
	pg, ok := m["pagination"].(map[string]any)
	if !ok {
		t.Fatalf("pagination missing or wrong type: %T", m["pagination"])
	}
	if pg["total"] != 5 || pg["page"] != 2 {
		t.Fatalf("pagination values wrong: %v", pg)
	}
}

func TestWithListRowsZeroTotalAndPage(t *testing.T) {
	// When both total and page are zero, pagination block is skipped.
	data := map[string]any{"data": []any{}}
	out := WithListRows(data, "data", []map[string]any{}, 0, 0)
	m := out.(map[string]any)
	if _, hasPg := m["pagination"]; hasPg {
		t.Fatal("pagination should not be set when total=0 and page=0")
	}
}

// ── AsMap ─────────────────────────────────────────────────────────────────────

func TestAsMapNil(t *testing.T) {
	if AsMap(nil) != nil {
		t.Fatal("AsMap(nil) should return nil")
	}
}

func TestAsMapNonMap(t *testing.T) {
	if AsMap("string") != nil {
		t.Fatal("AsMap(string) should return nil")
	}
	if AsMap(42) != nil {
		t.Fatal("AsMap(int) should return nil")
	}
}

func TestAsMapValid(t *testing.T) {
	input := map[string]any{"key": "value"}
	got := AsMap(input)
	if got == nil {
		t.Fatal("AsMap(map) should not return nil")
	}
	if got["key"] != "value" {
		t.Fatalf("AsMap: got %v, want key=value", got)
	}
}

// ── ClampRowsToLimit ──────────────────────────────────────────────────────────

func TestClampRowsToLimitZero(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}}
	got := ClampRowsToLimit(rows, 0)
	if len(got) != 3 {
		t.Fatalf("limit=0 should return all rows, got %d", len(got))
	}
}

func TestClampRowsToLimitGreaterThanLen(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}}
	got := ClampRowsToLimit(rows, 10)
	if len(got) != 2 {
		t.Fatalf("limit > len: got %d rows, want 2", len(got))
	}
}

func TestClampRowsToLimitLessThanLen(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}, {"id": 3}, {"id": 4}}
	got := ClampRowsToLimit(rows, 2)
	if len(got) != 2 {
		t.Fatalf("limit < len: got %d rows, want 2", len(got))
	}
	if got[0]["id"] != 1 || got[1]["id"] != 2 {
		t.Fatalf("limit < len: wrong values: %v", got)
	}
}

// ── PromptPick (unit tests for selection logic) ────────────────────────────

func TestPromptPickNumberSelection(t *testing.T) {
	rows := []map[string]any{
		{"id": "abc123", "title": "First"},
		{"id": "def456", "title": "Second"},
	}

	for _, tc := range []struct{ input, want string }{
		{"1", "First"}, {"2", "Second"}, {"abc123", "First"}, {"２", "Second"}, {"０2", "Second"},
	} {
		got, err := pickByInput(rows, tc.input, "id")
		if err != nil || got["title"] != tc.want {
			t.Errorf("choice %q: got %v, %v", tc.input, got, err)
		}
	}
	for _, id := range []string{"unknown-id", "123-abc", "a２", "file-４-2"} {
		if got, err := pickByInput(rows, id, "id"); err != nil || got["id"] != id {
			t.Errorf("opaque ID %q changed to %v, %v", id, got, err)
		}
	}
}

func TestChoiceRejectsConflictingRowNumberAndID(t *testing.T) {
	for _, number := range []string{"2", "２", "02"} {
		rows := []map[string]any{{"id": number}, {"id": "other"}}
		got, err := pickByInput(rows, number, "id")
		if got != nil || err == nil || !strings.Contains(err.Error(), "Pass the ID as an argument") {
			t.Errorf("conflicting choice %q selected %v, err=%v", number, got, err)
		}
		rows[0], rows[1] = rows[1], rows[0]
		if got, err = pickByInput(rows, number, "id"); err != nil || got["id"] != number {
			t.Errorf("same-row choice %q: got %v, %v", number, got, err)
		}
	}
	rows := []map[string]any{{"id": float64(42), "title": "Numbered"}}
	if got, err := pickByInput(rows, "42", "id"); err != nil || got["title"] != "Numbered" {
		t.Errorf("out-of-range exact ID: got %v, %v", got, err)
	}
}

func TestInvalidChoiceNeverBecomesAWriteTarget(t *testing.T) {
	rows := []map[string]any{{"id": "first"}, {"id": "second"}}
	for _, input := range []string{
		"0", "-1", "3", "＋３", "－１", "００", "４", "−2", "٣",
		"2.", "1.5", "１。", "1,2", "2 1",
		"999999999999999999999999999999999",
	} {
		if got, err := pickByInput(rows, input, "id"); err == nil || got != nil {
			t.Errorf("invalid row %q would target %v", input, got)
		}
	}
}

func TestPromptPickEmptyRows(t *testing.T) {
	picked, err := PromptPick(nil, nil, "id", "test")
	if err != nil {
		t.Fatal(err)
	}
	if picked != nil {
		t.Fatalf("empty rows should return nil")
	}
}

func TestNewListResultBareArrayFallback(t *testing.T) {
	// When the API returns a bare array (not wrapped in a keyed object),
	// NewListResult should still extract rows. Total is 0 because there
	// is no pagination metadata; FinalizeClientSide/ServerSide sets it.
	input := []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}
	list := NewListResult(input, "todos")
	if len(list.Rows) != 2 {
		t.Fatalf("bare array: got %d rows, want 2", len(list.Rows))
	}
	if list.Rows[0]["id"] != "a" {
		t.Fatalf("bare array: first row id = %v, want a", list.Rows[0]["id"])
	}
	// Bare arrays have no pagination metadata, so total starts at 0.
	// FinalizeServerSide/FinalizeClientSide fills it in from len(rows).
	if list.Total != 0 {
		t.Fatalf("bare array: total = %d, want 0 (no pagination in response)", list.Total)
	}
	list = list.FinalizeServerSide(0)
	if list.Total != 2 {
		t.Fatalf("bare array after finalize: total = %d, want 2", list.Total)
	}
}

func TestClientPaginationRejectsInvalidNumbersWithoutOverflow(t *testing.T) {
	rows := []map[string]any{{"id": 1}, {"id": 2}}
	list := ListResult{Rows: rows}
	for _, invalid := range [][2]int{{-1, 0}, {0, -1}, {1, 0}} {
		if _, err := list.FinalizeClientSide(invalid[0], invalid[1]); err == nil {
			t.Errorf("accepted --page %d --limit %d", invalid[0], invalid[1])
		}
	}
	for _, numbers := range [][2]int{{math.MaxInt, 2}, {math.MaxInt, math.MaxInt}, {2, math.MaxInt}} {
		page, total, number, err := PaginateRows(rows, numbers[0], numbers[1])
		if err != nil || len(page) != 0 || total != len(rows) || number != numbers[0] {
			t.Errorf("unexpected page for %v: %v, %d, %d, %v", numbers, page, total, number, err)
		}
	}
}

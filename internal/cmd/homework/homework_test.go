package homework

import (
	"maps"
	"math"
	"strings"
	"testing"
)

func TestHomeworkListPageDescribesFilteredRows(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		opts                     myHomeworkListOpts
		ids                      string
		page, size, total, pages int
	}{
		{"all", myHomeworkListOpts{}, "abc", 1, 3, 3, 1},
		{"limit", myHomeworkListOpts{limit: 2}, "ab", 1, 2, 3, 2},
		{"last", myHomeworkListOpts{page: 2, limit: 2}, "c", 2, 2, 3, 2},
		{"past", myHomeworkListOpts{page: 3, limit: 2}, "", 3, 2, 3, 2},
		{"pending", myHomeworkListOpts{pending: true, page: 2, limit: 1}, "c", 2, 1, 2, 2},
		{"done", myHomeworkListOpts{done: true}, "b", 1, 1, 1, 1},
		{"past filtered", myHomeworkListOpts{done: true, page: 2, limit: 1}, "", 2, 1, 1, 1},
		{"large", myHomeworkListOpts{page: math.MaxInt, limit: math.MaxInt}, "", math.MaxInt, math.MaxInt, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := map[string]any{
				"data": []any{
					map[string]any{"id": "a", "completion": nil},
					map[string]any{"id": "b", "completion": map[string]any{"completedAt": "2026-09-04T01:00:00Z"}},
					map[string]any{"id": "c", "completion": nil},
				},
				"pagination": map[string]any{"page": 1.0, "pageSize": 3.0, "total": 3.0, "totalPages": 1.0},
			}
			got, err := homeworkListPage(raw, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			meta := raw["pagination"].(map[string]any)
			want := map[string]any{"page": tc.page, "pageSize": tc.size, "total": tc.total, "totalPages": tc.pages}
			if !maps.Equal(meta, want) || got.Page != tc.page || got.Total != tc.total {
				t.Fatalf("page = %#v, want %#v", got, want)
			}
			items := raw["data"].([]any)
			if items == nil || len(items) != len(tc.ids) || len(got.Rows) != len(tc.ids) {
				t.Fatalf("rows = %#v, want IDs %q", got, tc.ids)
			}
			for i, id := range tc.ids {
				if got.Rows[i]["id"] != string(id) || items[i].(map[string]any)["id"] != string(id) {
					t.Fatalf("row %d = %#v, want ID %q", i, got, id)
				}
			}
		})
	}
}

func TestHomeworkListPageNoMatches(t *testing.T) {
	for _, limit := range []int{0, 2} {
		raw := map[string]any{
			"data":       []any{map[string]any{"id": "unfinished"}},
			"pagination": map[string]any{"page": 1.0, "pageSize": 1.0, "total": 1.0, "totalPages": 1.0},
		}
		list, err := homeworkListPage(raw, myHomeworkListOpts{done: true, limit: limit})
		if err != nil {
			t.Fatal(err)
		}
		if limit == 0 {
			limit = homeworkPageSize
		}
		want := map[string]any{"page": 1, "pageSize": limit, "total": 0, "totalPages": 1}
		if !maps.Equal(raw["pagination"].(map[string]any), want) || list.Total != 0 || len(list.Rows) != 0 {
			t.Fatalf("empty result = %#v, want %#v", list, want)
		}
	}
}

func TestFilterHomeworkRows_UsesCompletionWhenIsCompletedMissing(t *testing.T) {
	rows := []map[string]any{
		{"id": "done", "completion": map[string]any{"completedAt": "2025-06-01T00:00:00Z"}},
		{"id": "pending", "completion": nil},
	}

	cases := []struct {
		name string
		opts myHomeworkListOpts
		want string
	}{
		{name: "done", opts: myHomeworkListOpts{done: true}, want: "done"},
		{name: "pending", opts: myHomeworkListOpts{pending: true}, want: "pending"},
	}

	for _, tc := range cases {
		got := filterHomeworkRows(rows, tc.opts)
		if len(got) != 1 || got[0]["id"] != tc.want {
			t.Fatalf("%s: got %#v, want only %q", tc.name, got, tc.want)
		}
	}
}

func TestAnnotateHomeworkRows_NoCompletionRequiredIgnoresState(t *testing.T) {
	rows := []map[string]any{
		{
			"id":                 "ta-overdue",
			"completion":         map[string]any{"completedAt": "2000-06-01T00:00:00Z"},
			"completionRequired": false,
			"submissionDueAt":    "2000-06-02T23:59:00Z",
		},
	}

	annotateHomeworkRows(rows)
	if got := rows[0]["_done"]; got != "无需完成" {
		t.Fatalf("TA homework status = %v, want 无需完成", got)
	}
	if got := rows[0]["_due"]; got == "-" {
		t.Fatal("TA homework deadline was hidden")
	}
}

func TestFilterHomeworkRows_TAPendingUsesDeadline(t *testing.T) {
	rows := []map[string]any{
		{
			"id":                 "ta-overdue",
			"completionRequired": false,
			"submissionDueAt":    "2000-06-02T23:59:00Z",
		},
		{
			"id":                 "ta-upcoming",
			"completionRequired": false,
			"submissionDueAt":    "2999-06-02T23:59:00Z",
		},
		{
			"id":                 "ta-no-deadline",
			"completionRequired": false,
		},
	}

	got := filterHomeworkRows(rows, myHomeworkListOpts{pending: true})
	if len(got) != 2 || got[0]["id"] != "ta-upcoming" || got[1]["id"] != "ta-no-deadline" {
		t.Fatalf("TA pending rows = %#v, want upcoming and no-deadline", got)
	}
}

func TestReportHomeworkBatchResults_AllSuccess(t *testing.T) {
	data := map[string]any{
		"results": []any{
			map[string]any{"homeworkId": "h1", "success": true, "completed": true},
			map[string]any{"homeworkId": "h2", "success": true, "completed": true},
		},
	}
	rows := []map[string]any{
		{"id": "h1", "title": "PS1"},
		{"id": "h2", "title": "PS2"},
	}
	if err := reportHomeworkBatchResults(data, []string{"h1", "h2"}, rows, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReportHomeworkBatchResults_PartialFailure(t *testing.T) {
	data := map[string]any{
		"results": []any{
			map[string]any{"homeworkId": "h1", "success": true, "completed": true},
			map[string]any{"homeworkId": "h2", "success": false, "error": map[string]any{"message": "not found"}},
		},
	}
	err := reportHomeworkBatchResults(data, []string{"h1", "h2"}, []map[string]any{{"id": "h1", "title": "PS1"}}, true)
	if err == nil {
		t.Fatal("expected error for partial failure, got nil")
	}
	if !strings.Contains(err.Error(), "h2: not found") {
		t.Errorf("expected error to contain failed item, got %v", err)
	}
}

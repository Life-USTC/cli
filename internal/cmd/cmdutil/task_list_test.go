package cmdutil

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestOutputTaskRowsPreservesValuesAndPagination(t *testing.T) {
	const stamp = "2026-09-04T01:00:00Z"
	columns := []output.Column{{Header: "Title", Key: "title"}, {Header: "Due (Shanghai)", Key: "_due"}, {Header: "ID", Key: "id"}}
	for _, title := range []string{stamp, strings.Repeat("实验", 44) + "终\n\x1b[31m红色\x1b[0m"} {
		row := map[string]any{"id": stamp, "title": title, "_due": "2026-09-04 09:00"}
		list := ListResult{Rows: []map[string]any{row}, Total: 3, Page: 2}
		got := specification.Capture(t, "table", func() error { return OutputTaskRows(list, columns, 2) })
		if got.Err != nil || !strings.Contains(got.Output, "Showing 1 of 3 · page 2 of 2") ||
			!strings.Contains(got.Output, stamp) || !strings.Contains(got.Output, "2026-09-04 09:00") {
			t.Fatalf("task summary: %q, %v", got.Output, got.Err)
		}
		if title == stamp {
			if strings.Count(got.Output, stamp) != 2 || !strings.Contains(got.Output, "DUE (SHANGHAI)") {
				t.Fatalf("title and identifier must remain literal in table: %q", got.Output)
			}
		} else if !strings.Contains(got.Output, "终") || !strings.Contains(got.Output, "红色") ||
			!strings.Contains(got.Output, "ID: "+stamp) || strings.ContainsAny(got.Output, "\x1b…") || strings.Contains(got.Output, "\n红色") {
			t.Fatalf("fallback shortened or reinterpreted the task: %q", got.Output)
		}
		if row["id"] != stamp || row["title"] != title {
			t.Fatalf("display mutated original row: %#v", row)
		}
	}
}

func TestOutputTaskRowsDistinguishesMissingPages(t *testing.T) {
	list := ListResult{Page: 3, Total: 3}
	got := specification.Capture(t, "table", func() error { return OutputTaskRows(list, nil, 2) })
	if got.Err != nil || !strings.Contains(got.Output, "Page 3 is out of range") || !strings.Contains(got.Output, "total: 3 results") {
		t.Fatalf("out-of-range result: %q, %v", got.Output, got.Err)
	}
}

func TestOutputTaskRowsJSONBypassesFormatting(t *testing.T) {
	for _, key := range []string{"todos", "data"} {
		const title = "实验\n\x1b[31m红色\x1b[0m"
		raw := map[string]any{key: []any{map[string]any{"id": "abc", "title": title}}}
		list := NewListResult(raw, key)
		got := specification.Capture(t, "json", func() error { return OutputTaskRows(list, nil, 2) })
		var parsed map[string][]map[string]string
		if got.Err != nil || json.Unmarshal([]byte(got.Output), &parsed) != nil ||
			len(parsed) != 1 || len(parsed[key]) != 1 || parsed[key][0]["title"] != title {
			t.Fatalf("unexpected JSON: %q, %v", got.Output, got.Err)
		}
	}
}

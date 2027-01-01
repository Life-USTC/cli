package output

import (
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
)

var testAnsiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return testAnsiRe.ReplaceAllString(s, "") }

func TestChoiceTableKeepsNamesAndNumbersAtBothWidths(t *testing.T) {
	rows := []map[string]any{
		{"title": "Review lecture 1", "priority": "medium", "id": "tk-01"},
		{"title": "Review lecture 2", "priority": "high", "id": "tk-02"},
		{"title": "图的最短路径", "priority": "medium", "id": "tk-03"},
	}
	cols := []Column{{"Title", "title"}, {"Priority", "priority"}, {"ID", "id"}}
	for _, width := range []int{35, 36, 80} {
		var out strings.Builder
		choiceTableTo(&out, rows, cols, width)
		text := stripANSI(out.String())
		for _, line := range strings.Split(text, "\n") {
			if displayWidth(line) > width {
				t.Errorf("line %q exceeds %d columns", line, width)
			}
		}
		for _, row := range rows {
			if len(row) != 3 || !strings.Contains(text, row["title"].(string)) || !strings.Contains(text, row["id"].(string)) {
				t.Errorf("source changed or content lost: %v in %q", row, text)
			}
		}
		if width == 35 && !strings.Contains(text, "2. Review lecture 2\n   Priority high · ID tk-02") {
			t.Errorf("expected numbered, wrapped choices in %q", text)
		}
		if width >= 36 && (!strings.HasPrefix(text, "#  TITLE") || !strings.Contains(text, "3  图的最短路径")) {
			t.Errorf("expected a numbered table in %q", text)
		}
	}
}

func TestLiteralKeepsTextOnOneLineWithoutDateFormatting(t *testing.T) {
	for input, want := range map[string]string{
		"2027-01-08T05:22:00Z":    "2027-01-08T05:22:00Z",
		"实验-🧑‍💻.txt":              "实验-🧑‍💻.txt",
		"\x1b[31mnote\x1b[0m.pdf": "note.pdf",
		"a\nb\rc\td":              "a b c d",
		"a\u2028b\u2029c\u202ed":  "a b c d",
	} {
		if got := FormatCell(Literal(input)); got != want {
			t.Errorf("displayed %q as %q, want %q", input, got, want)
		}
	}
}

func TestChoiceLabelsStayLiteralWithoutAddingRows(t *testing.T) {
	rows := []map[string]any{
		{"filename": "notes\n2. more", "id": "file-1"},
		{"filename": "2027-01-08T05:22:00Z", "id": "file-2"},
	}
	var out strings.Builder
	choiceTableTo(&out, rows, []Column{{"Filename", "filename"}, {"ID", "id"}}, 80)
	text := stripANSI(out.String())
	if strings.Count(text, "\n") != 3 || !strings.Contains(text, "notes 2. more") || !strings.Contains(text, "2027-01-08T05:22:00Z") {
		t.Errorf("changed label or extra row in %q", text)
	}
}

func TestChoiceTableWrapsLongNamesAndIDs(t *testing.T) {
	name := strings.Repeat("数学复习", 7) + ".pdf"
	id := strings.Repeat("a1234", 12)
	var out strings.Builder
	choiceTableTo(&out, []map[string]any{{"filename": name, "id": id}}, []Column{{"Filename", "filename"}, {"ID", "id"}}, 40)
	text := stripANSI(out.String())
	for _, line := range strings.Split(text, "\n") {
		if displayWidth(line) > 40 {
			t.Errorf("line %q exceeds 40 columns", line)
		}
	}
	joined := strings.Join(strings.Fields(text), "")
	if joined != "1."+name+"ID"+id {
		t.Fatalf("filename or ID lost in %q", text)
	}
}

func TestWrapValueKeepsTheContinuationUnderItsLabel(t *testing.T) {
	for _, tc := range []struct {
		value, want string
		width       int
	}{
		{"School of Science", "School of\n    Science", 14},
		{"数学分析", "数学\n    分析", 8},
		{"\x1b[1m高新区\x1b[0m", "\x1b[1m高新区\x1b[0m", 10},
		{"9902003", "9902003", 11},
		{"long field", "long field", 0},
	} {
		if got := wrapValue(tc.value, 4, tc.width); got != tc.want {
			t.Errorf("wrapValue(%q, 4, %d) = %q, want %q", tc.value, tc.width, got, tc.want)
		}
	}
}

func TestResolveNameFallbacks(t *testing.T) {
	row := map[string]any{
		"category": map[string]any{"nameCn": "通识课"},
		"course":   map[string]any{"nameCn": "数学分析", "nameEn": "Mathematical Analysis"},
	}

	if got := Resolve(row, "category.name"); got != "通识课" {
		t.Fatalf("category.name fallback = %#v, want nameCn", got)
	}
	if got := Resolve(row, "course.namePrimary"); got != "数学分析" {
		t.Fatalf("course.namePrimary fallback = %#v, want nameCn", got)
	}
	if got := Resolve(row, "course.nameSecondary"); got != "Mathematical Analysis" {
		t.Fatalf("course.nameSecondary fallback = %#v, want nameEn", got)
	}
}

func TestJSONReturnsJQErrors(t *testing.T) {
	old := *Current
	defer func() { *Current = old }()

	Current.JQ = ".["
	if err := JSON(map[string]any{"ok": true}); err == nil {
		t.Fatal("JSON with invalid jq returned nil error")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestJSONToPropagatesWriterFailures(t *testing.T) {
	old := Current
	defer func() { Current = old }()
	for _, filter := range []string{"", ".name", "null", "."} {
		Current = &Opts{JQ: filter}
		if err := JSONTo(failingWriter{}, map[string]string{"name": "example"}); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("filter %q: expected broken pipe, got %v", filter, err)
		}
	}
}

func TestJQEncodesNonFiniteValuesAndRawStrings(t *testing.T) {
	var out strings.Builder
	if err := writeJQ(&out, nil, `"plain", null, nan, [nan, "<tag>"]`); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "plain\nnull\nnull\n[null,\"<tag>\"]\n" {
		t.Errorf("unexpected jq stream %q", got)
	}
}

func TestSelectFieldsBeforeJQOnRecordArrays(t *testing.T) {
	old := Current
	t.Cleanup(func() { Current = old })
	Current = &Opts{Fields: []string{"id", "optional"}, JQ: `.[] | [.id, .optional, .name]`}
	rows := []struct {
		ID   uint64 `json:"id"`
		Name string `json:"name"`
	}{
		{9007199254740993, "first"},
		{18446744073709551615, "second"},
	}
	var out strings.Builder
	if err := JSONTo(&out, rows); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "[9007199254740993,null,null]\n[18446744073709551615,null,null]\n" {
		t.Fatalf("unexpected selected fields: %s", got)
	}
}

// --- Resolve edge cases ---

func TestResolveEdgeCases(t *testing.T) {
	t.Run("key not found returns nil", func(t *testing.T) {
		if got := Resolve(map[string]any{"foo": "bar"}, "missing"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("direct existing key", func(t *testing.T) {
		if got := Resolve(map[string]any{"foo": "bar"}, "foo"); got != "bar" {
			t.Errorf("got %#v, want bar", got)
		}
	})

	t.Run("nil map returns nil", func(t *testing.T) {
		if got := Resolve(nil, "foo"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("empty map returns nil", func(t *testing.T) {
		if got := Resolve(map[string]any{}, "foo"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("dotted path exists", func(t *testing.T) {
		row := map[string]any{"course": map[string]any{"code": "MATH001"}}
		if got := Resolve(row, "course.code"); got != "MATH001" {
			t.Errorf("got %#v, want MATH001", got)
		}
	})

	t.Run("dotted path intermediate missing", func(t *testing.T) {
		row := map[string]any{"course": map[string]any{"code": "MATH001"}}
		if got := Resolve(row, "missing.code"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("dotted path parent is string", func(t *testing.T) {
		row := map[string]any{"course": "not-a-map"}
		if got := Resolve(row, "course.code"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("dotted path parent is number", func(t *testing.T) {
		row := map[string]any{"course": float64(42)}
		if got := Resolve(row, "course.code"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})
}

// TestResolveNameFallbackChain tests the two-level virtual key fallback chain.
func TestResolveNameFallbackChain(t *testing.T) {
	t.Run("typed empty localized names retain the available label", func(t *testing.T) {
		campus := map[string]any{"namePrimary": "", "nameCn": "东区", "nameEn": "East"}
		row := map[string]any{"campus": campus}
		if got := Resolve(row, "campus.namePrimary"); got != "东区" {
			t.Errorf("empty primary resolved to %#v", got)
		}
		campus["nameCn"] = " "
		if got := Resolve(row, "campus.namePrimary"); got != "East" {
			t.Errorf("empty alternative resolved to %#v", got)
		}
		campus["namePrimary"] = "Localized"
		if got := Resolve(row, "campus.namePrimary"); got != "Localized" {
			t.Errorf("published label resolved to %#v", got)
		}
	})

	t.Run("name prefers nameCn over nameEn", func(t *testing.T) {
		row := map[string]any{"nameCn": "数学", "nameEn": "Math"}
		if got := Resolve(row, "name"); got != "数学" {
			t.Errorf("got %#v, want 数学", got)
		}
	})

	t.Run("name falls back to nameEn when nameCn missing", func(t *testing.T) {
		row := map[string]any{"nameEn": "Math"}
		if got := Resolve(row, "name"); got != "Math" {
			t.Errorf("got %#v, want Math", got)
		}
	})

	t.Run("namePrimary falls back to nameEn when nameCn missing", func(t *testing.T) {
		row := map[string]any{"nameEn": "Math"}
		if got := Resolve(row, "namePrimary"); got != "Math" {
			t.Errorf("got %#v, want Math", got)
		}
	})

	t.Run("nameSecondary prefers nameEn over nameCn", func(t *testing.T) {
		row := map[string]any{"nameCn": "数学", "nameEn": "Math"}
		if got := Resolve(row, "nameSecondary"); got != "Math" {
			t.Errorf("got %#v, want Math", got)
		}
	})

	t.Run("nameSecondary falls back to nameCn when nameEn missing", func(t *testing.T) {
		row := map[string]any{"nameCn": "数学"}
		if got := Resolve(row, "nameSecondary"); got != "数学" {
			t.Errorf("got %#v, want 数学", got)
		}
	})

	t.Run("name returns nil when both missing", func(t *testing.T) {
		if got := Resolve(map[string]any{}, "name"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("namePrimary returns nil when both missing", func(t *testing.T) {
		if got := Resolve(map[string]any{}, "namePrimary"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})

	t.Run("nameSecondary returns nil when both missing", func(t *testing.T) {
		if got := Resolve(map[string]any{}, "nameSecondary"); got != nil {
			t.Errorf("got %#v, want nil", got)
		}
	})
}

// --- ApplyJQ ---

func TestApplyJQErrors(t *testing.T) {
	data := map[string]any{"key": "value", "num": float64(42)}

	if err := ApplyJQ(data, ".key"); err != nil {
		t.Errorf("valid .key expr returned error: %v", err)
	}
	if err := ApplyJQ(data, ".missing"); err != nil {
		t.Errorf("null-returning expr returned error: %v", err)
	}
	if err := ApplyJQ(data, ".num"); err != nil {
		t.Errorf("numeric expr returned error: %v", err)
	}
	if err := ApplyJQ([]any{1, 2, 3}, ".[]"); err != nil {
		t.Errorf("array iteration expr returned error: %v", err)
	}
	if err := ApplyJQ([]struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}{{ID: 1, Name: "one"}}, "length"); err != nil {
		t.Errorf("typed struct slice expr returned error: %v", err)
	}
	if err := ApplyJQ(data, ".invalid-["); err == nil {
		t.Error("invalid expr returned nil error")
	}
}

// --- FormatRelativeTime ---

func TestFormatTimeLeft(t *testing.T) {
	for remaining, want := range map[time.Duration]string{
		-365 * 24 * time.Hour:          "overdue",
		-30 * 24 * time.Hour:           "overdue",
		-30*24*time.Hour + time.Second: "29d ago",
		-time.Hour:                     "1h ago",
		-time.Minute:                   "1m ago",
		0:                              "just now",
		5 * time.Minute:                "in 5m",
		30 * 24 * time.Hour:            "in 30d",
	} {
		if got := FormatTimeLeft(remaining); got != want {
			t.Errorf("FormatTimeLeft(%s) = %q, want %q", remaining, got, want)
		}
	}
}

func TestFormatRelativeTime(t *testing.T) {
	t.Run("empty string returned unchanged", func(t *testing.T) {
		if got := FormatRelativeTime(""); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("invalid input returned unchanged", func(t *testing.T) {
		if got := FormatRelativeTime("not-a-date"); got != "not-a-date" {
			t.Errorf("got %q, want original string", got)
		}
	})

	t.Run("recent past is just now", func(t *testing.T) {
		s := time.Now().Add(-10 * time.Second).Format(time.RFC3339)
		if got := FormatRelativeTime(s); got != "just now" {
			t.Errorf("10s ago got %q, want 'just now'", got)
		}
	})

	t.Run("minutes ago", func(t *testing.T) {
		s := time.Now().Add(-30 * time.Minute).Format(time.RFC3339)
		got := FormatRelativeTime(s)
		if !strings.HasSuffix(got, "m ago") {
			t.Errorf("30m ago got %q, want Xm ago", got)
		}
	})

	t.Run("hours ago", func(t *testing.T) {
		s := time.Now().Add(-3 * time.Hour).Format(time.RFC3339)
		got := FormatRelativeTime(s)
		if !strings.HasSuffix(got, "h ago") {
			t.Errorf("3h ago got %q, want Xh ago", got)
		}
	})

	t.Run("days ago", func(t *testing.T) {
		s := time.Now().Add(-5 * 24 * time.Hour).Format(time.RFC3339)
		got := FormatRelativeTime(s)
		if !strings.HasSuffix(got, "d ago") {
			t.Errorf("5d ago got %q, want Xd ago", got)
		}
	})

	t.Run("far past uses the campus date", func(t *testing.T) {
		if got := FormatRelativeTime("2000-12-31T16:30:00Z"); got != "2001-01-01" {
			t.Errorf("campus date = %q", got)
		}
	})

	t.Run("far past returns date format", func(t *testing.T) {
		s := time.Now().Add(-60 * 24 * time.Hour).Format(time.RFC3339)
		got := FormatRelativeTime(s)
		if len(got) != 10 || got[4] != '-' || got[7] != '-' {
			t.Errorf("60d ago got %q, want YYYY-MM-DD", got)
		}
	})

	t.Run("future hours returns in X format", func(t *testing.T) {
		s := time.Now().Add(3 * time.Hour).Format(time.RFC3339)
		got := FormatRelativeTime(s)
		if !strings.HasPrefix(got, "in ") {
			t.Errorf("3h future got %q, want 'in ...'", got)
		}
	})

	t.Run("near future is in <1m", func(t *testing.T) {
		s := time.Now().Add(30 * time.Second).Format(time.RFC3339)
		if got := FormatRelativeTime(s); got != "in <1m" {
			t.Errorf("30s future got %q, want 'in <1m'", got)
		}
	})
}

// --- TableTo ---

// TestTableToEmptyWritesToWriter ensures the empty message goes to the provided writer.
func TestTableToEmptyWritesToWriter(t *testing.T) {
	var buf strings.Builder
	TableTo(&buf, nil, []Column{{Header: "Name", Key: "name"}}, "Custom empty message")
	out := stripANSI(buf.String())
	if !strings.Contains(out, "Custom empty message") {
		t.Errorf("empty message not in writer output: %q", buf.String())
	}
}

func TestTableFallbackOnlyWhenDisplayWidthWouldClipContent(t *testing.T) {
	rows := []map[string]any{{"course": "数学分析", "time": "23:00–01:00 (+1)"}}
	cols := []Column{{Header: "Course", Key: "course"}, {Header: "Time", Key: "time"}}
	fit := displayWidth("数学分析  23:00–01:00 (+1)")
	for _, width := range []int{fit - 1, fit, fit + 1} {
		var b strings.Builder
		tableTo(&b, rows, cols, "empty", width, func() { b.WriteString("narrow") })
		if width < fit && b.String() != "narrow" {
			t.Errorf("expected the narrow view, got %q", b.String())
		}
		if width >= fit && !strings.Contains(b.String(), "23:00–01:00 (+1)") {
			t.Errorf("missing complete time in %q", b.String())
		}
	}
}

// TestTableToNilCellValues ensures nil column values are rendered as "-".
func TestTableToNilCellValues(t *testing.T) {
	var buf strings.Builder
	rows := []map[string]any{{"code": "MATH001", "name": nil}}
	cols := []Column{
		{Header: "Code", Key: "code"},
		{Header: "Name", Key: "name"},
	}
	TableTo(&buf, rows, cols, "No results.")
	out := stripANSI(buf.String())
	if !strings.Contains(out, "MATH001") {
		t.Errorf("expected MATH001 in output: %q", out)
	}
	if !strings.Contains(out, "-") {
		t.Errorf("expected '-' placeholder for nil value: %q", out)
	}
}

// TestTableToMissingColumnKey ensures missing column keys don't panic.
func TestTableToMissingColumnKey(t *testing.T) {
	var buf strings.Builder
	rows := []map[string]any{{"code": "MATH001"}}
	cols := []Column{
		{Header: "Code", Key: "code"},
		{Header: "Missing", Key: "nonexistent"},
	}
	TableTo(&buf, rows, cols, "No results.")
	out := stripANSI(buf.String())
	if !strings.Contains(out, "MATH001") {
		t.Errorf("expected MATH001 in output: %q", out)
	}
}

// --- OutputList ---

func TestListPageCountUsesMatchingMetadata(t *testing.T) {
	page := map[string]any{"page": float64(3), "total": float64(41), "totalPages": float64(3)}
	data := map[string]any{"pagination": page}
	if got := listPageCount(data, 41, 3, 1); got != 3 {
		t.Fatalf("last page count = %d, want 3", got)
	}
	if got := listPageCount(data, 16, 3, 4); got != 4 {
		t.Fatalf("filtered count = %d, want 4", got)
	}
	if got := listPageCount(nil, 41, 1, 20); got != 3 {
		t.Fatalf("without metadata = %d, want 3", got)
	}
}

// TestOutputListEmptyZeroTotal verifies the empty state with total=0 doesn't error.
func TestOutputListEmptyZeroTotal(t *testing.T) {
	old := *Current
	defer func() { *Current = old }()
	Current.Format = "table"
	if err := OutputList(nil, nil, nil, 0, 0); err != nil {
		t.Errorf("OutputList empty got error: %v", err)
	}
}

// ── FormatCellPlain ────────────────────────────────────────────────────────────

func TestFormatCellPlain(t *testing.T) {
	cases := []struct {
		input any
		want  string
	}{
		{nil, "-"},
		{true, "yes"},
		{false, "no"},
		{float64(42), "42"},
		{float64(3.14), "3.14"},
		{"hello", "hello"},
		{"", "-"},
	}
	for _, tc := range cases {
		if got := FormatCellPlain(tc.input); got != tc.want {
			t.Errorf("FormatCellPlain(%v) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

// Package output provides gh-style pretty printing: tables, key-value,
// JSON, status messages, and script-friendly output (--jq).
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strings"
	"text/template"
	"time"

	"github.com/Life-USTC/CLI/internal/timeutil"
	"github.com/Life-USTC/client-core/calendar"
	"github.com/charmbracelet/x/ansi"
	"github.com/fatih/color"
	"github.com/itchyny/gojq"
	"github.com/mattn/go-runewidth"
	"golang.org/x/term"
)

// Opts holds output formatting preferences set from root flags.
type Opts struct {
	Format   string // "table" or "json"
	NoColor  bool
	Fields   []string // projected fields on a document or list items
	ItemPath string   // dotted path to a list, only for item projections
	Template string
	NoInput  bool
	JQ       string // jq filter expression (implies JSON)
	Verbose  bool

	compiledJQ       *gojq.Code
	compiledExpr     string
	compiledTemplate *template.Template
}

var Current = &Opts{Format: "table"}

func IsJSON() bool {
	return Current.Format == "json" || Current.JQ != "" || Current.Template != "" || len(Current.Fields) > 0
}
func IsTTY() bool       { return term.IsTerminal(int(os.Stdout.Fd())) }
func Writer() io.Writer { return os.Stdout }

func Hyperlink(text, target string) string {
	if text == "" {
		text = target
	}
	if target == "" || Current.NoColor || color.NoColor || !IsTTY() || os.Getenv("TERM") == "dumb" {
		return text
	}
	return "\x1b]8;;" + target + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// --- Logging helpers ---

// Errorf prints a red ✗ error to stderr.
func Errorf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", color.RedString("✗"), fmt.Sprintf(format, a...))
}

// Hint prints a dim hint to stderr.
func Hint(msg string) {
	fmt.Fprintf(os.Stderr, "%s\n", color.New(color.Faint).Sprintf("hint: %s", msg))
}

// VerboseF prints debug info to stderr when --verbose is set.
func VerboseF(format string, a ...any) {
	if !Current.Verbose {
		return
	}
	fmt.Fprintf(os.Stderr, "%s %s\n", color.New(color.Faint).Sprint("[verbose]"), fmt.Sprintf(format, a...))
}

// --- JQ filter ---

// Prepare validates output options before a command can perform a write.
// A jq runtime error can still depend on the data returned by the server.
func (o *Opts) Prepare() error {
	if o.Format != "table" && o.Format != "json" {
		return fmt.Errorf("invalid --format %q (choose table or json)", o.Format)
	}
	if o.Template != "" {
		if o.JQ != "" {
			return fmt.Errorf("choose either --template or --jq")
		}
		t, err := template.New("output").Option("missingkey=error").Parse(o.Template)
		if err != nil {
			return fmt.Errorf("invalid --template: %w", err)
		}
		o.compiledTemplate = t
	}
	if o.JQ == "" {
		return nil
	}
	program, err := compileJQ(o.JQ)
	if err != nil {
		return err
	}
	o.compiledExpr, o.compiledJQ = o.JQ, program
	return nil
}

func compileJQ(expr string) (*gojq.Code, error) {
	query, err := gojq.Parse(expr)
	if err != nil {
		return nil, fmt.Errorf("invalid --jq expression: %w", err)
	}
	program, err := gojq.Compile(query)
	if err != nil {
		return nil, fmt.Errorf("invalid --jq expression: %w", err)
	}
	return program, nil
}

// ApplyJQ applies a jq expression to data and prints results to stdout.
func ApplyJQ(data any, expr string) error {
	return writeJQ(os.Stdout, data, expr)
}

func writeJQ(w io.Writer, data any, expr string) error {
	normalized, err := normalizeJSON(data)
	if err != nil {
		return err
	}
	return writeNormalizedJQ(w, normalized, expr)
}

func writeNormalizedJQ(w io.Writer, data any, expr string) error {
	query := Current.compiledJQ
	if query == nil || expr != Current.compiledExpr {
		var err error
		query, err = compileJQ(expr)
		if err != nil {
			return err
		}
	}
	iter := query.Run(data)
	for {
		v, ok := iter.Next()
		if !ok {
			break
		}
		if err, isErr := v.(error); isErr {
			return fmt.Errorf("jq error: %w", err)
		}
		line, raw := v.(string)
		if !raw {
			b, err := gojq.Marshal(v)
			if err != nil {
				return fmt.Errorf("encode --jq result: %w", err)
			}
			line = string(b)
		}
		if _, err := fmt.Fprintln(w, line); err != nil {
			return fmt.Errorf("write --jq result: %w", err)
		}
	}
	return nil
}

func normalizeJSON(data any) (any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("prepare JSON output: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var normalized any
	if err := decoder.Decode(&normalized); err != nil {
		return nil, fmt.Errorf("prepare JSON output: %w", err)
	}
	return normalized, nil
}

// --- JSON output ---

func JSON(data any) error {
	return JSONTo(os.Stdout, data)
}

// JSONTo projects fields before filtering or rendering. Only normalized JSON
// values are exposed to templates, never methods on application types.
func JSONTo(w io.Writer, data any) error {
	if len(Current.Fields) > 0 || Current.Template != "" || Current.JQ != "" {
		var err error
		data, err = normalizeJSON(data)
		if err != nil {
			return err
		}
	}
	if len(Current.Fields) > 0 {
		// Older servers may return a bare array for the same command.
		if _, bare := data.([]any); Current.ItemPath != "" && !bare && data != nil {
			for _, part := range strings.Split(Current.ItemPath, ".") {
				obj, ok := data.(map[string]any)
				if !ok {
					return fmt.Errorf("expected list at %q", Current.ItemPath)
				}
				var found bool
				if data, found = obj[part]; !found {
					return fmt.Errorf("missing list at %q", Current.ItemPath)
				}
			}
			if _, ok := data.([]any); !ok && data != nil {
				return fmt.Errorf("expected list at %q", Current.ItemPath)
			}
		}
		var err error
		data, err = selectJSONFields(data, Current.Fields)
		if err != nil {
			return err
		}
	}
	if Current.JQ != "" {
		return writeNormalizedJQ(w, data, Current.JQ)
	}
	if Current.Template != "" {
		if Current.compiledTemplate == nil {
			if err := Current.Prepare(); err != nil {
				return err
			}
		}
		var result bytes.Buffer
		if err := Current.compiledTemplate.Execute(&result, data); err != nil {
			// Execution errors may contain private records and feed links.
			return fmt.Errorf("could not apply --template to the selected fields")
		}
		_, err := result.WriteTo(w)
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(data)
}

var jsonFieldName = regexp.MustCompile(`^[[:alpha:]_][[:alnum:]_-]*$`)

// ParseFields validates a comma-separated list of top-level JSON field names.
func ParseFields(list string) ([]string, error) {
	fields := strings.Split(list, ",")
	seen := make(map[string]bool, len(fields))
	for i, name := range fields {
		name = strings.TrimSpace(name)
		if !jsonFieldName.MatchString(name) {
			return nil, fmt.Errorf("expected comma-separated JSON field names, for example id,name")
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate JSON field %q", name)
		}
		seen[name] = true
		fields[i] = name
	}
	return fields, nil
}

func selectJSONFields(data any, fields []string) (any, error) {
	project := func(object map[string]any) map[string]any {
		selected := make(map[string]any, len(fields))
		for _, name := range fields {
			selected[name] = object[name]
		}
		return selected
	}
	switch value := data.(type) {
	case map[string]any:
		return project(value), nil
	case []any:
		selected := make([]any, 0, len(value))
		for _, item := range value {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("JSON field selection requires an object or an array of objects")
			}
			selected = append(selected, project(object))
		}
		return selected, nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("JSON field selection requires an object or an array of objects")
	}
}

// --- Table output ---

// Column describes a table column with a display header and a key path
// (dot-separated for nested access, e.g. "course.namePrimary").
type Column struct {
	Header string
	Key    string
}

// ansiRe strips ANSI escape sequences for width measurement.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// displayWidth returns the visual column width of s, ignoring ANSI codes.
func displayWidth(s string) int {
	return runewidth.StringWidth(ansiRe.ReplaceAllString(s, ""))
}

// padRight pads s to width w using display-aware padding.
func padRight(s string, w int) string {
	dw := displayWidth(s)
	if dw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-dw)
}

// termWidth returns the current terminal width, or 120 as default.
func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	return 120
}

func Table(rows []map[string]any, cols []Column) {
	TableTo(os.Stdout, rows, cols, "No results.")
}

func TableTo(w io.Writer, rows []map[string]any, cols []Column, emptyMsg string) {
	tableTo(w, rows, cols, emptyMsg, termWidth(), nil)
}

func tableTo(w io.Writer, rows []map[string]any, cols []Column, emptyMsg string, width int, narrow func()) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(w, color.New(color.Faint).Sprint(emptyMsg))
		return
	}

	formatted := make([][]string, len(rows))
	for r, row := range rows {
		formatted[r] = make([]string, len(cols))
		for i, c := range cols {
			formatted[r][i] = FormatCell(Resolve(row, c.Key))
		}
	}

	writeTable(w, cols, formatted, width, narrow)
}

// writeTable shares the fit check and layout across ordinary tables and
// choice lists, whose labels must remain literal even if they resemble dates.
func writeTable(w io.Writer, cols []Column, formatted [][]string, width int, narrow func()) {
	const gap = 2
	colWidths := make([]int, len(cols))
	for i, c := range cols {
		colWidths[i] = runewidth.StringWidth(strings.ToUpper(c.Header))
	}
	for _, cells := range formatted {
		for i, cell := range cells {
			if cw := displayWidth(cell); cw > colWidths[i] {
				colWidths[i] = cw
			}
		}
	}

	totalWidth := 0
	for i, cw := range colWidths {
		totalWidth += cw
		if i < len(colWidths)-1 {
			totalWidth += gap
		}
	}
	if totalWidth > width && narrow != nil {
		narrow()
		return
	}
	if totalWidth > width && len(colWidths) > 1 {
		// Proportionally shrink all columns to fit.
		// Compute available space (subtract inter-column gaps).
		available := width - (len(colWidths)-1)*gap
		if available < len(colWidths)*4 {
			available = len(colWidths) * 4
		}
		// Proportional shrink, preserving relative ratios.
		sum := 0
		for _, cw := range colWidths {
			sum += cw
		}
		for i := range colWidths {
			if sum > 0 {
				colWidths[i] = colWidths[i] * available / sum
			}
			if colWidths[i] < 4 {
				colWidths[i] = 4
			}
		}
	}

	// Print header
	hdrParts := make([]string, len(cols))
	for i, col := range cols {
		label := color.New(color.Bold, color.Faint).Sprint(strings.ToUpper(col.Header))
		hdrParts[i] = padRight(label, colWidths[i])
	}
	_, _ = fmt.Fprintln(w, strings.Join(hdrParts, strings.Repeat(" ", gap)))

	// Print rows
	for _, cells := range formatted {
		parts := make([]string, len(cols))
		for i, cell := range cells {
			dw := displayWidth(cell)
			if dw > colWidths[i] {
				plain := ansiRe.ReplaceAllString(cell, "")
				cell = runewidth.Truncate(plain, colWidths[i]-1, "…")
			}
			if i < len(cols)-1 {
				cell = padRight(cell, colWidths[i])
			}
			parts[i] = cell
		}
		_, _ = fmt.Fprintln(w, strings.Join(parts, strings.Repeat(" ", gap)))
	}
}

// --- Key-value output ---

func KV(pairs []KVPair) {
	KVWithTitle(pairs, "")
}

func KVWithTitle(pairs []KVPair, title string) {
	printKV(pairs, title, 0)
}

// WrappedKV aligns continuation lines under their value in a narrow terminal.
// Redirected output keeps each field on one line.
func WrappedKV(pairs []KVPair, title string) {
	width, _, _ := term.GetSize(int(os.Stdout.Fd()))
	printKV(pairs, title, width)
}

func printKV(pairs []KVPair, title string, width int) {
	if title != "" {
		fmt.Println()
		Bold("  " + title)
	}

	maxKey := 0
	for _, p := range pairs {
		if dw := displayWidth(p.Key); dw > maxKey {
			maxKey = dw
		}
	}

	for _, p := range pairs {
		if p.SkipEmpty && (p.Value == nil || fmt.Sprint(p.Value) == "") {
			continue
		}
		label := color.New(color.Bold).Sprintf("  %-*s  ", maxKey+1, p.Key+":")
		value := FormatCell(p.Value)
		if width > 0 {
			value = wrapValue(value, displayWidth(label), width)
		}
		fmt.Printf("%s%s\n", label, value)
	}
}

func wrapValue(value string, indent, width int) string {
	if width <= indent || displayWidth(value) <= width-indent {
		return value
	}
	wrapped := ansi.Wrap(value, width-indent, "")
	return strings.ReplaceAll(wrapped, "\n", "\n"+strings.Repeat(" ", indent))
}

type KVPair struct {
	Key       string
	Value     any
	SkipEmpty bool
}

// --- High-level helpers ---

func OutputList(raw any, rows []map[string]any, cols []Column, total, page int) error {
	return outputList(raw, rows, cols, total, page, 0, nil)
}

// OutputListPage keeps the requested page size for a short final page.
func OutputListPage(raw any, rows []map[string]any, cols []Column, total, page, pageSize int, narrow func()) error {
	return outputList(raw, rows, cols, total, page, pageSize, narrow)
}

// OutputListWithFallback uses narrow instead of clipping cells when the full
// table won't fit. JSON, pagination and empty states are shared with OutputList.
func OutputListWithFallback(raw any, rows []map[string]any, cols []Column, total, page int, narrow func()) error {
	return outputList(raw, rows, cols, total, page, 0, narrow)
}

func outputList(raw any, rows []map[string]any, cols []Column, total, page, pageSize int, narrow func()) error {
	if IsJSON() {
		return JSON(raw)
	}

	// Pagination header
	if total > 0 && len(rows) > 0 {
		if total > len(rows) {
			if page > 0 {
				pages := listPageCount(raw, total, page, max(pageSize, len(rows)))
				Dim(fmt.Sprintf("  Showing %d of %d · page %d of %d", len(rows), total, page, pages))
			} else {
				Dim(fmt.Sprintf("  Showing %d of %d · use --page/-p to paginate", len(rows), total))
			}
		} else {
			Dim(fmt.Sprintf("  %d result(s)", total))
		}
	}

	// Empty state
	if len(rows) == 0 {
		if total > 0 && page > 0 {
			// We have results but this page is empty — out of bounds
			Warning(fmt.Sprintf("Page %d is out of range (total: %d results)", page, total))
			Hint("try a lower --page value")
		} else {
			Dim("  No results found.")
			Hint("try adjusting your filters, or run without filters to see all items")
		}
		return nil
	}

	tableTo(os.Stdout, rows, cols, "No results.", termWidth(), narrow)
	return nil
}

// A short final page cannot tell us the page size. Prefer the server's count
// when it describes this result. Local filters may have changed the total.
func listPageCount(raw any, total, page, shown int) int {
	data, _ := raw.(map[string]any)
	pagination, _ := data["pagination"].(map[string]any)
	pages, _ := pagination["totalPages"].(float64)
	if pagination["total"] == float64(total) && pagination["page"] == float64(page) &&
		pages >= float64(page) && pages <= float64(total) && pages == math.Trunc(pages) {
		return int(pages)
	}
	return int(math.Ceil(float64(total) / float64(shown)))
}

func OutputDetail(raw any, fields []FieldDef, title string) error {
	if IsJSON() {
		return JSON(raw)
	}
	data, _ := raw.(map[string]any)
	pairs := make([]KVPair, 0, len(fields))
	for _, f := range fields {
		pairs = append(pairs, KVPair{
			Key:       f.Label,
			Value:     Resolve(data, f.Key),
			SkipEmpty: f.SkipEmpty,
		})
	}
	KVWithTitle(pairs, title)
	return nil
}

type FieldDef struct {
	Key       string
	Label     string
	SkipEmpty bool
}

// --- Status messages ---

func Success(msg string) { fmt.Printf("%s %s\n", color.GreenString("✓"), msg) }
func Warning(msg string) { fmt.Printf("%s %s\n", color.YellowString("!"), msg) }
func Error(msg string)   { fmt.Fprintf(os.Stderr, "%s %s\n", color.RedString("✗"), msg) }
func Info(msg string)    { Dim("  " + msg) }
func Bold(msg string)    { fmt.Println(color.New(color.Bold).Sprint(msg)) }
func Dim(msg string)     { fmt.Println(color.New(color.Faint).Sprint(msg)) }

func Panel(title string, lines ...string) {
	width := displayWidth(title)
	for _, line := range lines {
		if w := displayWidth(line); w > width {
			width = w
		}
	}
	if width < 8 {
		width = 8
	}

	border := "+" + strings.Repeat("-", width+2) + "+"
	fmt.Println(color.New(color.Faint).Sprint(border))
	if title != "" {
		fmt.Printf("%s %s%s %s\n",
			color.New(color.Faint).Sprint("|"),
			color.New(color.Bold).Sprint(title),
			strings.Repeat(" ", width-displayWidth(title)),
			color.New(color.Faint).Sprint("|"),
		)
		if len(lines) > 0 {
			fmt.Println(color.New(color.Faint).Sprint("| " + strings.Repeat("-", width) + " |"))
		}
	}
	for _, line := range lines {
		fmt.Printf("%s %s%s %s\n",
			color.New(color.Faint).Sprint("|"),
			line,
			strings.Repeat(" ", width-displayWidth(line)),
			color.New(color.Faint).Sprint("|"),
		)
	}
	fmt.Println(color.New(color.Faint).Sprint(border))
}

// --- Formatting helpers ---

func Resolve(m map[string]any, key string) any {
	parts := strings.Split(key, ".")
	var cur any = m
	for _, p := range parts {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if p == "namePrimary" {
			// Older responses may omit the localized label. Generated Go
			// models represent that omission as an empty string.
			cur = firstName(mm, "namePrimary", "nameCn", "nameEn")
			continue
		}
		val, exists := mm[p]
		if exists {
			cur = val
			continue
		}
		switch p {
		case "name":
			cur = firstName(mm, "nameCn", "nameEn")
		case "nameSecondary":
			cur = firstName(mm, "nameEn", "nameCn")
		default:
			return nil
		}
	}
	return cur
}

func firstName(row map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := row[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return nil
}

// FormatCellPlain formats a cell value without ANSI colors or timestamp
// rewriting. It is intended for TUI rendering where colors are applied later
// and timestamps should display as-is.
func FormatCellPlain(v any) string {
	if v == nil {
		return "-"
	}
	switch val := v.(type) {
	case bool:
		if val {
			return "yes"
		}
		return "no"
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	case string:
		if val == "" {
			return "-"
		}
		return val
	default:
		return fmt.Sprint(v)
	}
}

func FormatCell(v any) string {
	if v == nil {
		return color.New(color.Faint).Sprint("-")
	}
	switch val := v.(type) {
	case bool:
		if val {
			return color.GreenString("✓")
		}
		return color.New(color.Faint).Sprint("✗")
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%d", int64(val))
		}
		return fmt.Sprintf("%g", val)
	case string:
		if t, ok := timeutil.ParseAPI(val); ok {
			return t.Format("2006-01-02 15:04")
		}
		return val
	default:
		return fmt.Sprint(v)
	}
}

func FormatRelativeTime(s string) string {
	t, ok := timeutil.ParseAPI(s)
	if !ok {
		return s
	}
	return relativeTime(time.Until(t), calendar.ShanghaiDate(t))
}

// FormatTimeLeft accompanies the exact due date in task lists. Keep overdue
// work recognizable without color, even beyond the relative date window.
func FormatTimeLeft(remaining time.Duration) string {
	return relativeTime(remaining, "overdue")
}

func relativeTime(remaining time.Duration, farPast string) string {
	switch {
	case remaining > 0:
		return formatFuture(remaining)
	case remaining > -time.Minute:
		return "just now"
	case remaining > -time.Hour:
		return fmt.Sprintf("%dm ago", -remaining/time.Minute)
	case remaining > -24*time.Hour:
		return fmt.Sprintf("%dh ago", -remaining/time.Hour)
	case remaining > -30*24*time.Hour:
		return fmt.Sprintf("%dd ago", -remaining/(24*time.Hour))
	default:
		return farPast
	}
}

func formatFuture(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "in <1m"
	case d < time.Hour:
		return fmt.Sprintf("in %dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("in %dh", int(d.Hours()))
	default:
		return fmt.Sprintf("in %dd", int(d.Hours()/24))
	}
}

// Package cmdutil provides shared helpers for all commands.
package cmdutil

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

// ServerFromCmd extracts the --server flag, falling back to the configured default.
func ServerFromCmd(cmd *cobra.Command) string {
	flags := cmd.Root().PersistentFlags()
	server, _ := flags.GetString("server")
	if server == "" && !flags.Changed("server") {
		return config.GetDefaultServer()
	}
	return server
}

// TrimmedUTF16Length matches the server’s string bounds after trimming.
func TrimmedUTF16Length(value string) int {
	return UTF16Length(strings.TrimSpace(value))
}

// UTF16Length counts JavaScript string units, including any surrounding whitespace.
func UTF16Length(value string) int {
	n := 0
	for _, r := range value {
		n += utf16.RuneLen(r)
	}
	return n
}

// StringPtrIfSet returns a pointer for non-empty flag values.
func StringPtrIfSet(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// IntStringPtrIfPositive returns a decimal string pointer for positive flag values.
func IntStringPtrIfPositive(value int) *string {
	if value <= 0 {
		return nil
	}
	result := strconv.Itoa(value)
	return &result
}

// Int64PtrIfPositive returns a pointer for positive integer flag values.
func Int64PtrIfPositive(value int) *int64 {
	if value <= 0 {
		return nil
	}
	result := int64(value)
	return &result
}

// Int64PtrIfSet parses a non-empty integer flag value.
func Int64PtrIfSet(value string) (*int64, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid integer %q", value)
	}
	return &parsed, nil
}

// ShouldUseInteractive decides whether a command should open a TUI.
//
// Default behavior: in a TTY with no explicit list/filter flags set, the TUI
// opens automatically so users can browse interactively. Any changed flag
// (--search, --limit, etc.) switches to plain table output for scripting.
//
// Override with --interactive to force the TUI (requires a terminal), or
// --no-interactive to suppress it (useful in aliases or scripts).
func ShouldUseInteractive(cmd *cobra.Command, force, disabled bool) (bool, error) {
	if force && disabled {
		return false, fmt.Errorf("--interactive and --no-interactive cannot be used together")
	}
	if force && output.IsJSON() {
		return false, fmt.Errorf("--interactive requires table output")
	}
	if disabled {
		return false, nil
	}
	if force {
		if !IsInteractive() {
			return false, fmt.Errorf("--interactive requires a terminal")
		}
		return true, nil
	}
	if !IsInteractive() || output.IsJSON() {
		return false, nil
	}
	hasFilter := false
	cmd.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Changed && flag.Name != "interactive" && flag.Name != "no-interactive" {
			hasFilter = true
		}
	})
	return !hasFilter, nil
}

// FormatWeekday converts API weekday values (1=Mon, 7=Sun) to short names.
func FormatWeekday(value any) (string, bool) {
	var day int
	switch v := value.(type) {
	case float64:
		day = int(v)
	case int:
		day = v
	case string:
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", false
		}
		day = n
	default:
		return "", false
	}

	switch day {
	case 1:
		return "Mon", true
	case 2:
		return "Tue", true
	case 3:
		return "Wed", true
	case 4:
		return "Thu", true
	case 5:
		return "Fri", true
	case 6:
		return "Sat", true
	case 7:
		return "Sun", true
	default:
		return "", false
	}
}

// FormatHHMM converts numeric API times such as 830 to "08:30".
// Accept midnight, including the end-of-day clock 24:00.
func FormatHHMM(value any) (string, bool) {
	var raw int
	switch v := value.(type) {
	case float64:
		raw = int(v)
		if float64(raw) != v {
			return "", false
		}
	case int:
		raw = v
	case string:
		if len(v) == 5 && v[2] == ':' {
			v = v[:2] + v[3:]
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", false
		}
		raw = n
	default:
		return "", false
	}
	if raw < 0 || raw > 2400 || raw%100 >= 60 {
		return "", false
	}
	return fmt.Sprintf("%02d:%02d", raw/100, raw%100), true
}

// AddListFlags registers the standard --limit/-L and --page/-p flags on a command.
func AddListFlags(cmd *cobra.Command, page, limit *int) {
	cmd.Flags().IntVarP(limit, "limit", "L", 0, "Maximum number of results to fetch")
	cmd.Flags().IntVarP(page, "page", "p", 0, "Page number for paginated results")
}

// IsInteractive reports whether stdin and stdout are both terminals.
func IsInteractive() bool {
	return !output.Current.NoInput && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// ErrPromptCancelled stops a command without treating closed input as a
// submitted value, even when the field would accept an empty line.
var ErrPromptCancelled = errors.New("prompt cancelled")

// PromptText accepts an empty line only when the user presses Enter.
func PromptText(label string) (string, error) {
	if output.Current.NoInput {
		return "", fmt.Errorf("cannot prompt with --no-input")
	}
	fmt.Printf("%s ", outputPrompt(label))
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fmt.Println()
		if errors.Is(err, io.EOF) {
			return "", ErrPromptCancelled
		}
		return "", fmt.Errorf("could not read %s: %w", label, err)
	}
	return strings.TrimSpace(line), nil
}

// PromptSelect lets a user choose by 1-based index or by exact choice text.
func PromptSelect(label string, choices []string) (string, error) {
	if len(choices) == 0 {
		return "", ErrPromptCancelled
	}
	output.Panel(label)
	for i, c := range choices {
		fmt.Printf("  %d) %s\n", i+1, c)
	}
	output.Dim(choiceRange(len(choices)) + " or name")
	text, err := PromptText("Choice")
	if err != nil || text == "" {
		return "", err
	}
	number := strings.Map(choiceDigit, text)
	for i, c := range choices {
		if number == strconv.Itoa(i+1) || strings.EqualFold(text, c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("choose %s or enter a listed name", choiceRange(len(choices)))
}

// PromptPick displays a table and lets the user pick an item by number
// (1-based) or by typing an ID directly. Returns the selected row, or nil
// if cancelled. The idKey specifies which column holds the unique identifier.
func PromptPick(rows []map[string]any, cols []output.Column, idKey string, prompt string) (map[string]any, error) {
	if len(rows) == 0 {
		return nil, nil
	}

	output.Bold(prompt)
	output.ChoiceTable(rows, cols)
	output.Dim(choiceRange(len(rows)) + " or ID · Leave blank to cancel")

	input, err := PromptText("Choice")
	if err != nil {
		return nil, err
	}
	if input == "" {
		output.Warning("Cancelled.")
		return nil, nil
	}
	return pickByInput(rows, input, idKey)
}

func choiceRange(count int) string {
	if count == 1 {
		return "1"
	}
	return fmt.Sprintf("1-%d", count)
}

// Normalize full-width input for row numbers only. IDs stay byte-exact.
func choiceDigit(r rune) rune {
	switch {
	case r >= '０' && r <= '９':
		return r - '０' + '0'
	case r == '＋':
		return '+'
	case r == '－' || r == '−':
		return '-'
	}
	return r
}

func pickByInput(rows []map[string]any, input string, idKey string) (map[string]any, error) {
	number := strings.Map(choiceDigit, input)
	n, err := strconv.Atoi(number)
	inRange := err == nil && n >= 1 && n <= len(rows)

	for i, row := range rows {
		if id := row[idKey]; id != nil && fmt.Sprint(id) == input {
			if inRange && n != i+1 {
				return nil, fmt.Errorf("ambiguous choice. Row %d matches the ID on row %d. Pass the ID as an argument", n, i+1)
			}
			return row, nil
		}
	}
	if inRange {
		return rows[n-1], nil
	}

	// A number outside the list, even with the printed dot or an extra
	// separator, must never become a write target. Positional IDs stay exact.
	if strings.TrimFunc(strings.TrimLeft(number, "+-"), func(r rune) bool {
		return unicode.IsDigit(r) || unicode.IsSpace(r) || strings.ContainsRune(".,．。，", r)
	}) == "" {
		return nil, fmt.Errorf("choose %s or pass an ID directly", choiceRange(len(rows)))
	}
	return map[string]any{idKey: input}, nil
}

func outputPrompt(label string) string {
	return fmt.Sprintf("%s %s:", outputPromptMarker(), label)
}

func outputPromptMarker() string {
	return ">"
}

// ExtractList pulls rows and pagination info from a standard API list response.
// The API may return pagination at the top level or nested under a "pagination" key:
//
//	{"data": [...], "pagination": {"total": N, "page": N, "totalPages": N}}
//	{"todos": [...]}
func ExtractList(data any, listKeys ...string) (raw any, rows []map[string]any, total int, page int) {
	raw = data
	m, ok := data.(map[string]any)
	if !ok {
		if arr, ok := data.([]any); ok {
			rows = toRows(arr)
		}
		return
	}

	keys := listKeys
	if len(keys) == 0 {
		keys = []string{"items", "data", "results"}
	}

	for _, key := range keys {
		if list, ok := m[key]; ok {
			if arr, ok := list.([]any); ok {
				rows = toRows(arr)
				break
			}
		}
	}

	// Extract pagination — check nested "pagination" object first, then top-level
	pg := m
	if nested, ok := m["pagination"].(map[string]any); ok {
		pg = nested
	}
	if t, ok := pg["total"].(float64); ok {
		total = int(t)
	}
	if p, ok := pg["page"].(float64); ok {
		page = int(p)
	}
	return
}

type ListResult struct {
	Raw   any
	Rows  []map[string]any
	Total int
	Page  int
	Key   string
}

// NewListResult extracts rows and pagination metadata from a list response.
// If the explicit key yields no rows, it falls back to treating the entire
// response as an array — matching the previous ExtractList behavior.
func NewListResult(data any, key string) ListResult {
	keys := []string{}
	if key != "" {
		keys = append(keys, key)
	}
	raw, rows, total, page := ExtractList(data, keys...)
	if key == "" {
		key = "data"
	}
	// Fallback: bare array response not wrapped in a keyed object.
	if len(rows) == 0 {
		if arr, ok := data.([]any); ok {
			rows = toRows(arr)
			total = len(rows)
		}
	}
	return ListResult{Raw: raw, Rows: rows, Total: total, Page: page, Key: key}
}

// WithRows returns a result with filtered/sorted rows. The Raw field is not
// updated — call FinalizeClientSide or FinalizeServerSide afterward to
// synchronize Raw with the new rows for consistent JSON/jq output.
func (r ListResult) WithRows(rows []map[string]any, total, page int) ListResult {
	r.Rows = rows
	r.Total = total
	r.Page = page
	return r
}

// FinalizeClientSide applies client-side pagination and rewrites Raw so JSON
// and table output show the same rows.
func (r ListResult) FinalizeClientSide(page, limit int) (ListResult, error) {
	var err error
	if page != 0 || limit != 0 {
		r.Rows, r.Total, r.Page, err = PaginateRows(r.Rows, page, limit)
		if err != nil {
			return ListResult{}, err
		}
	} else if r.Total == 0 {
		r.Total = len(r.Rows)
	}
	r.Raw = WithListRows(r.Raw, r.Key, r.Rows, r.Total, r.Page)
	return r, nil
}

// FinalizeServerSide clamps rows when a server ignores limit and rewrites Raw so
// JSON and table output show the same rows.
func (r ListResult) FinalizeServerSide(limit int) ListResult {
	r.Rows = ClampRowsToLimit(r.Rows, limit)
	if r.Total == 0 {
		r.Total = len(r.Rows)
	}
	r.Raw = WithListRows(r.Raw, r.Key, r.Rows, r.Total, r.Page)
	return r
}

func toRows(arr []any) []map[string]any {
	rows := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if row, ok := item.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// RowsFromAny converts an API array value into table rows, ignoring non-object
// entries to match the existing detail-rendering behavior.
func RowsFromAny(data any) []map[string]any {
	arr, ok := data.([]any)
	if !ok {
		return nil
	}
	return toRows(arr)
}

// ValidateClientPage checks pagination before an endpoint without native paging is queried.
func ValidateClientPage(page, limit int) error {
	if page < 0 {
		return fmt.Errorf("--page must be non-negative")
	}
	if limit < 0 {
		return fmt.Errorf("--limit must be non-negative")
	}
	if page > 0 && limit == 0 {
		return fmt.Errorf("--page requires --limit for client-side pagination")
	}
	return nil
}

// PaginateRows applies client-side pagination for endpoints that do not expose
// page/limit parameters. A zero page means page 1 when a limit is set.
func PaginateRows(rows []map[string]any, page, limit int) ([]map[string]any, int, int, error) {
	if err := ValidateClientPage(page, limit); err != nil {
		return nil, 0, 0, err
	}
	total := len(rows)
	if limit == 0 {
		return rows, total, page, nil
	}
	if page == 0 {
		page = 1
	}
	// Compare before multiplying, even for page numbers near MaxInt.
	if total == 0 || page-1 > (total-1)/limit {
		return []map[string]any{}, total, page, nil
	}
	start := (page - 1) * limit
	end := start + min(limit, total-start)
	return rows[start:end], total, page, nil
}

// ClampRowsToLimit trims rows when a server ignores --limit. It is harmless when
// the server already honored the requested limit.
func ClampRowsToLimit(rows []map[string]any, limit int) []map[string]any {
	if limit <= 0 || len(rows) <= limit {
		return rows
	}
	return rows[:limit]
}

// WithListRows returns data with key replaced by rows and pagination metadata
// updated. It preserves other top-level response fields when possible.
func WithListRows(data any, key string, rows []map[string]any, total, page int) any {
	items := RowsAsAny(rows)
	m, ok := data.(map[string]any)
	if !ok {
		return items
	}
	m[key] = items
	if total > 0 || page > 0 {
		pg, _ := m["pagination"].(map[string]any)
		if pg == nil {
			pg = map[string]any{}
		}
		pg["total"] = total
		if page > 0 {
			pg["page"] = page
		}
		m["pagination"] = pg
	}
	return m
}

// RowsAsAny converts []map[string]any to []any for JSON/jq compatibility.
func RowsAsAny(rows []map[string]any) []any {
	items := make([]any, len(rows))
	for i, row := range rows {
		items[i] = row
	}
	return items
}

// AsMap safely casts any to map[string]any.
func AsMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

// FilterCompletions returns matching values or shell guidance for an unknown prefix.
func FilterCompletions(completions []string, toComplete, noMatchHelp string) []string {
	if toComplete == "" {
		return completions
	}

	var filtered []string
	for _, candidate := range completions {
		if strings.HasPrefix(candidate, toComplete) {
			filtered = append(filtered, candidate)
		}
	}
	if len(filtered) == 0 {
		if noMatchHelp == "" {
			noMatchHelp = "Press TAB again after entering a longer prefix."
		}
		filtered = cobra.AppendActiveHelp(filtered, noMatchHelp)
	}
	return filtered
}

// CompleteChoices completes static flag values, with optional Cobra descriptions.
func CompleteChoices(choices []string) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
		return FilterCompletions(choices, prefix, ""), cobra.ShellCompDirectiveNoFileComp
	}
}

// CompletionValues returns the bare values from Cobra's described choices.
func CompletionValues(choices []string) []string {
	values := make([]string, len(choices))
	for i, choice := range choices {
		values[i], _, _ = strings.Cut(choice, "\t")
	}
	return values
}

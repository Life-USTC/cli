package root

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTerminalHelpKeepsNamesWholeAndExamplesIntact(t *testing.T) {
	root := NewCmdRoot()
	for _, tc := range []struct {
		path  string
		width int
		want  string
	}{
		{"workspace", 40, "young-organizer-subscription"},
		{"workspace school exam", 50, "PASSPORT_UNDERGRADUATE_USERNAME"},
		{"catalog young-event get", 50, "--structured"},
		{"catalog young-event get", 80, "[flags]"},
		{"config set-school-programs", 40, "undergraduate,graduate>"},
	} {
		cmd := findCommand(root, strings.Fields(tc.path)...)
		cmd.InitDefaultHelpFlag()
		var out strings.Builder
		helpWriter{&out, tc.width}.render(cmd)
		text := ansi.Strip(out.String())
		for _, token := range []string{tc.want, "life-ustc.tiankaima.dev", "LIFE_USTC_SERVER"} {
			if !strings.Contains(text, token) {
				t.Errorf("%s at width %d split %q in:\n%s", tc.path, tc.width, token, text)
			}
		}
		if example := strings.TrimSpace(cmd.Example); example != "" {
			if !strings.Contains(text, example) {
				t.Errorf("%s changed example indentation or line breaks:\n%s", tc.path, text)
			}
			text = strings.Replace(text, example, "", 1)
		}
		for _, line := range strings.Split(text, "\n") {
			if ansi.StringWidth(line) > tc.width {
				t.Errorf("%s exceeded width %d with %q", tc.path, tc.width, line)
			}
		}
	}
}

func TestHelpUsesDisplayColumnsAndPreservesParagraphs(t *testing.T) {
	var out strings.Builder
	helpWriter{&out, 10}.prose("", "课程 时间地点\n\nlife-ustc 教室")
	if got, want := out.String(), "课程\n时间地点\n\nlife-ustc\n教室\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRedirectedHelpKeepsPlainColumns(t *testing.T) {
	got := helpResult(t, "catalog", "young-event", "get", "--help")
	if got.Err != nil || strings.Contains(got.Output, "\x1b") {
		t.Fatalf("unexpected output: %+v", got)
	}
	column := -1
	for _, flag := range []struct{ label, description string }{
		{"  --format <string>", `(Output format: table, json Default: "table")`},
		{"  --server <string>", `(Server URL (default: life-ustc.tiankaima.dev, env: LIFE_USTC_SERVER))`},
		{"  --template <string>", `(Render the JSON result with a Go text template)`},
	} {
		line := ""
		for _, candidate := range strings.Split(got.Output, "\n") {
			if strings.HasPrefix(candidate, flag.label+"  ") {
				line = candidate
				break
			}
		}
		start := strings.Index(line, "(")
		if start < 0 || line[start:] != flag.description {
			t.Fatalf("missing plain text flag %q in:\n%s", flag.label, got.Output)
		}
		if column >= 0 && column != start {
			t.Errorf("description for %s starts at column %d, want %d", flag.label, start, column)
		}
		column = start
	}
}

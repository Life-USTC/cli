package output

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Literal displays one line of untrusted text without interpreting it as an
// API timestamp. Keep the original value for JSON and request targets.
type Literal string

func (text Literal) String() string {
	return strings.Map(singleLine, ansi.Strip(string(text)))
}

// ChoiceTable numbers the displayed rows without changing the source records.
// Put the identifying name first so a narrow terminal can use it as a heading.
func ChoiceTable(rows []map[string]any, cols []Column) {
	choiceTableTo(os.Stdout, rows, cols, termWidth())
}

func choiceTableTo(w io.Writer, rows []map[string]any, cols []Column, width int) {
	if len(rows) == 0 || len(cols) == 0 {
		return
	}
	formatted := make([][]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(cols)+1)
		cells[0] = strconv.Itoa(i + 1)
		for j, col := range cols {
			text := FormatCellPlain(Resolve(row, col.Key))
			// Keep color on local annotations such as _done. Titles and
			// filenames from the server cannot introduce extra rows.
			if !strings.HasPrefix(col.Key, "_") {
				text = Literal(text).String()
			}
			cells[j+1] = text
		}
		formatted[i] = cells
	}

	columns := append([]Column{{Header: "#"}}, cols...)
	writeTable(w, columns, formatted, width, func() {
		for _, cells := range formatted {
			printChoice(w, cols, cells, width)
		}
	})
}

func singleLine(r rune) rune {
	if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029' {
		return ' '
	}
	return r
}

func printChoice(w io.Writer, cols []Column, cells []string, width int) {
	prefix := cells[0] + ". "
	indent := strings.Repeat(" ", len(prefix))
	_, _ = fmt.Fprintln(w, prefix+wrapValue(cells[1], len(indent), width))

	// Keep labels with their values and wrap long identifiers intact.
	var line string
	for i, col := range cols[1:] {
		value := cells[i+2]
		if value == "" || ansiRe.ReplaceAllString(value, "") == "-" {
			continue
		}
		field := col.Header + " " + value
		if line != "" && displayWidth(indent+line+" · "+field) <= width {
			line += " · " + field
			continue
		}
		if line != "" {
			_, _ = fmt.Fprintln(w, indent+wrapValue(line, len(indent), width))
		}
		line = field
	}
	if line != "" {
		_, _ = fmt.Fprintln(w, indent+wrapValue(line, len(indent), width))
	}
}

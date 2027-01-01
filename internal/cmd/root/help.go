package root

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	"github.com/Life-USTC/CLI/internal/output"
)

// Cobra looks for subcommands before adding --help to the selected command.
// Register its boolean flag on branches now, so "--help --jq next" cannot
// consume --jq as a flag value and mistake the filter for a subcommand.
func initBranchHelp(cmd *cobra.Command) {
	if !cmd.HasSubCommands() {
		return
	}
	cmd.InitDefaultHelpFlag()
	for _, child := range cmd.Commands() {
		initBranchHelp(child)
	}
}

func configureHelp(root *cobra.Command) {
	// Resolve documentation paths without executing their commands.
	help := findCommand(root, "help")
	help.Run = nil
	help.RunE = runHelp
	help.ValidArgsFunction = completeHelpPath
	help.AddCommand(newHelpSearch(), newHelpTree())
	help.Short = "Show help for a command, with optional JSON or jq output"
	help.Long = "Explore commands, aliases, flags and examples without making a request."
	help.Example = `  life-ustc help search 班车
  life-ustc help tree catalog bus
  life-ustc help catalog bus next
  life-ustc help workspace todo create --json
  life-ustc help catalog bus next --jq '.flags[] | select(.required) | .name'`
}

func formattingTopic() *cobra.Command {
	return &cobra.Command{
		Use: "formatting", Short: "Choose JSON fields, jq filters, and Go templates",
		Long: `Use --json for a full document, or --json=id,name to select fields.
--fields id,name is equivalent. For a list, each object is projected.
Page commands with JSON ITEM FIELDS also accept a selection of fields
from each item. Selecting item fields returns an array of those items.
Use jq to combine fields from the page and its items in one result.
Use 'life-ustc schema <command>' to inspect a supported command's JSON Schema.
Commands that declare fields list them in their help.

--jq runs a built-in jq filter after field selection. Strings print without
quotes. Each result gets its own line. Use --jq where -q means --query.
--template renders the selected JSON fields with a Go text template.
Choose at most one of --jq and --template.
Syntax errors stop the command before it runs. Output errors after a
successful request do not undo a write.`,
		Example: `  life-ustc portal list --json=name,command
  life-ustc help portal activity list --jq '.jsonFields[]'
  life-ustc portal activity list --json items --jq '.items[].name'
  life-ustc workspace todo list --json=id,title,completed
  life-ustc workspace todo list --json=title --template '{{range .}}{{println .title}}{{end}}'
  life-ustc catalog section list --limit 5 --jq '.data[] | {code,jwId}'`,
		Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
}

func writeHelp(w io.Writer, target *cobra.Command) error {
	if output.IsJSON() {
		return output.JSONTo(w, describeCommand(target))
	}
	width := 0
	if file, ok := w.(*os.File); ok {
		width, _, _ = term.GetSize(int(file.Fd()))
	}
	bw := bufio.NewWriter(w)
	helpWriter{bw, width}.render(target)
	return bw.Flush()
}

type helpWriter struct {
	io.Writer
	width int // Zero keeps redirected help in its original plain-text format.
}

func (w helpWriter) render(cmd *cobra.Command) {
	if long := strings.TrimSpace(cmd.Long); long != "" {
		w.prose("", long)
		_, _ = fmt.Fprintln(w)
	} else if short := strings.TrimSpace(cmd.Short); short != "" {
		w.prose("", short)
		_, _ = fmt.Fprintln(w)
	}

	w.title("USAGE")
	w.prose("  ", cmd.UseLine())

	if groups := groupedCommands(cmd); len(groups) > 0 {
		for _, group := range groups {
			_, _ = fmt.Fprintln(w)
			w.title(strings.ToUpper(strings.TrimSuffix(group.title, ":")))
			w.commands(group.commands)
		}
	} else if commands := visibleChildCommands(cmd); len(commands) > 0 {
		_, _ = fmt.Fprintln(w)
		w.title("COMMANDS")
		w.commands(commands)
	}

	if flags := visibleFlags(cmd); len(flags) > 0 {
		_, _ = fmt.Fprintln(w)
		w.title("FLAGS")
		w.flags(flags)
	}

	if persistent := inheritedFlags(cmd); len(persistent) > 0 {
		_, _ = fmt.Fprintln(w)
		w.title("GLOBAL FLAGS")
		w.flags(persistent)
	}

	if fields := jsonFields(cmd); len(fields) != 0 {
		_, _ = fmt.Fprintln(w)
		w.title("JSON FIELDS")
		w.prose("  ", strings.Join(fields, ", "))
	}

	if fields := jsonItemFields(cmd); len(fields) != 0 {
		_, _ = fmt.Fprintln(w)
		w.title("JSON ITEM FIELDS")
		w.prose("  ", cmd.Annotations["jsonItems"]+"[]")
		w.prose("  ", strings.Join(fields, ", "))
	}

	if examples := strings.TrimSpace(cmd.Example); examples != "" {
		_, _ = fmt.Fprintln(w)
		w.title("EXAMPLES")
		// Inserting hard line breaks would change copyable shell commands.
		for _, line := range strings.Split(examples, "\n") {
			line = strings.TrimRight(line, " ")
			if line == "" {
				_, _ = fmt.Fprintln(w)
				continue
			}
			if strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t") {
				_, _ = fmt.Fprintf(w, "%s\n", line)
				continue
			}
			_, _ = fmt.Fprintf(w, "  %s\n", line)
		}
	}

	_, _ = fmt.Fprintln(w)
	w.title("LEARN MORE")
	if cmd.HasAvailableSubCommands() {
		w.prose("  ", fmt.Sprintf("Use `%s <subcommand> --help` for a specific command.", cmd.CommandPath()))
	} else if parent := cmd.Parent(); parent != nil {
		w.prose("  ", fmt.Sprintf("Use `%s --help` to see related commands.", parent.CommandPath()))
	}
}

type commandGroup struct {
	title    string
	commands []*cobra.Command
}

func groupedCommands(cmd *cobra.Command) []commandGroup {
	if len(cmd.Groups()) == 0 {
		return nil
	}

	byID := make(map[string][]*cobra.Command)
	for _, child := range visibleChildCommands(cmd) {
		byID[child.GroupID] = append(byID[child.GroupID], child)
	}

	var groups []commandGroup
	for _, group := range cmd.Groups() {
		commands := byID[group.ID]
		if len(commands) == 0 {
			continue
		}
		groups = append(groups, commandGroup{title: group.Title, commands: commands})
		delete(byID, group.ID)
	}

	if leftovers := byID[""]; len(leftovers) > 0 {
		groups = append(groups, commandGroup{title: "Additional Commands:", commands: leftovers})
		delete(byID, "")
	}

	if len(byID) > 0 {
		keys := make([]string, 0, len(byID))
		for key := range byID {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			groups = append(groups, commandGroup{title: strings.ToUpper(key), commands: byID[key]})
		}
	}

	return groups
}

func visibleChildCommands(cmd *cobra.Command) []*cobra.Command {
	commands := cmd.Commands()
	out := make([]*cobra.Command, 0, len(commands))
	for _, child := range commands {
		if child.Hidden {
			continue
		}
		out = append(out, child)
	}
	return out
}

func (w helpWriter) bold(text string) string {
	if w.width > 0 {
		return color.New(color.Bold).Sprint(text)
	}
	return text
}

func (w helpWriter) title(title string) {
	_, _ = fmt.Fprintln(w, w.bold(title))
}

// Keep whole tokens, including hyphenated command names, on one line whenever
// they fit. A single oversized token can still break at a usage alternative.
func (w helpWriter) prose(prefix, text string) {
	if w.width <= 0 {
		_, _ = fmt.Fprintln(w, prefix+text)
		return
	}
	indent := ansi.StringWidth(prefix)
	limit := w.width - indent
	if limit <= 0 || ansi.StringWidth(text) <= limit {
		_, _ = fmt.Fprintln(w, prefix+text)
		return
	}

	continuation := "\n" + strings.Repeat(" ", indent)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if ansi.StringWidth(line) <= limit {
			continue
		}
		var out strings.Builder
		column := 0
		for _, word := range strings.Fields(line) {
			size := ansi.StringWidth(word)
			if column > 0 && column+1+size > limit {
				out.WriteString(continuation)
				column = 0
			}
			if column > 0 {
				out.WriteByte(' ')
				column++
			}
			if size > limit {
				word = ansi.Wrap(word, limit, "|")
				size = ansi.StringWidth(word[strings.LastIndexByte(word, '\n')+1:])
				word = strings.ReplaceAll(word, "\n", continuation)
			}
			out.WriteString(word)
			column += size
		}
		lines[i] = out.String()
	}
	_, _ = fmt.Fprintln(w, prefix+strings.Join(lines, continuation))
}

type helpRow struct {
	label, description string
}

func (w helpWriter) rows(rows []helpRow) {
	widest, longestWord := 0, 0
	for _, row := range rows {
		widest = max(widest, ansi.StringWidth(row.label))
		if w.width > 0 {
			for _, word := range strings.Fields(row.description) {
				longestWord = max(longestWord, ansi.StringWidth(word))
			}
		}
	}
	// Give the description at least as much space as the label, and enough
	// for a complete token such as a hostname or environment variable.
	stack := w.width > 0 && w.width-widest-4 < max(widest, longestWord)
	for _, row := range rows {
		name := w.bold(row.label)
		if stack {
			w.prose("  ", name)
			w.prose("    ", row.description)
			continue
		}
		pad := strings.Repeat(" ", widest-ansi.StringWidth(row.label)+2)
		w.prose("  "+name+pad, row.description)
	}
}

func (w helpWriter) commands(commands []*cobra.Command) {
	rows := make([]helpRow, len(commands))
	for i, cmd := range commands {
		description := cmd.Short
		if w.width <= 0 {
			description = parenthesize(description)
		}
		rows[i] = helpRow{cmd.Name(), description}
	}
	w.rows(rows)
}

func parenthesize(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		return s
	}
	return "(" + s + ")"
}

func visibleFlags(cmd *cobra.Command) []*pflag.Flag {
	var flags []*pflag.Flag
	cmd.NonInheritedFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden {
			return
		}
		flags = append(flags, flag)
	})
	return flags
}

func inheritedFlags(cmd *cobra.Command) []*pflag.Flag {
	var flags []*pflag.Flag
	cmd.InheritedFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden {
			return
		}
		flags = append(flags, flag)
	})
	return flags
}

func (w helpWriter) flags(flags []*pflag.Flag) {
	rows := make([]helpRow, len(flags))
	for i, flag := range flags {
		description := flag.Usage
		if _, required := flag.Annotations[cobra.BashCompOneRequiredFlag]; required {
			description += " (required)"
		}
		if w.width <= 0 {
			description = parenthesize(description)
		}
		if value := flag.DefValue; value != "" && value != "false" && value != "[]" {
			if w.width > 0 {
				description += fmt.Sprintf(" (default %q)", value)
			} else {
				description = strings.TrimSuffix(description, ")") + fmt.Sprintf(" Default: %q)", value)
			}
		}
		rows[i] = helpRow{formatFlagName(flag), description}
	}
	w.rows(rows)
}

func formatFlagName(flag *pflag.Flag) string {
	var parts []string
	if flag.Shorthand != "" && flag.ShorthandDeprecated == "" {
		parts = append(parts, "-"+flag.Shorthand)
	}
	long := "--" + flag.Name
	if flag.Value.Type() != "bool" {
		long += " <" + flag.Value.Type() + ">"
	}
	parts = append(parts, long)
	return strings.Join(parts, ", ")
}

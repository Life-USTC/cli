package root

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
)

// The quick start uses simple, space-separated arguments. Parse the documented
// invocations with the real command tree, without running login, sync or queries.
func TestReadmeCommands(t *testing.T) {
	readme, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	previous := output.Current
	t.Cleanup(func() { output.Current = previous })
	// Match both standalone command lines and inline Markdown code spans.
	commands := regexp.MustCompile("(?m)(?:^|`)life-ustc ([^`\\n]+)").FindAllStringSubmatch(string(readme), -1)
	if len(commands) == 0 {
		t.Fatal("no quick start commands found")
	}
	for _, match := range commands {
		example := match[1]
		t.Run(example, func(t *testing.T) {
			args := strings.Fields(example)
			if len(args) == 0 {
				t.Fatal("missing command")
			}
			if args[0] == "help" || args[0] == "schema" || example == "--version" {
				if got := helpResult(t, args...); got.Err != nil {
					t.Fatal(got.Err)
				}
				return
			}
			root := NewCmdRoot()
			cmd, flags, err := root.Find(args)
			if err != nil {
				t.Fatal(err)
			}
			if !cmd.Runnable() || cmd.Hidden {
				t.Fatalf("%s is not a visible runnable command", cmd.CommandPath())
			}
			if err := cmd.ParseFlags(flags); err != nil {
				t.Fatal(err)
			}
			values := cmd.Flags().Args()
			if err := cmd.ValidateArgs(values); err != nil {
				t.Fatal(err)
			}
			if err := cmd.ValidateRequiredFlags(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.ValidateFlagGroups(); err != nil {
				t.Fatal(err)
			}
			if err := root.PersistentPreRunE(cmd, values); err != nil {
				t.Fatal(err)
			}
		})
	}
}

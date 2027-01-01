package root

import (
	"os"
	"strings"
	"testing"
)

// Resolve the quick start against the real command tree. Only the help
// examples run, so changes to the README cannot trigger a login or write.
func TestReadmeCommands(t *testing.T) {
	data, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	root := NewCmdRoot()
	checked := 0
	for line := range strings.Lines(string(data)) {
		example, ok := strings.CutPrefix(strings.TrimSpace(line), "life-ustc ")
		if !ok {
			continue
		}
		checked++
		args := strings.Fields(example)
		if example == "--help" || strings.HasPrefix(example, "help ") {
			if got := helpResult(t, args...); got.Err != nil || !strings.Contains(got.Output, "life-ustc ") {
				t.Errorf("%s returned no useful help: %v", example, got.Err)
			}
			continue
		}
		cmd, err := resolveHelpPath(root, args)
		if err != nil || !cmd.Runnable() {
			t.Errorf("unknown quick start command %q: %v", example, err)
		}
	}
	if checked == 0 {
		t.Fatal("no quick start commands found")
	}
}

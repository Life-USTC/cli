package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/spf13/cobra"
)

func TestCommandFlagCompletions(t *testing.T) {
	root := NewCmdRoot()
	for _, tc := range []struct {
		path, flag, prefix string
		want               []string
	}{
		{"workspace todo", "priority", "", []string{"low", "medium", "high"}},
		{"workspace todo list", "priority", "m", []string{"medium"}},
		{"workspace todo create", "priority", "l", []string{"low"}},
		{"workspace todo update", "priority", "h", []string{"high"}},
		{"workspace todo", "sort", "", []string{"created", "due", "priority"}},
		{"workspace todo list", "sort", "d", []string{"due"}},
		{"catalog bus", "day-type", "", []string{"auto", "weekday", "saturday", "sunday", "weekend", "all"}},
		{"catalog bus q", "day-type", "week", []string{"weekday", "weekend"}},
		{"catalog weather", "location-key", "", []string{"ustc-main", "ustc-gaoxin"}},
		{"workspace favorite list", "type", "o", []string{"organizer"}},
		{"community comment list", "target-type", "section", []string{"section", "section-teacher"}},
		{"community comment create", "target-type", "young-", []string{"young-event"}},
		{"community comment create", "visibility", "pub", []string{"public"}},
		{"community comment update", "visibility", "log", []string{"logged_in_only"}},
		{"community comment react", "type", "h", []string{"heart", "hooray"}},
		{"community description get", "target-type", "", []string{"section", "course", "teacher", "homework"}},
		{"community description set", "target-type", "c", []string{"course"}},
		{"api", "method", "P", []string{"POST", "PUT", "PATCH"}},
	} {
		t.Run(tc.path+"/"+tc.flag, func(t *testing.T) {
			cmd := findCommand(root, strings.Fields(tc.path)...)
			if cmd == nil {
				t.Fatal("command is missing")
			}
			complete, ok := cmd.GetFlagCompletionFunc(tc.flag)
			if !ok {
				t.Fatalf("--%s has no completion", tc.flag)
			}
			choices, directive := complete(cmd, nil, tc.prefix)
			if got := cmdutil.CompletionValues(choices); !slices.Equal(got, tc.want) || directive != cobra.ShellCompDirectiveNoFileComp {
				t.Fatalf("--%s candidates = %v with directive %d, want %v", tc.flag, got, directive, tc.want)
			}
		})
	}
}

func TestFileFlagCompletions(t *testing.T) {
	root := NewCmdRoot()
	for _, tc := range []struct{ path, flag string }{
		{"api", "input"},
		{"catalog section calendar", "output"},
		{"workspace upload download", "output"},
	} {
		t.Run(tc.path+"/"+tc.flag, func(t *testing.T) {
			cmd := findCommand(root, strings.Fields(tc.path)...)
			if cmd == nil {
				t.Fatal("command is missing")
			}
			f := cmd.Flag(tc.flag)
			if f == nil {
				t.Fatalf("--%s is missing", tc.flag)
			}
			if _, ok := f.Annotations[cobra.BashCompFilenameExt]; !ok {
				t.Fatalf("--%s has no file completion", tc.flag)
			}
		})
	}
}

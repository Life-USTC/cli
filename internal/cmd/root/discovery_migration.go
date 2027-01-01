package root

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

type commandMigration struct {
	from    string
	targets []string
}

var commandMigrations = []commandMigration{
	{"bus", []string{"catalog bus", "portal bus schedule", "workspace bus-preferences get"}},
	{"bus query", []string{"catalog bus timetable"}},
	{"bus q", []string{"catalog bus timetable"}},
	{"bus preferences", []string{"workspace bus-preferences get"}},
	{"bus prefs", []string{"workspace bus-preferences get"}},
	{"bus set-preferences", []string{"workspace bus-preferences set"}},
	{"auth login", []string{"account login"}},
	{"auth logout", []string{"account logout"}},
	{"auth token", []string{"account token"}},
	{"me", []string{"account profile"}},
	{"todo", []string{"workspace todo"}},
	{"todo done", []string{"workspace todo complete"}},
	{"homework", []string{"workspace homework"}},
	{"homework done", []string{"workspace homework complete"}},
	{"homework create", []string{"community section-homework create"}},
	{"homework new", []string{"community section-homework create"}},
	{"homework update", []string{"community section-homework update"}},
	{"homework delete", []string{"community section-homework delete"}},
	{"homework rm", []string{"community section-homework delete"}},
	{"calendar", []string{"workspace subscription", "workspace calendar"}},
	{"calendar get", []string{"workspace subscription list"}},
	{"calendar query", []string{"workspace subscription preview"}},
	{"calendar import-codes", []string{"workspace subscription import"}},
	{"calendar set", []string{"workspace subscription add", "workspace subscription remove"}},
	{"upload", []string{"workspace upload"}},
	{"upload file", []string{"workspace upload create"}},
	{"course", []string{"catalog course"}},
	{"course view", []string{"catalog course get"}},
	{"section", []string{"catalog section"}},
	{"section view", []string{"catalog section get"}},
	{"teacher", []string{"catalog teacher"}},
	{"teacher view", []string{"catalog teacher get"}},
	{"semester", []string{"catalog semester"}},
	{"schedule", []string{"catalog schedule"}},
	{"schedule list", []string{"catalog schedule"}},
	{"metadata", []string{"catalog metadata"}},
	{"comment", []string{"community comment"}},
	{"description", []string{"community description"}},
	{"school", []string{"workspace school", "portal"}},
	{"school sync", []string{"sync curriculum"}},
}

func migratedCommands(root *cobra.Command, args []string) []string {
	var best commandMigration
	var consumed int
	for _, migration := range commandMigrations {
		source := strings.Fields(migration.from)
		if len(source) > consumed && len(args) >= len(source) && slices.Equal(args[:len(source)], source) {
			best, consumed = migration, len(source)
		}
	}
	targets := make([]string, 0, len(best.targets))
	for _, path := range best.targets {
		target := findCommand(root, strings.Fields(path)...)
		if target == nil || target.Hidden {
			continue
		}
		// Carry over a subcommand only when it exists at the new path.
		// Positional values and flag values never become part of the hint.
		for _, word := range args[consumed:] {
			next := findCommand(target, word)
			if next == nil || next.Hidden {
				break
			}
			target = next
		}
		targets = append(targets, target.CommandPath())
	}
	return targets
}

func migrationHint(targets []string, suffix string) string {
	quoted := make([]string, len(targets))
	for i, target := range targets {
		quoted[i] = "'" + target + suffix + "'"
	}
	return "try " + strings.Join(quoted, " or ")
}

// LegacyCommandHint suggests current paths after a command fails to resolve.
func LegacyCommandHint(cmd *cobra.Command, args []string) string {
	if cmd == nil || cmd.Parent() != nil && cmd.Name() != "auth" {
		return ""
	}
	root := cmd.Root()

	// Skip known global options wherever they precede a command word. Stop
	// before options from the retired command, whose syntax may be different.
	var words []string
	for i := firstCommandIndex(root.PersistentFlags(), args); i >= 0; i = firstCommandIndex(root.PersistentFlags(), args) {
		words = append(words, args[i])
		args = args[i+1:]
	}
	if targets := migratedCommands(root, words); len(targets) != 0 {
		return migrationHint(targets, "")
	}
	return ""
}

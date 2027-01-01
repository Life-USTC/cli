package root

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/output"
)

type aliasDefinition struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
}

func newCmdAlias() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias <command>",
		Short: "Manage shortcuts to Life@USTC commands",
		Long: `Save a shortcut to an existing Life@USTC command. Each word is passed as
an argument to the command. Arguments supplied when invoking the shortcut
follow its saved arguments. Aliases are stored in your local configuration.
Keep credentials and personal data out of saved arguments.`,
	}
	cmd.AddCommand(newCmdAliasSet(), newCmdAliasList(), newCmdAliasDelete())
	return cmd
}

func newCmdAliasSet() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <name> <command> [args...]",
		Short: "Save or replace an alias",
		Long: `Save the destination command and any arguments following the alias name.
Place options for alias set before the name. Options after the name belong
to the destination command.`,
		Example: `  life-ustc alias set buses catalog bus
  life-ustc alias set pending workspace todo list --pending
  life-ustc pending --limit 5 --json`,
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeAliasTarget,
		Annotations:       map[string]string{"jsonFields": "name,command"},
		RunE: func(cmd *cobra.Command, args []string) error {
			name, rest := args[0], args[1:]
			if !config.ValidAliasName(name) {
				return errors.New("use a portable alias name that starts with a lowercase letter and contains at most 48 letters, digits or hyphens")
			}
			if findCommand(cmd.Root(), name) != nil {
				return errors.New("alias name is already a built-in command")
			}
			if rest[0] == "--" {
				rest = rest[1:]
			}
			if _, err := aliasTarget(cmd.Root(), rest); err != nil {
				return err
			}
			if err := config.SaveAlias(name, rest); err != nil {
				return fmt.Errorf("save alias: %w", err)
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), aliasDefinition{Name: name, Command: rest})
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Saved alias %s.\n", name)
			return err
		},
	}
	cmd.Flags().SetInterspersed(false)
	return cmd
}

func newCmdAliasList() *cobra.Command {
	return &cobra.Command{
		Use:         "list",
		Aliases:     []string{"ls"},
		Short:       "List saved aliases",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"jsonFields": "name,command", "jsonArray": "true"},
		RunE: func(cmd *cobra.Command, _ []string) error {
			names, err := config.AliasNames()
			if err != nil {
				return fmt.Errorf("list aliases: %w", err)
			}
			defs := make([]aliasDefinition, 0, len(names))
			rows := make([]map[string]any, 0, len(names))
			for _, name := range names {
				args, err := config.LoadAlias(name)
				if err != nil {
					return fmt.Errorf("read alias %s: %w", name, err)
				}
				if args == nil { // Another process removed this alias.
					continue
				}
				if err := validateAliasArguments(args); err != nil {
					return fmt.Errorf("read alias %s: %w", name, err)
				}
				defs = append(defs, aliasDefinition{Name: name, Command: args})
				rows = append(rows, map[string]any{
					"name": name, "command": "life-ustc " + formatAliasCommand(args),
				})
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), defs)
			}
			output.TableTo(cmd.OutOrStdout(), rows, []output.Column{
				{Header: "Alias", Key: "name"}, {Header: "Command", Key: "command"},
			}, "No aliases saved.")
			return nil
		},
	}
}

func newCmdAliasDelete() *cobra.Command {
	return &cobra.Command{
		Use:               "delete <name>",
		Aliases:           []string{"remove"},
		Short:             "Delete a saved alias",
		Args:              cobra.ExactArgs(1),
		Annotations:       map[string]string{"jsonFields": "name,removed"},
		ValidArgsFunction: completeAliasNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			removed, err := config.DeleteAlias(args[0])
			if err != nil {
				return fmt.Errorf("delete alias: %w", err)
			}
			if !removed {
				return errors.New("alias was not found")
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), map[string]any{"name": args[0], "removed": true})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted alias %s.\n", args[0])
			return err
		},
	}
}

var safeAliasWord = regexp.MustCompile("^[A-Za-z0-9_/.:=@,+-]+$")

func formatAliasCommand(args []string) string {
	words := make([]string, 0, len(args))
	for _, arg := range args {
		if !safeAliasWord.MatchString(arg) {
			arg = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
		}
		words = append(words, arg)
	}
	return strings.Join(words, " ")
}

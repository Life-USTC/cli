package root

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type helpTopic struct {
	Command        string        `json:"command"`
	Usage          string        `json:"usage"`
	Summary        string        `json:"summary"`
	Description    string        `json:"description,omitempty"`
	Aliases        []string      `json:"aliases,omitempty"`
	Examples       string        `json:"examples,omitempty"`
	Commands       []helpCommand `json:"commands"`
	Flags          []helpFlag    `json:"flags"`
	JSONItems      string        `json:"jsonItems,omitempty"`
	JSONItemFields []string      `json:"jsonItemFields,omitempty"`
	JSONFields     []string      `json:"jsonFields,omitempty"`
	Operation      string        `json:"operation,omitempty"`
}

type helpCommand struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Summary string   `json:"summary"`
}

type helpFlag struct {
	Name      string `json:"name"`
	Shorthand string `json:"shorthand,omitempty"`
	Type      string `json:"type"`
	Usage     string `json:"usage"`
	Default   string `json:"default"`
	Required  bool   `json:"required"`
	Inherited bool   `json:"inherited"`
}

// Read declarations only. Runtime flag values can contain credentials, server
// addresses, request bodies and other private input.
func describeCommand(cmd *cobra.Command) helpTopic {
	topic := helpTopic{
		Command: cmd.CommandPath(), Usage: cmd.UseLine(), Summary: cmd.Short,
		Description: strings.TrimSpace(cmd.Long), Aliases: cmd.Aliases,
		Examples: strings.TrimSpace(cmd.Example),
		Commands: []helpCommand{}, Flags: []helpFlag{},
		JSONFields:     jsonFields(cmd),
		JSONItems:      cmd.Annotations["jsonItems"],
		JSONItemFields: jsonItemFields(cmd),
		Operation:      cmd.Annotations["portalOperation"],
	}
	for _, child := range visibleChildCommands(cmd) {
		topic.Commands = append(topic.Commands, helpCommand{child.Name(), child.Aliases, child.Short})
	}
	addFlags := func(flags []*pflag.Flag, inherited bool) {
		for _, f := range flags {
			_, required := f.Annotations[cobra.BashCompOneRequiredFlag]
			flag := helpFlag{
				Name: f.Name, Type: f.Value.Type(), Usage: f.Usage,
				Default: f.DefValue, Required: required, Inherited: inherited,
			}
			if f.ShorthandDeprecated == "" {
				flag.Shorthand = f.Shorthand
			}
			topic.Flags = append(topic.Flags, flag)
		}
	}
	addFlags(visibleFlags(cmd), false)
	addFlags(inheritedFlags(cmd), true)
	return topic
}

func runHelp(cmd *cobra.Command, args []string) error {
	target, err := resolveHelpPath(cmd.Root(), args)
	if err != nil {
		return err
	}
	target.InitDefaultHelpFlag()
	target.InitDefaultVersionFlag()
	return writeHelp(cmd.OutOrStdout(), target)
}

func resolveHelpPath(root *cobra.Command, args []string) (*cobra.Command, error) {
	target := root
	for _, name := range args {
		next := findCommand(target, name)
		if next == nil || next.Hidden {
			if replacements := migratedCommands(root, args); len(replacements) > 0 {
				return nil, fmt.Errorf("the command moved. For help, %s", migrationHint(replacements, " --help"))
			}
			return nil, fmt.Errorf("unknown help topic %q. Run '%s --help' to see available commands", name, target.CommandPath())
		}
		target = next
	}
	return target, nil
}

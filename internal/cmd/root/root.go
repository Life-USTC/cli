package root

import (
	"errors"
	"io"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/account"
	"github.com/Life-USTC/CLI/internal/cmd/apicmd"
	"github.com/Life-USTC/CLI/internal/cmd/catalog"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/community"
	"github.com/Life-USTC/CLI/internal/cmd/configcmd"
	"github.com/Life-USTC/CLI/internal/cmd/workspace"
	"github.com/Life-USTC/CLI/internal/output"
)

var version = "dev"

// Command group IDs
const (
	groupMain     = "main"
	groupPlumbing = "plumbing"
)

func grouped(groupID string, cmd *cobra.Command) *cobra.Command {
	cmd.GroupID = groupID
	return cmd
}

// Execute returns errors from inline help as well as command actions. Cobra
// invokes its help callback before pre-run hooks and discards its result.
func Execute(args []string) (*cobra.Command, error) {
	var helpErr error
	root := newCmdRoot(func(err error) { helpErr = err })
	// PowerShell can display Cobra's diagnostic on each Tab. Its completion
	// script reads the numeric directive on stdout with active help disabled.
	if len(args) > 0 && args[0] == cobra.ShellCompRequestCmd && cobra.GetActiveHelpConfig(root) == "0" {
		root.SetErr(io.Discard)
	}
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		initBranchHelp(root)
	}
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if errors.Is(err, cmdutil.ErrPromptCancelled) {
		output.Warning("Cancelled.")
		return cmd, nil
	}
	if err == nil {
		err = helpErr
	}
	return cmd, err
}

// NewCmdRoot builds the Cobra tree for inspection and shell completion.
// Use Execute to propagate errors from Cobra's help callback to the caller.
func NewCmdRoot() *cobra.Command {
	return newCmdRoot(func(err error) { output.Errorf("%s", err) })
}

func newCmdRoot(onHelpError func(error)) *cobra.Command {
	var (
		server  string
		format  string
		noColor bool
		jq      string
		verbose bool
		jsonOut bool
	)

	cobra.EnableCommandSorting = false

	prepareOutput := func(cmd *cobra.Command) error {
		if noColor {
			color.NoColor = true
		}
		if cmd.Flags().Changed("jq") && strings.TrimSpace(jq) == "" {
			return errors.New("--jq requires a filter, for example --jq '.id'")
		}
		opts := &output.Opts{Format: format, NoColor: noColor, JQ: jq, Verbose: verbose}
		if err := opts.Prepare(); err != nil {
			return err
		}
		if jsonOut {
			opts.Format = "json"
		}
		output.Current = opts
		return nil
	}

	cmd := &cobra.Command{
		Use:   "life-ustc <command> [flags]",
		Short: "Life@USTC in your terminal",
		Long: `Browse public campus information with 'life-ustc catalog'.
Run 'life-ustc account login' to see your schedule, homework and todos.
Use --json or --jq for scripts, including 'life-ustc help <command> --json'.`,
		Example: `  # Check the current semester without signing in
  life-ustc catalog semester current

  # Find the next shuttle between two campuses
  life-ustc catalog bus campuses
  life-ustc catalog bus next --from 1 --to 2

  # Extract section codes or the current semester ID
  life-ustc catalog section list --limit 5 --jq '.data[].code'
  life-ustc api catalog/semesters/current --jq '.id'

  # Sign in and check pending todos
  life-ustc account login
  life-ustc workspace todo --pending

  # Discover required flags without running a command
  life-ustc help catalog bus next --jq '.flags[] | select(.required) | .name'

  # Install completion for your shell
  life-ustc completion install`,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return prepareOutput(cmd)
		},
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       executableVersion(version, debug.ReadBuildInfo),
	}

	cmd.CompletionOptions.DisableDefaultCmd = true
	cmd.SetVersionTemplate("life-ustc version {{.Version}}\n")

	// Global flags
	cmd.PersistentFlags().StringVar(&server, "server", "", "Server URL (default: life-ustc.tiankaima.dev, env: LIFE_USTC_SERVER)")
	cmd.PersistentFlags().StringVar(&format, "format", "table", "Output format: table, json")
	cmd.PersistentFlags().BoolVar(&noColor, "no-color", false, "Disable colored output")
	cmd.PersistentFlags().StringVar(&jq, "jq", "", "Filter JSON output with a jq expression")
	cmd.PersistentFlags().BoolVar(&verbose, "verbose", false, "Show verbose output (API requests, timing)")
	cmd.PersistentFlags().BoolVar(&jsonOut, "json", false, "Output as JSON (shorthand for --format json)")

	// Command groups
	cmd.AddGroup(
		&cobra.Group{ID: groupMain, Title: "Domains:"},
		&cobra.Group{ID: groupPlumbing, Title: "Setup and automation:"},
	)

	cmd.AddCommand(
		grouped(groupMain, catalog.NewCmdCatalog()),
		grouped(groupMain, workspace.NewCmdWorkspace()),
		grouped(groupMain, community.NewCmdCommunity()),
		grouped(groupMain, account.NewCmdAccount()),

		grouped(groupPlumbing, configcmd.NewCmdConfig()),
		grouped(groupPlumbing, newCmdCompletion()),
		grouped(groupPlumbing, apicmd.NewCmdAPI()),
	)

	cmd.InitDefaultHelpCmd()
	registerCompletionMetadata(cmd)
	configureHelp(cmd)
	cmd.SetHelpFunc(func(target *cobra.Command, _ []string) {
		if err := prepareOutput(target); err != nil {
			onHelpError(err)
			return
		}
		if err := writeHelp(target.OutOrStdout(), target); err != nil {
			onHelpError(err)
		}
	})

	return cmd
}

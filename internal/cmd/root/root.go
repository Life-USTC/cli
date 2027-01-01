package root

import (
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/account"
	"github.com/Life-USTC/CLI/internal/cmd/apicmd"
	"github.com/Life-USTC/CLI/internal/cmd/catalog"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/community"
	"github.com/Life-USTC/CLI/internal/cmd/configcmd"
	"github.com/Life-USTC/CLI/internal/cmd/data"
	"github.com/Life-USTC/CLI/internal/cmd/portal"
	"github.com/Life-USTC/CLI/internal/cmd/school"
	"github.com/Life-USTC/CLI/internal/cmd/workspace"
	"github.com/Life-USTC/CLI/internal/output"
)

var version = "dev"

// Command group IDs
const (
	groupMain     = "main"
	groupPlumbing = "plumbing"
	groupTopics   = "topics"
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
	args, err := expandAlias(root, args)
	if err != nil {
		return root, err
	}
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
		server         string
		format         string
		noColor        bool
		jq             string
		formatTemplate string
		noInput        bool
		verbose        bool
		jsonSpec       string
		fieldSpec      string
		jsonArg        string
	)

	cobra.EnableCommandSorting = false

	prepareOutput := func(cmd *cobra.Command) error {
		if noColor {
			color.NoColor = true
		}
		if cmd.Flags().Changed("jq") && strings.TrimSpace(jq) == "" {
			return errors.New("--jq requires a filter, for example --jq '.id'")
		}
		if cmd.Flags().Changed("template") && strings.TrimSpace(formatTemplate) == "" {
			return errors.New("--template requires a Go text template")
		}
		jsonValue := jsonSpec
		if jsonArg != "" {
			jsonValue = jsonArg
		}
		jsonOut, boolErr := strconv.ParseBool(jsonValue)
		var fields []string
		if boolErr != nil && cmd.Flags().Changed("fields") {
			return errors.New("choose either --json=field,field or --fields field,field")
		}
		if boolErr != nil {
			parsed, err := output.ParseFields(jsonValue)
			if err != nil {
				return fmt.Errorf("--json: %w", err)
			}
			fields = parsed
		} else if cmd.Flags().Changed("fields") {
			parsed, err := output.ParseFields(fieldSpec)
			if err != nil {
				return fmt.Errorf("--fields: %w", err)
			}
			fields = parsed
		}
		opts := &output.Opts{Format: format, NoColor: noColor, Fields: fields, JQ: jq, Verbose: verbose,
			Template: formatTemplate, NoInput: noInput}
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
		Long: `Find commands offline with 'life-ustc help search <keyword>' or 'life-ustc help tree'.
Browse public campus information with 'life-ustc catalog'.
Query USTC directly with 'life-ustc portal'. Try 'life-ustc portal list'.
Run 'life-ustc account login' to see your schedule, homework and todos.
Check your installation with 'life-ustc doctor' and access with 'life-ustc auth status --check'.
Use --json, --jq or --template for scripts, including 'life-ustc help <command> --json'.`,
		Example: `  # Discover commands without signing in
  life-ustc help search 班车
  life-ustc help tree workspace

  # Check the current semester without signing in
  life-ustc catalog semester current

  # Find a direct USTC query and inspect its output fields offline
  life-ustc portal list 班车
  life-ustc help portal bus schedule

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
			if err := prepareOutput(cmd); err != nil {
				return err
			}
			if noInput {
				force, _ := cmd.Flags().GetBool("interactive")
				if force || cmd.CommandPath() == "life-ustc account login" {
					return errors.New("this action requires user interaction and cannot run with --no-input")
				}
			}
			fields := output.Current.Fields
			if err := validateJSONFields(cmd, fields); err != nil {
				return err
			}
			if path := cmd.Annotations["jsonItems"]; path != "" {
				top := jsonFields(cmd)
				for _, field := range fields {
					if !slices.Contains(top, field) {
						output.Current.ItemPath = path
						break
					}
				}
			}
			return nil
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
	cmd.PersistentFlags().BoolVar(&noInput, "no-input", false, "Disable interactive prompts and terminal forms")
	cmd.PersistentFlags().StringVar(&formatTemplate, "template", "", "Render the JSON result with a Go text template")
	const jqUsage = "Filter JSON output with a jq expression"
	cmd.PersistentFlags().StringVarP(&jq, "jq", "q", "", jqUsage)
	cmd.PersistentFlags().BoolVar(&verbose, "verbose", false, "Show verbose output (API requests, timing)")
	jsonSpec = "false"
	cmd.PersistentFlags().Var(jsonFlagValue{&jsonSpec}, "json", "Output as JSON (shorthand for --format json)")
	cmd.PersistentFlags().StringVar(&fieldSpec, "fields", "", "Select JSON fields or list item fields, also accepted as --json=field,field")

	// Command groups
	cmd.AddGroup(
		&cobra.Group{ID: groupMain, Title: "Domains:"},
		&cobra.Group{ID: groupPlumbing, Title: "Setup and automation:"},
		&cobra.Group{ID: groupTopics, Title: "Help topics:"},
	)

	cmd.AddCommand(
		grouped(groupMain, catalog.NewCmdCatalog()),
		grouped(groupMain, workspace.NewCmdWorkspace()),
		grouped(groupMain, portal.NewCmdPortal()),
		grouped(groupMain, community.NewCmdCommunity()),
		grouped(groupMain, account.NewCmdAccount()),
		grouped(groupMain, school.NewCmdSync()),

		grouped(groupPlumbing, newCmdDoctor()),
		grouped(groupPlumbing, newCmdAuth()),
		grouped(groupPlumbing, newCmdAlias()),
		grouped(groupPlumbing, newCmdSchema()),
		grouped(groupPlumbing, configcmd.NewCmdConfig()),
		grouped(groupPlumbing, newCmdCompletion()),
		grouped(groupPlumbing, apicmd.NewCmdAPI()),
		grouped(groupPlumbing, data.NewCmdData()),
		grouped(groupTopics, formattingTopic()),
	)

	cmd.InitDefaultHelpCmd()
	configureHelp(cmd)
	registerCompletionMetadata(cmd)
	configureOutputFlags(cmd, &jq, jqUsage, &jsonSpec, &jsonArg)
	registerWeb(cmd)
	registerAliasCompletion(cmd)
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

// jsonFlagValue retains the boolean flag's no-value form and help metadata.
// Explicit values can also be field names, which command validation parses.
type jsonFlagValue struct{ value *string }

func (v jsonFlagValue) String() string   { return *v.value }
func (v jsonFlagValue) Type() string     { return "bool" }
func (v jsonFlagValue) IsBoolFlag() bool { return true }
func (v jsonFlagValue) Set(s string) error {
	*v.value = s
	return nil
}

func configureOutputFlags(root *cobra.Command, jq *string, jqUsage string, jsonSpec, jsonArg *string) {
	var visit func(*cobra.Command)
	visit = func(parent *cobra.Command) {
		for _, cmd := range parent.Commands() {
			// A few existing search commands use -q for --query.
			if cmd.Flags().ShorthandLookup("q") != nil || cmd.PersistentFlags().ShorthandLookup("q") != nil {
				cmd.Flags().StringVar(jq, "jq", "", jqUsage)
			}
			// Commands with no positional arguments can opt in to the
			// gh spelling --json NAME,NAME without consuming a legacy argument.
			if cmd.Annotations["json-fields-argument"] == "true" && cmd.RunE != nil && cmd.Args != nil {
				cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
					if cmd.Flags().Changed("json") && *jsonSpec == "true" && len(args) == 0 {
						return completeJSONFields(cmd, args, word)
					}
					return nil, cobra.ShellCompDirectiveNoFileComp
				}
				validate, run := cmd.Args, cmd.RunE
				fieldsArg := func(args []string) []string {
					if *jsonArg != "" {
						return args[1:]
					}
					return args
				}
				cmd.Args = func(cmd *cobra.Command, args []string) error {
					*jsonArg = ""
					if len(args) == 1 && args[0] != "" && *jsonSpec == "true" &&
						cmd.Flags().Changed("json") && cmd.ArgsLenAtDash() == -1 {
						*jsonArg = args[0]
					}
					return validate(cmd, fieldsArg(args))
				}
				cmd.RunE = func(cmd *cobra.Command, args []string) error {
					return run(cmd, fieldsArg(args))
				}
			}
			visit(cmd)
		}
	}
	visit(root)
}

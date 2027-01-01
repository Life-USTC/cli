package root

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

func newCmdCompletion() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "completion [shell]",
		Short: "Generate or install shell completions",
		Long:  `Generate a completion script or install it into your shell profile.`,
		Example: `  # Print a completion script to stdout
  life-ustc completion -s zsh

  # Install completion for the current shell
  life-ustc completion install

  # Install completion for bash explicitly
  life-ustc completion install -s bash`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shellName, err := resolveShell(cmd, args)
			if err != nil {
				return err
			}
			return writeCompletion(cmd.Root(), shellName, os.Stdout)
		},
		ValidArgsFunction: completeShells,
	}

	cmd.Flags().StringP("shell", "s", "", "Shell type: bash, zsh, fish, powershell")
	_ = cmd.RegisterFlagCompletionFunc("shell", completeShells)
	install := newCmdCompletionInstall()
	// Cobra adds --help lazily to the invoked command. Initialize both so
	// printing and installing the Bash script produce the same flag lists.
	cmd.InitDefaultHelpFlag()
	install.InitDefaultHelpFlag()
	cmd.AddCommand(install)

	return cmd
}

func newCmdCompletionInstall() *cobra.Command {
	var userOnly bool

	cmd := &cobra.Command{
		Use:   "install [shell]",
		Short: "Install shell completions",
		Long: `Install completion for the selected shell.
Bash and Zsh use a standard system completion directory when writable.
Use --user to install only for the current user. Local installs update
.bashrc for Bash, .zshrc for Zsh, or the PowerShell profile.
Fish discovers the script from its completions directory.`,
		Example: `  life-ustc completion install --user
  life-ustc completion install --user -s zsh`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shellName, err := resolveShell(cmd, args)
			if err != nil {
				return err
			}

			install, err := planCompletionInstall(shellName, userOnly)
			if err != nil {
				return err
			}

			var script bytes.Buffer
			if err := writeCompletion(cmd.Root(), shellName, &script); err != nil {
				return err
			}

			target, err := install.write(script.Bytes())
			if err != nil {
				return err
			}

			if shellName == "powershell" {
				shellName = "PowerShell"
			}
			output.Success(fmt.Sprintf("Installed %s completion.", shellName))
			printCompletionPaths(target)
			if shellName == "bash" && target.rcPath != "" {
				output.Hint("run 'source ~/.bashrc' in Bash to load completions")
			} else {
				output.Hint("restart " + shellName + " to load completions")
			}
			return nil
		},
		ValidArgsFunction: completeShells,
	}

	cmd.Flags().BoolVar(&userOnly, "user", false, "Install for the current user only")
	cmd.Flags().StringP("shell", "s", "", "Shell type: bash, zsh, fish, powershell")
	_ = cmd.RegisterFlagCompletionFunc("shell", completeShells)

	return cmd
}

func printCompletionPaths(target completionInstall) {
	if output.IsTTY() {
		// Keep file names copyable, even when the home directory is long.
		if home, err := os.UserHomeDir(); err == nil && runtime.GOOS != "windows" {
			shorten := func(path string) string {
				if rel, ok := strings.CutPrefix(path, home+"/"); ok {
					return "~/" + rel
				}
				return path
			}
			target.scriptPath = shorten(target.scriptPath)
			target.rcPath = shorten(target.rcPath)
		}
		if target.rcPath == "" {
			fmt.Println("  " + target.scriptPath)
			return
		}
	}
	paths := []output.KVPair{{Key: "Script", Value: target.scriptPath}}
	if target.rcPath != "" {
		paths = append(paths, output.KVPair{Key: "Profile", Value: target.rcPath})
	}
	output.KV(paths)
}

func writeCompletion(root *cobra.Command, shell string, w io.Writer) error {
	switch shell {
	case "bash":
		return writeBashCompletion(root, w)
	case "zsh":
		return root.GenZshCompletion(w)
	case "fish":
		return root.GenFishCompletion(w, true)
	case "powershell":
		return root.GenPowerShellCompletionWithDesc(w)
	default:
		return fmt.Errorf("unsupported shell %q (use bash, zsh, fish, or powershell)", shell)
	}
}

func writeBashCompletion(root *cobra.Command, w io.Writer) error {
	var script strings.Builder
	if err := root.GenBashCompletionV2(&script, true); err != nil {
		return err
	}
	// Keep Cobra's result rendering and pass the command line through an
	// argument array. The generated script otherwise reinterprets the words
	// with eval, which changes the meaning of JSON and jq expressions.
	const start = "    local requestComp lastParam lastChar args\n"
	prefix, suffix, foundStart := strings.Cut(script.String(), start)
	directiveDebug := "    __" + root.Name() + "_debug \"The completion directive"
	_, suffix, foundEnd := strings.Cut(suffix, directiveDebug)
	if !foundStart || !foundEnd {
		return fmt.Errorf("cobra Bash completion request template has changed")
	}

	_, err := fmt.Fprint(w, prefix, bashCompletionRequest, directiveDebug, suffix)
	return err
}

const bashCompletionRequest = `    local completionCommand=__complete lastParam lastLine
    local -a args
    if [[ "${LIFE_USTC_BASH_COMP_DESCRIPTIONS:-1}" == 0 ]]; then
        completionCommand=__completeNoDesc
    fi
    args=("${words[@]:1}")
    lastParam=${words[${#words[@]}-1]}
    if [[ -z $cur && -n $lastParam && $lastParam != *= ]]; then
        args+=("")
    fi
    if [[ $cur == -*=* ]]; then
        cur="${cur#*=}"
    fi
    out=$(LIFE_USTC_ACTIVE_HELP=0 "${words[0]}" "$completionCommand" "${args[@]}" 2>/dev/null)
    lastLine=${out##*$'\n'}
    directive=0
    if [[ $lastLine == :* && ${#lastLine} -gt 1 && ${lastLine:1} != *[!0-9]* ]]; then
        directive=${lastLine:1}
        out=${out%"$lastLine"}
    fi
`

func resolveShell(cmd *cobra.Command, args []string) (string, error) {
	if cmd.Flags().Changed("shell") {
		value, err := cmd.Flags().GetString("shell")
		if err != nil {
			return "", err
		}
		shell, err := normalizeShell(value)
		if err != nil {
			return "", err
		}
		if len(args) > 0 {
			if name, err := normalizeShell(args[0]); err != nil || name != shell {
				return "", fmt.Errorf("choose one shell, using either the argument or --shell")
			}
		}
		return shell, nil
	}
	if len(args) > 0 {
		return normalizeShell(args[0])
	}
	shell, ok := detectShell()
	if !ok {
		return "", fmt.Errorf("could not detect your shell; pass --shell")
	}
	return shell, nil
}

func detectShell() (string, bool) {
	if shell := os.Getenv("SHELL"); shell != "" {
		if normalized, err := normalizeShell(filepath.Base(shell)); err == nil {
			return normalized, true
		}
	}
	if runtime.GOOS == "windows" {
		return "powershell", true
	}
	return "", false
}

func normalizeShell(shell string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "":
		return "", fmt.Errorf("choose a shell with --shell bash, zsh, fish, or powershell")
	case "bash":
		return "bash", nil
	case "zsh":
		return "zsh", nil
	case "fish":
		return "fish", nil
	case "powershell", "pwsh", "ps":
		return "powershell", nil
	default:
		return "", fmt.Errorf("unsupported shell %q", shell)
	}
}

func completeShells(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	completions := []string{
		"bash\tGNU Bash",
		"zsh\tZ shell",
		"fish\tFish shell",
		"powershell\tPowerShell",
	}
	return cmdutil.FilterCompletions(completions, toComplete, "Use --shell with bash, zsh, fish, or powershell."), cobra.ShellCompDirectiveNoFileComp
}

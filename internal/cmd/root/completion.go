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
		var buf bytes.Buffer
		if err := root.GenBashCompletion(&buf); err != nil {
			return err
		}
		_, err := io.WriteString(w, patchBashCompletion(buf.String()))
		return err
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

func patchBashCompletion(script string) string {
	return script + bashCompletionDescriptionPatch
}

const bashCompletionDescriptionPatch = `

# life-ustc enhancement: keep completion descriptions and print them in bash.

__life-ustc_request_completion()
{
    local requestComp lastParam lastChar args

    args=("${words[@]:1}")
    requestComp="LIFE_USTC_ACTIVE_HELP=0 ${words[0]} __complete ${args[*]}"

    lastParam=${words[$((${#words[@]}-1))]}
    lastChar=${lastParam:$((${#lastParam}-1)):1}
    if [ -z "${cur}" ] && [ "${lastChar}" != "=" ]; then
        requestComp="${requestComp} \"\""
    fi

    __life_ustc_completion_out=$(eval "${requestComp}" 2>/dev/null)
    __life_ustc_completion_directive=${__life_ustc_completion_out##*:}
    __life_ustc_completion_out=${__life_ustc_completion_out%:*}
    if [ "${__life_ustc_completion_directive}" = "${__life_ustc_completion_out}" ]; then
        __life_ustc_completion_directive=0
    fi
}

__life-ustc_print_completion_descriptions()
{
    if [[ "${LIFE_USTC_BASH_COMP_DESCRIPTIONS:-1}" = "0" ]] || [[ ! -t 2 ]] || [[ "${cur}" = -* ]] || [[ ${#COMPREPLY[@]} -eq 0 ]]; then
        return
    fi

    local out directive line choice desc
    local -a shownChoices shownDescs

    __life-ustc_request_completion
    out=${__life_ustc_completion_out}
    directive=${__life_ustc_completion_directive}
    if [ $((directive & 1)) -ne 0 ]; then
        return
    fi

    while IFS='' read -r line; do
        [ -z "$line" ] && continue
        choice=${line%%$'\t'*}
        desc=""
        if [[ "$line" == *$'\t'* ]]; then
            desc=${line#*$'\t'}
        fi
        [ -z "$desc" ] && continue
        for comp in "${COMPREPLY[@]}"; do
            if [ "$comp" = "$choice" ]; then
                shownChoices+=("$choice")
                shownDescs+=("$desc")
                break
            fi
        done
    done <<< "${out}"

    if [ ${#shownChoices[@]} -eq 0 ]; then
        return
    fi

    local maxWidth=0 i
    for choice in "${shownChoices[@]}"; do
        if [ ${#choice} -gt $maxWidth ]; then
            maxWidth=${#choice}
        fi
    done

    printf '\n' >&2
    for i in "${!shownChoices[@]}"; do
        choice=${shownChoices[$i]}
        desc=${shownDescs[$i]}
        printf '  \033[1m%s\033[0m%*s  \033[2m%s\033[0m\n' "$choice" "$((maxWidth-${#choice}))" "" "$desc" >&2
    done
}

__life-ustc_handle_go_custom_completion()
{
    __life-ustc_debug "${FUNCNAME[0]}: cur is ${cur}, words[*] is ${words[*]}, #words[@] is ${#words[@]}"

    local shellCompDirectiveError=1
    local shellCompDirectiveNoSpace=2
    local shellCompDirectiveNoFileComp=4
    local shellCompDirectiveFilterFileExt=8
    local shellCompDirectiveFilterDirs=16

    local out directive line comp
    local -a completions

    __life-ustc_request_completion
    out=${__life_ustc_completion_out}
    directive=${__life_ustc_completion_directive}

    if [ $((directive & shellCompDirectiveError)) -ne 0 ]; then
        return
    fi

    if [ $((directive & shellCompDirectiveNoSpace)) -ne 0 ] && [[ $(type -t compopt) = "builtin" ]]; then
        compopt -o nospace
    fi
    if [ $((directive & shellCompDirectiveNoFileComp)) -ne 0 ] && [[ $(type -t compopt) = "builtin" ]]; then
        compopt +o default
    fi

    if [ $((directive & shellCompDirectiveFilterFileExt)) -ne 0 ]; then
        local fullFilter filter
        for filter in ${out}; do
            fullFilter+="$filter|"
        done
        _filedir "$fullFilter"
        return
    fi
    if [ $((directive & shellCompDirectiveFilterDirs)) -ne 0 ]; then
        local subdir
        subdir=$(printf "%s" "${out}")
        if [ -n "$subdir" ]; then
            __life-ustc_handle_subdirs_in_dir_flag "$subdir"
        else
            _filedir -d
        fi
        return
    fi

    while IFS='' read -r line; do
        [ -z "$line" ] && continue
        comp=${line%%$'\t'*}
        completions+=("$comp")
    done <<< "${out}"

    COMPREPLY=()
    for comp in "${completions[@]}"; do
        if [[ "$comp" == "$cur"* ]]; then
            COMPREPLY+=("$comp")
        fi
    done

}

if declare -F __life-ustc_handle_reply >/dev/null; then
    eval "$(declare -f __life-ustc_handle_reply | sed '1s/__life-ustc_handle_reply/__life-ustc_handle_reply_original/')"
    __life-ustc_handle_reply()
    {
        __life-ustc_handle_reply_original "$@"
        __life-ustc_print_completion_descriptions
    }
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

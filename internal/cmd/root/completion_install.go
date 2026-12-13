package root

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
)

const (
	completionBlockStart = "# >>> life-ustc completion >>>"
	completionBlockEnd   = "# <<< life-ustc completion <<<"
	installedFooter      = "\n# Installed by life-ustc completion install\n"
)

type completionInstall struct {
	systemPath string
	scriptPath string
	rcPath     string
	rcBlock    string
}

func planCompletionInstall(shell string, userOnly bool) (completionInstall, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return completionInstall{}, err
	}
	var plan completionInstall
	switch shell {
	case "bash":
		if !userOnly {
			plan.systemPath = systemCompletion("life-ustc", "/usr/share/bash-completion/completions")
		}
		data := absoluteEnv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
		plan.scriptPath = filepath.Join(data, "bash-completion", "completions", "life-ustc")
		plan.rcPath = preferredBashRC(home)
		plan.rcBlock = fmt.Sprintf(`if [ -f %[1]s ]; then
  if ! declare -F _init_completion >/dev/null; then
    for __life_ustc_path in /usr/share/bash-completion/bash_completion /etc/bash_completion; do
      if [ -f "$__life_ustc_path" ]; then
        source "$__life_ustc_path"
        break
      fi
    done
    unset __life_ustc_path
  fi
  source %[1]s
fi`, shellLiteral(plan.scriptPath))
	case "zsh":
		if !userOnly {
			plan.systemPath = systemCompletion("_life-ustc", "/usr/local/share/zsh/site-functions", "/usr/share/zsh/site-functions")
		}
		plan.scriptPath = filepath.Join(home, ".zsh", "completions", "_life-ustc")
		plan.rcPath = filepath.Join(absoluteEnv("ZDOTDIR", home), ".zshrc")
		// Adding to fpath alone is too late if the profile already ran compinit.
		plan.rcBlock = fmt.Sprintf(`if [ -f %[1]s ]; then
  if ! (( $+functions[compdef] )); then
    autoload -Uz compinit
    compinit -i
  fi
  source %[1]s
fi`, shellLiteral(plan.scriptPath))
	case "fish":
		plan.scriptPath = filepath.Join(configHome(home), "fish", "completions", "life-ustc.fish")
	case "powershell":
		plan.scriptPath, plan.rcPath = powerShellPaths(home)
		plan.rcBlock = fmt.Sprintf("if (Test-Path -LiteralPath '%[1]s' -PathType Leaf) { . '%[1]s' }", strings.ReplaceAll(plan.scriptPath, "'", "''"))
	default:
		return completionInstall{}, fmt.Errorf("unsupported shell %q", shell)
	}
	return plan, nil
}

func systemCompletion(name string, dirs ...string) string {
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

func absoluteEnv(key, fallback string) string {
	if dir := os.Getenv(key); filepath.IsAbs(dir) {
		return dir
	}
	return fallback
}

func shellLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (plan completionInstall) write(script []byte) (completionInstall, error) {
	if plan.systemPath != "" {
		err := writeCompletionScript(plan.systemPath, script, 0o644)
		if err == nil {
			return completionInstall{scriptPath: plan.systemPath}, nil
		}
		if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EROFS) {
			return completionInstall{}, err
		}
	}

	// Validate an existing profile before touching the script it might load.
	var profile []byte
	if plan.rcPath != "" {
		existing, err := readCompletionFile(plan.rcPath)
		if err != nil {
			return completionInstall{}, err
		}
		prepared, err := plan.updateProfile(string(existing))
		if err != nil {
			return completionInstall{}, fmt.Errorf("cannot update %s: %w", plan.rcPath, err)
		}
		if prepared != string(existing) {
			profile = []byte(prepared)
		}
	}
	if err := os.MkdirAll(filepath.Dir(plan.scriptPath), 0o755); err != nil {
		return completionInstall{}, err
	}
	if err := writeCompletionScript(plan.scriptPath, script, 0o600); err != nil {
		return completionInstall{}, err
	}
	if profile != nil {
		if err := os.MkdirAll(filepath.Dir(plan.rcPath), 0o755); err != nil {
			return completionInstall{}, err
		}
		if _, err := cmdutil.WriteFileAtomic(plan.rcPath, bytes.NewReader(profile), 0o600); err != nil {
			return completionInstall{}, fmt.Errorf("could not update %s: %w", plan.rcPath, err)
		}
	}
	return plan, nil
}

func readCompletionFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file. Run 'life-ustc completion <shell>' for manual setup", path)
	}
	return os.ReadFile(path)
}

func writeCompletionScript(path string, script []byte, mode os.FileMode) error {
	existing, err := readCompletionFile(path)
	if err != nil {
		return err
	}
	// An identical manually generated script needs no change. Only replace
	// different content when a previous install explicitly marked it as ours.
	if bytes.Equal(existing, script) {
		return nil
	}
	installed := append(bytes.Clone(script), installedFooter...)
	if bytes.Equal(existing, installed) {
		return nil
	}
	if existing != nil && !bytes.HasSuffix(existing, []byte(installedFooter)) {
		return fmt.Errorf("existing script at %s is unmanaged. Keep it or move it before installing", path)
	}
	_, err = cmdutil.WriteFileAtomic(path, bytes.NewReader(installed), mode)
	return err
}

// Replace complete marker lines in place, preserving surrounding text and
// line endings. Unpaired or duplicate markers must never consume user content.
func (plan completionInstall) updateProfile(content string) (string, error) {
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return "", fmt.Errorf("expected a UTF-8 profile")
	}
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(content, "\n")
	start, end := -1, -1
	for i, line := range lines {
		switch strings.TrimSuffix(line, "\r") {
		case completionBlockStart:
			if start >= 0 {
				return "", fmt.Errorf("duplicate life-ustc completion blocks")
			}
			start = i
		case completionBlockEnd:
			if start == -1 || end >= 0 {
				return "", fmt.Errorf("unmatched life-ustc completion marker")
			}
			end = i
		default:
			if (start == -1 || end >= 0) && isManualLoader(line, plan.scriptPath) {
				return "", fmt.Errorf("a manual life-ustc completion hook already exists")
			}
		}
	}
	block := strings.ReplaceAll(completionBlockStart+"\n"+plan.rcBlock+"\n"+completionBlockEnd, "\n", newline)
	if start == -1 {
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += newline
		}
		return content + block + newline, nil
	}
	if end == -1 {
		return "", fmt.Errorf("incomplete life-ustc completion block")
	}
	if strings.HasSuffix(lines[end], "\r") {
		block += "\r"
	}
	lines[start] = block
	return strings.Join(append(lines[:start+1], lines[end+1:]...), "\n"), nil
}

func isManualLoader(line, path string) bool {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "#") {
		return false
	}
	if strings.HasPrefix(line, "source ") || strings.HasPrefix(line, ". ") {
		return strings.Contains(line, "life-ustc completion ") ||
			filepath.Base(strings.TrimRight(line, "'\"")) == filepath.Base(path)
	}
	return strings.HasPrefix(line, "life-ustc completion ") ||
		(strings.HasPrefix(line, "eval ") && strings.Contains(line, "life-ustc completion "))
}

func preferredBashRC(home string) string {
	if runtime.GOOS == "darwin" {
		for _, name := range []string{".bash_profile", ".bashrc", ".profile"} {
			path := filepath.Join(home, name)
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
		return filepath.Join(home, ".bash_profile")
	}

	for _, name := range []string{".bashrc", ".bash_profile", ".profile"} {
		path := filepath.Join(home, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return filepath.Join(home, ".bashrc")
}

func configHome(home string) string {
	return absoluteEnv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
}

func powerShellPaths(home string) (string, string) {
	if runtime.GOOS == "windows" {
		documents := filepath.Join(home, "Documents", "PowerShell")
		return filepath.Join(documents, "Completions", "life-ustc.ps1"), filepath.Join(documents, "Microsoft.PowerShell_profile.ps1")
	}
	configDir := filepath.Join(configHome(home), "powershell")
	return filepath.Join(configDir, "Completions", "life-ustc.ps1"), filepath.Join(configDir, "Microsoft.PowerShell_profile.ps1")
}

package root

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBashCompletionPreservesArguments(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("Bash is unavailable")
	}
	t.Setenv("BASH_ENV", "")
	path := filepath.Join(t.TempDir(), "completion script")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writeErr := writeCompletion(NewCmdRoot(), "bash", file)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write Bash completion: %v, %v", writeErr, closeErr)
	}
	const harness = `
source "$1" || exit 2
# Model Bash completion input in a shell without a startup profile.
_init_completion() {
    words=("${COMP_WORDS[@]}")
    cword=$COMP_CWORD
    cur=${words[cword]}
}
compopt() { :; }
life-ustc() {
    printf '<%s>\n' "$@" >&3
    if [[ "$1" == "__completeNoDesc" ]]; then
        printf '%s\n' "alpha" "beta" ":4"
    else
        printf '%s\n' $'alpha\tExample: one' $'beta\tExample: two' ":4"
    fi
}
COLUMNS=120
COMP_TYPE=9
COMP_WORDS=(life-ustc portal api --jq '.items[] | .title' '')
COMP_CWORD=5
exec 3>&2
__start_life-ustc
printf '%s\n' "${COMPREPLY[@]}"
`
	for _, tc := range []struct {
		mode, command, choices string
	}{
		{"1", "__complete", "alpha  (Example: one)\nbeta   (Example: two)\n"},
		{"0", "__completeNoDesc", "alpha\nbeta\n"},
	} {
		cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", harness, "bash-completion", path)
		cmd.Env = append(os.Environ(), "LIFE_USTC_BASH_COMP_DESCRIPTIONS="+tc.mode)
		out, err := cmd.CombinedOutput()
		want := "<" + tc.command + ">\n<portal>\n<api>\n<--jq>\n<.items[] | .title>\n<>\n" + tc.choices
		if err != nil || strings.TrimSpace(string(out)) != strings.TrimSpace(want) {
			t.Fatalf("completion with descriptions=%s got %q (%v), want %q", tc.mode, out, err, want)
		}
	}
}

package root

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func completionHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "Student's $HOME")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "Local Settings"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "Local Data"))
	t.Setenv("ZDOTDIR", filepath.Join(home, "Zsh Files"))
	t.Setenv("LIFE_USTC_CONFIG_DIR", filepath.Join(home, "CLI"))
	return home
}

func TestLocalCompletionInstall(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			home := completionHome(t)
			printed := helpResult(t, "completion", shell)
			if _, err := os.Stat(home); !os.IsNotExist(err) || printed.Err != nil || printed.Output == "" {
				t.Fatalf("printing a script should not need a profile: %v, %v", err, printed.Err)
			}
			plan, err := planCompletionInstall(shell, true)
			if err != nil || plan.systemPath != "" || !strings.HasPrefix(plan.scriptPath, home+string(os.PathSeparator)) {
				t.Fatalf("unexpected installation plan: %+v, %v", plan, err)
			}
			for i := range 2 {
				got := helpResult(t, "completion", "install", "--user", "-s", shell)
				if got.Err != nil || !strings.Contains(got.Output, plan.scriptPath) {
					t.Fatalf("install %d: %+v", i, got)
				}
				script, err := os.ReadFile(plan.scriptPath)
				if err != nil || string(script) != printed.Output+installedFooter {
					t.Fatalf("installed script differs from printed completion: %v", err)
				}
			}
			if shell == "fish" {
				if plan.rcPath != "" || !strings.Contains(plan.scriptPath, "Local Settings") {
					t.Errorf("fish should discover the local script without a startup file: %+v", plan)
				}
				return
			}
			profile, err := os.ReadFile(plan.rcPath)
			if err != nil || bytes.Count(profile, []byte(completionBlockStart)) != 1 {
				t.Fatalf("missing or duplicate profile hook: %q, %v", profile, err)
			}
			quoted := shellLiteral(plan.scriptPath)
			if shell == "powershell" {
				quoted = "'" + strings.ReplaceAll(plan.scriptPath, "'", "''") + "'"
			}
			if !bytes.Contains(profile, []byte(quoted)) {
				t.Errorf("profile does not load the quoted script: %q", profile)
			}
			if shell == "zsh" && !strings.Contains(plan.rcPath, "Zsh Files") ||
				shell == "bash" && !strings.Contains(plan.scriptPath, "Local Data") {
				t.Errorf("custom shell directories ignored: %+v", plan)
			}
		})
	}
}

func TestBashCompletionPreservesLoginProfiles(t *testing.T) {
	for _, name := range []string{".profile", ".bash_profile", ".bash_login"} {
		t.Run(name, func(t *testing.T) {
			home := completionHome(t)
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			const settings = "export LOGIN_CHECK=kept\n"
			login := filepath.Join(home, name)
			if err := os.WriteFile(login, []byte(settings), 0o640); err != nil {
				t.Fatal(err)
			}
			got := helpResult(t, "completion", "install", "--user", "bash")
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			if content, err := os.ReadFile(login); err != nil || string(content) != settings {
				t.Fatalf("changed login settings: %q, %v", content, err)
			}
			rc, err := os.ReadFile(filepath.Join(home, ".bashrc"))
			if err != nil || !bytes.Contains(rc, []byte(completionBlockStart)) {
				t.Fatalf("missing .bashrc hook: %q, %v", rc, err)
			}
		})
	}
}

func TestCompletionProfileUpdatePreservesOtherSettings(t *testing.T) {
	dir := t.TempDir()
	plan := completionInstall{scriptPath: filepath.Join(dir, "script"), rcPath: filepath.Join(dir, "startup"), rcBlock: "first\nsecond"}
	head := "# User settings\r\necho 'life-ustc completion example'\r\n\r\n"
	tail := "\r\n\r\n# User settings below the hook"
	content := head + completionBlockStart + "\r\nold command\r\n" + completionBlockEnd + tail
	if err := os.WriteFile(plan.rcPath, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{"v1", "v2", "v2"} {
		if _, err := plan.write([]byte(script)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(plan.rcPath)
	want := strings.Replace(content, "old command", "first\r\nsecond", 1)
	if err != nil || string(got) != want {
		t.Fatalf("unexpected profile change: %q, %v", got, err)
	}
	if file, err := os.Stat(plan.rcPath); err != nil || runtime.GOOS != "windows" && file.Mode().Perm() != 0o640 {
		t.Fatalf("changed profile mode: %v, %v", file, err)
	}
	if script, err := os.ReadFile(plan.scriptPath); err != nil || string(script) != "v2"+installedFooter {
		t.Fatalf("managed script not updated: %q, %v", script, err)
	}
}

func TestCompletionPreservesUnmanagedFiles(t *testing.T) {
	dir := t.TempDir()
	plan := completionInstall{scriptPath: filepath.Join(dir, "_life-ustc"), rcPath: filepath.Join(dir, ".zshrc"), rcBlock: "source test"}
	block := completionBlockStart + "\n" + completionBlockEnd
	for _, content := range []string{
		completionBlockStart, completionBlockEnd, block + "\n" + block, "\xff\xfe\x00",
		"source ~/.local/_life-ustc", "source <(life-ustc completion zsh)",
	} {
		if err := os.WriteFile(plan.rcPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := plan.write([]byte("new")); err == nil {
			t.Fatalf("accepted unsafe profile: %q", content)
		}
		if file, err := os.ReadFile(plan.rcPath); err != nil || string(file) != content {
			t.Fatalf("overwrote profile: %q, %v", file, err)
		}
		if _, err := os.Stat(plan.scriptPath); !os.IsNotExist(err) {
			t.Fatal("wrote script despite profile conflict")
		}
	}
	plan.rcPath = ""
	if err := os.WriteFile(plan.scriptPath, []byte("manual"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plan.write([]byte("new")); err == nil {
		t.Fatal("accepted manual script")
	}
	if script, err := os.ReadFile(plan.scriptPath); err != nil || string(script) != "manual" {
		t.Fatalf("overwrote manual file: %q, %v", script, err)
	}
}

func TestSystemCompletionDoesNotEditProfile(t *testing.T) {
	dir := t.TempDir()
	plan := completionInstall{systemPath: filepath.Join(dir, "site-functions"), scriptPath: filepath.Join(dir, "script"), rcPath: filepath.Join(dir, "startup")}
	target, err := plan.write([]byte("standard"))
	if err != nil || target.scriptPath != plan.systemPath || target.rcPath != "" {
		t.Fatalf("unexpected target %+v, %v", target, err)
	}
	for _, file := range []string{plan.rcPath, plan.scriptPath} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("wrote local file %s", file)
		}
	}
}

func TestReadOnlySystemCompletionFallsBackToUser(t *testing.T) {
	dir := t.TempDir()
	plan := completionInstall{
		systemPath: filepath.Join(dir, "system"),
		scriptPath: filepath.Join(dir, "local"),
		rcPath:     filepath.Join(dir, "startup"),
		rcBlock:    "source local",
	}
	previous := "system copy" + installedFooter
	if err := os.WriteFile(plan.systemPath, []byte(previous), 0o444); err != nil {
		t.Fatal(err)
	}
	target, err := plan.write([]byte("local copy"))
	if err != nil || target.scriptPath != plan.scriptPath || target.rcPath != plan.rcPath {
		t.Fatalf("expected a local script and profile hook, got %+v, %v", target, err)
	}
	if script, err := os.ReadFile(plan.systemPath); err != nil || string(script) != previous {
		t.Fatalf("changed the system script: %q, %v", script, err)
	}
	if file, err := os.ReadFile(plan.rcPath); err != nil || !bytes.Contains(file, []byte(plan.rcBlock)) {
		t.Fatalf("missing local profile hook: %q, %v", file, err)
	}
}

func TestCompletionProtocolDoesNotPrintDiagnosticsOnTab(t *testing.T) {
	t.Setenv("LIFE_USTC_ACTIVE_HELP", "0")
	stderr, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = stderr
	t.Cleanup(func() {
		os.Stderr = old
		_ = stderr.Close()
	})
	got := helpResult(t, "__complete", "cat")
	if got.Err != nil || !strings.Contains(got.Output, "catalog\t") || !strings.HasSuffix(got.Output, ":4\n") {
		t.Fatalf("missing completion result or directive: %+v", got)
	}
	if info, err := stderr.Stat(); err != nil || info.Size() != 0 {
		t.Fatalf("unexpected shell diagnostics: %v, %v", info, err)
	}
}

func TestCompletionRejectsConflictingAndBlankShellsBeforeInstall(t *testing.T) {
	home := completionHome(t)
	t.Setenv("SHELL", "/bin/bash")
	for _, args := range [][]string{{"--shell="}, {"--shell", "zsh", "fish"}} {
		got := helpResult(t, append([]string{"completion", "install", "--user"}, args...)...)
		if got.Err == nil || got.Output != "" {
			t.Fatalf("unexpected result: %+v", got)
		}
		if _, err := os.Stat(home); !os.IsNotExist(err) {
			t.Fatal("wrote files for invalid shell")
		}
	}
}

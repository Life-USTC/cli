//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// Start a fresh process to include package initialization. The terminal never
// replies, so a color or cursor probe would delay even a local command.
func TestVersionDoesNotQueryTerminal(t *testing.T) {
	if os.Getenv("LIFE_USTC_VERSION_TEST") == "1" {
		os.Args = []string{"life-ustc", "--version"}
		main()
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVersionDoesNotQueryTerminal$")
	cmd.Env = []string{"LIFE_USTC_VERSION_TEST=1", "TERM=xterm-256color", "HOME=" + dir, "TMPDIR=" + dir}
	terminal, err := pty.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := terminal.Close(); err != nil {
			t.Errorf("closing pseudo-terminal: %v", err)
		}
	})

	out, readErr := io.ReadAll(terminal)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("version failed: %v, output %q", err, out)
	}
	// Linux reports EIO when the last process closes the terminal's slave side.
	if readErr != nil && !errors.Is(readErr, syscall.EIO) {
		t.Fatal(readErr)
	}
	if !bytes.Contains(out, []byte("life-ustc version ")) {
		t.Fatalf("missing version in %q", out)
	}
	if bytes.Contains(out, []byte("\x1b]11;?")) || bytes.Contains(out, []byte("\x1b[6n")) {
		t.Fatalf("unexpected terminal query at startup: %q", out)
	}
}

package portal

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLISeparateProcesses(t *testing.T) {
	if os.Getenv("PORTAL_TEST_CHILD") == "isolated" {
		session := authSession{store: systemStore{}, transport: fixtureTransport{}}
		args := os.Getenv("PORTAL_TEST_ARGS")
		var err error
		if args == "call my.todos" {
			err = callTodosTest(t.Context(), session, "", os.Stdout)
		} else {
			err = runAuthTest(t.Context(), session, os.Stdin, os.Stdout, strings.Fields(args)...)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, err := linuxCredentialCommand(t.Context(), "encrypt", []byte(fixtureGrant)); err != nil {
		t.Skipf("user-scoped systemd credentials unavailable: %v", err)
	}
	config := t.TempDir()
	for _, step := range []struct{ args, input, want string }{
		{"login --stdin", fixtureGrant, savedStatus},
		{"status", "", savedStatus},
		{"call my.todos", "", `{"count":7}`},
		{"logout", "", `{"saved":false}`},
		{"status", "", `{"saved":false}`},
	} {
		// Each child starts without any school environment, browser, or prior
		// session. Only the isolated on-disk storage is shared.
		p := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCLISeparateProcesses$")
		p.Env = []string{"XDG_CONFIG_HOME=" + config, "PORTAL_TEST_CHILD=isolated",
			"PORTAL_TEST_ARGS=" + step.args, "GORACE=atexit_sleep_ms=0"}
		p.Stdin = strings.NewReader(step.input)
		out, err := p.CombinedOutput()
		var payload json.RawMessage
		decodeErr := json.NewDecoder(bytes.NewReader(out)).Decode(&payload)
		if err != nil || decodeErr != nil || compactPortalJSON(payload) != step.want || bytes.Contains(out, []byte("only-for-fixtures")) {
			t.Fatalf("%s: unexpected process result (%v)", step.args, err)
		}
	}
}

func TestLinuxCredentialStore(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	store := systemStore{}
	ctx := t.Context()
	if _, err := store.Load(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty store: %v", err)
	}
	if err := store.Delete(ctx); err != nil {
		t.Fatalf("delete from empty store: %v", err)
	}

	// Only the round-trip portion depends on the host's systemd installation.
	fixture := []byte("{\"token\":\"synthetic-local-test\",\"identity\":\"graduate\"}\n")
	if _, err := linuxCredentialCommand(ctx, "encrypt", fixture); err != nil {
		t.Skipf("user-scoped systemd credentials unavailable: %v", err)
	}
	if err := store.Save(ctx, fixture); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(config, linuxStoreName)
	file := filepath.Join(dir, linuxStoreFile)
	for path, want := range map[string]os.FileMode{dir: 0700, file: 0600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s permissions = %o, want %o", info.Name(), info.Mode().Perm(), want)
		}
	}
	atRest, err := os.ReadFile(file)
	if err != nil || bytes.Contains(atRest, []byte("synthetic-local-test")) {
		t.Fatal("expected encrypted data at rest")
	}
	loaded, err := (systemStore{}).Load(ctx)
	if err != nil || !bytes.Equal(loaded, fixture) {
		t.Fatalf("load saved credential: valid=%t, err=%v", bytes.Equal(loaded, fixture), err)
	}

	if err := store.Save(ctx, nil); !errors.Is(err, errLinuxStoreData) {
		t.Fatalf("invalid replacement: %v", err)
	}
	afterFailure, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(atRest, afterFailure) {
		t.Fatal("failed save changed the previous credential")
	}
	replacement := []byte("{\"token\":\"synthetic-replacement\",\"identity\":\"graduate\"}")
	if err := store.Save(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.Load(ctx)
	if err != nil || !bytes.Equal(loaded, replacement) {
		t.Fatalf("load replaced credential: valid=%t, err=%v", bytes.Equal(loaded, replacement), err)
	}
	if err := store.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load deleted credential: %v", err)
	}
}

func TestLinuxStoreRejectsUntrustedPaths(t *testing.T) {
	for _, name := range []string{"directory link", "shared directory", "file link", "hard link", "shared file", "nonregular file"} {
		t.Run(name, func(t *testing.T) {
			config := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", config)
			dir := filepath.Join(config, linuxStoreName)
			targetDir := dir
			if name == "directory link" {
				targetDir = t.TempDir()
				if err := os.Symlink(targetDir, dir); err != nil {
					t.Fatal(err)
				}
			} else {
				mode := os.FileMode(0700)
				if name == "shared directory" {
					mode = 0755
				}
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(dir, mode); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(targetDir, linuxStoreFile)
			target := filepath.Join(config, "target")
			switch name {
			case "file link", "hard link":
				if err := os.WriteFile(target, []byte("synthetic"), 0600); err != nil {
					t.Fatal(err)
				}
				link := os.Link
				if name == "file link" {
					link = os.Symlink
				}
				if err := link(target, file); err != nil {
					t.Fatal(err)
				}
			case "nonregular file":
				if err := os.Mkdir(file, 0700); err != nil {
					t.Fatal(err)
				}
			default:
				mode := os.FileMode(0600)
				if name == "shared file" {
					mode = 0644
				}
				if err := os.WriteFile(file, []byte("synthetic"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(file, mode); err != nil {
					t.Fatal(err)
				}
			}
			ctx := t.Context()
			store := systemStore{}
			if _, err := store.Load(ctx); err == nil || errors.Is(err, os.ErrNotExist) || errors.Is(err, errLinuxStoreTool) {
				t.Fatalf("expected path rejection, got %v", err)
			}
			if err := store.Delete(ctx); err == nil {
				t.Fatal("delete accepted untrusted path")
			}
			if _, err := os.Lstat(file); err != nil {
				t.Fatalf("rejected delete changed the file: %v", err)
			}
		})
	}
}

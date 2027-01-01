//go:build unix

package portal

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestReadSessionRejectsNamedPipeWithoutWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := readSession(path)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errSessionFile) {
			t.Fatalf("readSession returned %v", err)
		}
	case <-time.After(time.Second):
		// Release a blocking open so the test can fail without leaking it.
		if writer, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0); err == nil {
			_ = writer.Close()
		}
		t.Fatal("readSession waited for a writer")
	}
}

func TestReadSessionRequiresARegularPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, []byte(`{"i.ustc.edu.cn":{"key":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	jar, err := readSession(path)
	if err != nil {
		t.Fatal(err)
	}
	got := jar.Cookies(&url.URL{Scheme: "https", Host: "i.ustc.edu.cn", Path: "/"})
	if len(got) != 1 || got[0].Value != "fixture" {
		t.Fatal("could not load the private session file")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readSession(path); !errors.Is(err, errSessionFile) {
		t.Fatalf("readSession accepted shared permissions: %v", err)
	}
}

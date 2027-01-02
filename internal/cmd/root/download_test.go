package root

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

const testCalendar = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n"

func downloadTarget(kind string) (path []string, id string) {
	if kind == "file" {
		return []string{"workspace", "upload", "download"}, "doc"
	}
	return []string{"catalog", "section", "calendar"}, "42"
}

func downloadCommand(t *testing.T, server, kind string, flags ...string) specification.Observation {
	t.Helper()
	command, id := downloadTarget(kind)
	args := append(command, id, "--server", server)
	return specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, flags...)})
}

func TestFailedDownloadsPreserveExistingFilesAndStdout(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct {
		name, kind string
		status     int
		body       string
		truncated  bool
		want       string
	}{
		{"missing calendar", "calendar", 404, "private-message", false, "404"},
		{"login page", "calendar", 200, "<html>sign in</html>", false, "iCalendar"},
		{"partial response", "calendar", 206, testCalendar, false, "206"},
		{"incomplete calendar", "calendar", 200, "BEGIN:VCALENDAR\nVERSION:2.0\n", false, "iCalendar"},
		{"incomplete transport", "calendar", 200, testCalendar, true, "EOF"},
		{"missing upload", "file", 403, "private-message", false, "403"},
		{"short upload", "file", 200, "binary", true, "EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "existing")
			if err := os.WriteFile(dest, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.truncated {
					w.Header().Set("Content-Length", fmt.Sprint(len(tc.body)+10))
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			for _, flags := range [][]string{nil, {"--output", dest}} {
				got := downloadCommand(t, server.URL, tc.kind, flags...)
				if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || strings.Contains(got.Err.Error(), "private-message") || got.Output != "" {
					t.Errorf("flags=%q got %+v", flags, got)
				}
				data, err := os.ReadFile(dest)
				if err != nil || string(data) != "keep" {
					t.Fatalf("destination changed: data=%q err=%v", data, err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					t.Fatalf("temporary file left behind: %+v %v", entries, err)
				}
			}
		})
	}
}

func TestDownloadsKeepBytesAndReportSavedFile(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct{ kind, path, body string }{
		{"calendar", "/api/catalog/sections/42/calendar.ics", testCalendar},
		{"file", "/api/workspace/uploads/doc/download", "\x00\xff\x01payload\n"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.path || r.Method != http.MethodGet {
					t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
				}
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := downloadCommand(t, server.URL, tc.kind)
			if got.Err != nil || got.Output != tc.body {
				t.Fatalf("stdout result = %+v", got)
			}

			dir := t.TempDir()
			path := filepath.Join(dir, "copy")
			got = downloadCommand(t, server.URL, tc.kind, "-o", path, "--json")
			var meta struct {
				Path  string
				Bytes int
			}
			if got.Err != nil || json.Unmarshal([]byte(got.Output), &meta) != nil || meta.Path != path || meta.Bytes != len(tc.body) {
				t.Fatalf("metadata = %+v", got)
			}
			command, _ := downloadTarget(tc.kind)
			validateCommandOutput(t, command, got.Output)
			info, err := os.Stat(path)
			if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
				t.Fatalf("expected private new file: %v %v", info, err)
			}
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}
			got = downloadCommand(t, server.URL, tc.kind, "-o", path, "--jq", ".path")
			if got.Err != nil || got.Output != path+"\n" {
				t.Fatalf("jq result = %+v", got)
			}
			info, err = os.Stat(path)
			if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o640) {
				t.Fatalf("mode changed: %v %v", info, err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != tc.body {
				t.Fatalf("data=%q err=%v", data, err)
			}
			got = downloadCommand(t, server.URL, tc.kind, "-o", path, "--jq", "error")
			if got.Err == nil || !strings.Contains(got.Err.Error(), "saved "+path) {
				t.Fatalf("jq failure hid a completed download: %+v", got)
			}
			if runtime.GOOS == "windows" {
				return // POSIX file modes and unprivileged symlinks are not portable.
			}
			if err := os.Chmod(path, 0o400); err != nil {
				t.Fatal(err)
			}
			got = downloadCommand(t, server.URL, tc.kind, "-o", path)
			if got.Err == nil || !strings.Contains(got.Err.Error(), "read-only") || got.Output != "" {
				t.Fatalf("expected a read-only destination error, got %+v", got)
			}
			link := filepath.Join(dir, "link")
			if err := os.Symlink(path, link); err != nil {
				t.Fatal(err)
			}
			got = downloadCommand(t, server.URL, tc.kind, "-o", link)
			if got.Err == nil || got.Output != "" {
				t.Fatalf("expected symlink refusal, got %+v", got)
			}
			if _, err := os.Readlink(link); err != nil {
				t.Fatalf("destination link changed: %v", err)
			}
		})
	}
}

func TestInvalidDownloadOptionsStayLocal(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	for _, kind := range []string{"file", "calendar"} {
		for _, args := range [][]string{{"--json"}, {"--jq", ".path"}, {"-o", " "}} {
			got := downloadCommand(t, server.URL, kind, args...)
			if got.Err == nil || !strings.Contains(got.Err.Error(), "--output") || got.Output != "" {
				t.Errorf("%s %q result=%+v", kind, args, got)
			}
		}
	}
	if calls.Load() != 0 {
		t.Errorf("invalid options made %d requests", calls.Load())
	}
}

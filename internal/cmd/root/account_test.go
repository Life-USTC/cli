package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
)

func runAccount(t *testing.T, args ...string) specification.Observation {
	t.Helper()
	return specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append([]string{"account"}, args...)})
}

func TestAccountRejectsAmbiguousTargets(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const selected = "https://localhost"
	t.Setenv("LIFE_USTC_SERVER", selected)
	saveTestCredentials(t, selected)
	for _, action := range []string{"login", "logout", "session", "token"} {
		for _, args := range [][]string{
			{action, "https://other.invalid"},
			{action, "--server", ""},
			{action, "--server", "other.invalid"},
			{action, "--server", "https://private-value@localhost"},
			{action, "--server", "https://localhost?key=private-value"},
		} {
			got := runAccount(t, args...)
			if got.Err == nil || got.Output != "" || !strings.Contains(got.Err.Error(), "--server") || strings.Contains(got.Err.Error(), "private-value") {
				t.Fatalf("%s must reject the target without printing it: %+v", action, got)
			}
		}
	}
	if cred, err := config.LoadCredentials(selected); err != nil || cred == nil {
		t.Fatal("invalid target changed the default login")
	}
}

func TestLogoutOnlyRemovesSelectedLogin(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const selected, other = "https://selected.invalid", "https://other.invalid:8443"
	t.Setenv("LIFE_USTC_SERVER", selected)
	saveTestCredentials(t, selected)
	saveTestCredentials(t, other)

	got := runAccount(t, "logout", "--server", other, "--json")
	var result map[string]any
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &result) != nil || len(result) != 2 || result["server"] != other || result["removed"] != true {
		t.Fatalf("unexpected logout metadata: %+v", got)
	}
	got = runAccount(t, "logout", "--server", other, "--jq", ".removed")
	if got.Err != nil || got.Output != "false\n" {
		t.Fatalf("repeated logout: %+v", got)
	}
	got = runAccount(t, "session", "--jq", ".authenticated")
	if got.Err != nil || got.Output != "true\n" {
		t.Fatalf("default login lost: %+v", got)
	}
	got = runAccount(t, "token", "--jq", ".scope")
	if got.Err != nil || got.Output != "null\n" {
		t.Fatal("a filter that omits the access token must not print it")
	}
}

func TestAccountStopsWhenDefaultIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	t.Setenv("LIFE_USTC_SERVER", "")
	saveTestCredentials(t, config.DefaultServer)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := runAccount(t, "logout")
	if got.Err == nil || !strings.Contains(got.Err.Error(), "--server") || got.Output != "" {
		t.Fatalf("unreadable default: %+v", got)
	}
	got = runAccount(t, "logout", "--server", config.DefaultServer, "--jq", ".removed")
	if got.Err != nil || got.Output != "true\n" {
		t.Fatalf("explicit logout: %+v", got)
	}
}

func TestExplicitEmptyServerDoesNotWriteToDefault(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	t.Setenv("LIFE_USTC_SERVER", server.URL)
	saveTestCredentials(t, server.URL)
	got := specification.Execute(t, NewCmdRoot(), specification.Input{
		Arguments: []string{"workspace", "todo", "create", "--title", "fixture", "--server", ""},
	})
	if got.Err == nil || got.Output != "" || calls.Load() != 0 {
		t.Fatalf("empty --server must stop before the request: %+v, calls=%d", got, calls.Load())
	}
}

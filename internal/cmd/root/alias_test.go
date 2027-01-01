package root

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/config"
)

func TestAliasLifecycleAndForwarding(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	if got := helpResult(t, "alias", "list", "--json"); got.Err != nil || strings.TrimSpace(got.Output) != "[]" {
		t.Fatalf("empty aliases: %#v", got)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading aliases created config: %v", err)
	}

	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/catalog/semesters/current" || r.URL.Query().Get("search") != "分组 test" {
			t.Errorf("alias forwarded unexpected request: %s %s", r.Method, r.URL)
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"demo"}`))
	}))
	t.Cleanup(server.Close)
	alias := []string{"api", "catalog/semesters/current", "-X", "GET", "-f", "search=分组 test"}
	args := append([]string{"alias", "set", "--json", "semester-current"}, alias...)
	got := helpResult(t, args...)
	var receipt aliasDefinition
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &receipt) != nil ||
		receipt.Name != "semester-current" || !reflect.DeepEqual(receipt.Command, alias) {
		t.Fatalf("set alias: %#v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "aliases", "semester-current.json"))
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("alias file is not private: %v %v", info, err)
	}
	if got := helpResult(t, "alias", "list", "--jq", ".[].name"); got.Err != nil || got.Output != "semester-current\n" {
		t.Fatalf("list alias: %#v", got)
	}
	for _, args := range [][]string{
		{"--server", server.URL, "semester-current", "--jq", ".id"},
		{"semester-current", "--server=" + server.URL, "--jq", ".id"},
	} {
		if got := helpResult(t, args...); got.Err != nil || got.Output != "demo\n" {
			t.Fatalf("invoke alias: %#v", got)
		}
	}
	if got := helpResult(t, "alias", "delete", "semester-current", "--jq", ".removed"); got.Err != nil || got.Output != "true\n" {
		t.Fatalf("delete alias: %#v", got)
	}
	if got := helpResult(t, "semester-current"); got.Err == nil || hits.Load() != 2 {
		t.Fatalf("deleted alias was invoked: %#v, hits=%d", got, hits.Load())
	}
}

func TestAliasHelpAndCompletion(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	if got := helpResult(t, "alias", "set", "quick-bus", "catalog", "bus"); got.Err != nil {
		t.Fatalf("set alias: %v", got.Err)
	}
	for _, args := range [][]string{
		{"help", "quick-bus", "next", "--jq", ".command"},
		{"quick-bus", "next", "--help", "--jq", ".command"},
	} {
		if got := helpResult(t, args...); got.Err != nil || got.Output != "life-ustc catalog bus next\n" {
			t.Fatalf("alias help %q: %#v", args, got)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"__complete", "quick-"}, "quick-bus"},
		{[]string{"__complete", "quick-bus", "n"}, "next"},
		{[]string{"__completeNoDesc", "quick-bus", "n"}, "next"},
		{[]string{"__complete", "help", "quick-"}, "quick-bus"},
		{[]string{"__complete", "alias", "delete", "quick-"}, "quick-bus"},
		{[]string{"__complete", "alias", "set", "custom", "catalog", "b"}, "bus"},
	} {
		if got := helpResult(t, tc.args...); got.Err != nil || !strings.Contains(got.Output, tc.want) {
			t.Errorf("alias completion %q wants %q: %#v", tc.args, tc.want, got)
		}
	}
}

func TestAliasCannotConsumeFollowingHelpFlag(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, args := range [][]string{
		{"workspace", "todo", "create", "--title"},
		{"workspace", "todo", "create", "--title", "example", "--"},
		{"api", "catalog/bus", "-X"},
	} {
		got := helpResult(t, append([]string{"alias", "set", "unsafe"}, args...)...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "complete options") {
			t.Fatalf("accepted an incomplete alias: %#v", got)
		}
		if err := config.SaveAlias("unsafe", args); err != nil {
			t.Fatal(err)
		}
		if got = helpResult(t, "unsafe", "--help"); got.Err == nil || !strings.Contains(got.Err.Error(), "complete options") {
			t.Fatalf("did not reject an invalid stored alias: %#v", got)
		}
	}
}

func TestAliasCannotOverrideOptionsBeforeItsName(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	t.Setenv("USTC_PORTAL_SESSION_FILE", "unused-fixture")
	if got := helpResult(t, "alias", "set", "on-server", "doctor", "--server", "https://saved.example"); got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, args := range [][]string{
		{"--server", "https://requested.example", "on-server"},
		{"--server=https://requested.example", "on-server"},
	} {
		got := helpResult(t, args...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), "--server") || got.Output != "" {
			t.Fatalf("expected the server conflict to stop the alias: %#v", got)
		}
	}
	got := helpResult(t, "on-server", "--server", "https://requested.example", "--jq", ".platform.server")
	if got.Err != nil || got.Output != "https://requested.example\n" {
		t.Fatalf("the option after the alias must win: %#v", got)
	}

	if got := helpResult(t, "alias", "set", "sign-out", "account", "logout", "--help=false", "--no-input=false"); got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, flag := range []string{"--help", "--help=true", "-h", "--no-input"} {
		got := helpResult(t, flag, "sign-out")
		if got.Err == nil || !strings.Contains(got.Err.Error(), "already includes") || got.Output != "" {
			t.Fatalf("expected %s to prevent the saved command from running: %#v", flag, got)
		}
	}
	got = helpResult(t, "sign-out", "--help", "--jq", ".command")
	if got.Err != nil || got.Output != "life-ustc account logout\n" {
		t.Fatalf("help after the alias must win: %#v", got)
	}
}

func TestAliasRejectsBuiltinsRecursionAndSensitiveArguments(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	if got := helpResult(t, "alias", "set", "buses", "catalog", "bus"); got.Err != nil {
		t.Fatal(got.Err)
	}
	for _, args := range [][]string{
		{"catalog", "catalog", "bus"},
		{"../buses", "catalog", "bus"},
		{"other-buses", "buses"},
		{"other-buses", "alias", "list"},
		{"other-buses", "!sh", "-c", "echo alias-marker"},
		{"other-buses", "workspace", "school", "curriculum", "--password", "alias-marker"},
		{"other-buses", "workspace", "school", "curriculum", "--totp=alias-marker"},
		{"other-buses", "api", "account/profile", "-HAuthorization: Bearer alias-marker"},
		{"other-buses", "api", "account/profile", "-iHAuthorization: Bearer alias-marker"},
		{"other-buses", "api", "account/profile", "-Fclient_secret=alias-marker"},
		{"other-buses", "api", "account/profile", "--field=client_secret=alias-marker"},
		{"other-buses", "api", "account/profile", "--raw-field", "access_token=alias-marker"},
		{"other-buses", "api", "oauth/callback?code=alias-marker"},
		{"other-buses", "api", "oauth/callback#access_token=alias-marker"},
		{"other-buses", "account", "login", "--server", "https://a:alias-marker@example.test"},
	} {
		got := helpResult(t, append([]string{"alias", "set"}, args...)...)
		if got.Err == nil || strings.Contains(got.Output, "alias-marker") || strings.Contains(got.Err.Error(), "alias-marker") {
			t.Errorf("unsafe alias accepted or exposed by diagnostics: %#v", got)
		}
	}
	if names, err := config.AliasNames(); err != nil || !reflect.DeepEqual(names, []string{"buses"}) {
		t.Fatalf("unexpected alias files: %v %v", names, err)
	}
	// User-managed on-disk definitions must still go through validation.
	if err := config.SaveAlias("another", []string{"buses"}); err != nil {
		t.Fatal(err)
	}
	if got := helpResult(t, "another", "--help"); got.Err == nil {
		t.Fatalf("invalid stored alias executed: %#v", got)
	}
	if err := config.SaveAlias("catalog", []string{"not-a-command"}); err != nil {
		t.Fatal(err)
	}
	if got := helpResult(t, "catalog", "bus", "--help"); got.Err != nil || !strings.Contains(got.Output, "life-ustc catalog bus") {
		t.Fatalf("stored name replaced a built-in: %#v", got)
	}
}

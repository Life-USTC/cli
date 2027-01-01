package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestAuthStatusReportsMissingProfileGrant(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	t.Setenv("USTC_PORTAL_SESSION_FILE", "unused-fixture")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/account/profile" {
			t.Error("unexpected attempt to renew a missing grant")
		}
		http.Error(w, "provider-detail", http.StatusUnauthorized)
	}))
	defer srv.Close()
	t.Setenv("LIFE_USTC_SERVER", srv.URL)
	if err := config.SaveCredentials(srv.URL, &config.Credential{
		AccessToken: "synthetic", ExpiresAt: float64(time.Now().Add(time.Hour).Unix()), Scope: "email",
	}); err != nil {
		t.Fatal(err)
	}
	got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: []string{"auth", "status", "--check", "--json"}})
	var report authorizationStatus
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &report) != nil ||
		report.Platform.Check != "permission_denied" || !strings.Contains(report.Platform.Hint, "account.profile:read") ||
		strings.Contains(got.Output, "provider-detail") {
		t.Fatalf("expected a safe missing permission diagnosis, got %s (%v)", got.Output, got.Err)
	}
}

func TestAuthStatusOnlyChecksOnlineWhenRequested(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	t.Setenv("USTC_PORTAL_TOKEN", "")
	t.Setenv("USTC_IDENTITY", "private-invalid-identity")
	t.Setenv("USTC_PORTAL_SESSION_FILE", "")
	var requests atomic.Int32
	testServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server/api/auth":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token_endpoint":   "http://" + r.Host + "/token",
				"scopes_supported": []string{"workspace.saved-item:write"},
			})
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"private-updated-access","refresh_token":"private-updated-refresh","expires_in":3600,"token_type":"Bearer","scope":"account.profile:read offline_access"}`))
		case "/api/account/profile":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer private-updated-access" {
				t.Error("profile check did not use the renewed access token")
			}
			_, _ = w.Write([]byte(`{"id":"private-account-id","name":"private-name"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(testServer.Close)
	t.Setenv("LIFE_USTC_SERVER", testServer.URL)
	if err := config.SaveCredentials(testServer.URL, &config.Credential{
		ClientID: "private-client-id", AccessToken: "private-access", RefreshToken: "private-refresh",
		ExpiresAt: 1, Scope: "account.profile:read private-unrecognized-scope",
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		online      bool
		path        []string
		wantState   string
		wantCheck   string
		wantRequest int32
	}{
		{false, []string{"auth", "status"}, "expired", "not_checked", 0},
		{true, []string{"doctor"}, "active", "available", 4},
	} {
		args := append(slices.Clone(tc.path), "--json")
		if tc.online {
			args = append(args, "--check")
		}
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		var report authorizationStatus
		if got.Err != nil || json.Unmarshal([]byte(got.Output), &report) != nil {
			t.Fatalf("failed to get diagnostic: %v", got.Err)
		}
		if strings.Contains(got.Output, "private-") {
			t.Fatal("diagnostics included private authorization data")
		}
		validateCommandOutput(t, tc.path, got.Output)
		if report.Platform.State != tc.wantState || report.Platform.Check != tc.wantCheck || requests.Load() != tc.wantRequest {
			t.Errorf("online=%v: platform state=%s check=%s requests=%d", tc.online, report.Platform.State, report.Platform.Check, requests.Load())
		}
		needed := ",workspace.saved-item:write,"
		if (strings.Contains(","+strings.Join(report.Platform.MissingScopes, ",")+",", needed)) != tc.online {
			t.Errorf("online=%v: favorites scope was not reported according to server discovery", tc.online)
		}
	}
}

func TestDoctorCountsPATHAliasesAndDistinctCopies(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix executable name and file mode")
	}
	dir := t.TempDir()
	var paths []string
	for _, parent := range []string{"current", "alias", "old"} {
		parentDir := filepath.Join(dir, parent)
		if err := os.Mkdir(parentDir, 0o700); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, parentDir)
	}
	current := filepath.Join(paths[0], "life-ustc")
	alias := filepath.Join(paths[1], "life-ustc")
	replaced := filepath.Join(paths[2], "life-ustc")
	for _, path := range []string{current, replaced} {
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 87\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(current, alias); err != nil {
		t.Fatal(err)
	}
	got := describeInstallation(current, []string{paths[1], paths[0], paths[2], paths[0]}, &debug.BuildInfo{
		Deps: []*debug.Module{{Path: coreModulePath, Version: "v1.2.3"}},
	}, "dev-fixture")
	if !got.PathConflict || got.PATHExecutable != alias || len(got.Copies) != 2 {
		t.Fatalf("wrong PATH analysis: %+v", got)
	}
	if !got.Copies[0].Current || len(got.Copies[0].Alternatives) != 1 || got.Copies[0].Alternatives[0] != current {
		t.Fatalf("wrong alias analysis: %+v", got.Copies[0])
	}
	if got.Copies[0].Build.ClientCoreVersion != "v1.2.3" || got.Copies[1].Build != nil {
		t.Fatalf("wrong PATH build analysis: %+v", got.Copies)
	}
}

func TestDoctorReportsMissingCompletionScript(t *testing.T) {
	dir := t.TempDir()
	plan := completionInstall{
		scriptPath: filepath.Join(dir, "life-ustc"),
		rcPath:     filepath.Join(dir, ".bashrc"),
	}
	profile := completionBlockStart + "\nsource " + plan.scriptPath + "\n" + completionBlockEnd + "\n"
	if err := os.WriteFile(plan.rcPath, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	base := completionStatus{Shell: "bash", State: "not_detected"}
	if got := detectCompletion(base, plan); got.State != "script_missing" || got.Profile != plan.rcPath {
		t.Fatalf("wrong completion status: %+v", got)
	}
	if err := os.WriteFile(plan.scriptPath, []byte("# example"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := detectCompletion(base, plan); got.State != "profile_hook_found" || got.Script != plan.scriptPath {
		t.Fatalf("wrong completion status: %+v", got)
	}
}

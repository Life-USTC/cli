package root

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
)

func runAccount(t *testing.T, args ...string) specification.Observation {
	t.Helper()
	return specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append([]string{"account"}, args...)})
}

func TestAccountSessionUsesActualAccessTokenDeadline(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const server = "https://example.test"
	t.Setenv("LIFE_USTC_SERVER", server)
	for _, remaining := range []time.Duration{time.Hour, 30 * time.Second, -time.Minute} {
		cred := config.Credential{AccessToken: "private-access", RefreshToken: "private-refresh", ExpiresAt: float64(time.Now().Add(remaining).Unix())}
		if err := config.SaveCredentials(server, &cred); err != nil {
			t.Fatal(err)
		}
		text := runAccount(t, "session")
		expired := remaining < 0
		if text.Err != nil || strings.Contains(text.Output, "expired") != expired || strings.Contains(text.Output, "private") {
			t.Errorf("session with %v left: %v, %s", remaining, text.Err, text.Output)
		}
		jsonStatus := runAccount(t, "session", "--json")
		var fields map[string]any
		if jsonStatus.Err != nil || json.Unmarshal([]byte(jsonStatus.Output), &fields) != nil || len(fields) != 5 ||
			fields["expired"] != expired || fields["authenticated"] != true || fields["hasRefreshToken"] != true || fields["server"] != server || fields["scope"] != "" {
			t.Errorf("wrong session fields with %v remaining", remaining)
		}
	}
}

func TestWorkspaceCommandRefreshRecovery(t *testing.T) {
	for _, tc := range []struct {
		code   string
		status int
		login  bool
	}{
		{"invalid_grant", 400, true},
		{"temporarily_unavailable", 503, false},
		{"invalid_grant", 503, false},
		{"private-code", 400, false},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var calls, refreshes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/.well-known/oauth-authorization-server/api/auth":
					_ = json.NewEncoder(w).Encode(map[string]string{"token_endpoint": "http://" + r.Host + "/token"})
				case "/token":
					refreshes.Add(1)
					w.WriteHeader(tc.status)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": tc.code, "error_description": "private-details"})
				default:
					calls.Add(1)
					w.WriteHeader(http.StatusUnauthorized)
				}
			}))
			defer server.Close()
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			t.Setenv("LIFE_USTC_SERVER", server.URL)
			cred := config.Credential{ClientID: "fixture", RefreshToken: "private-refresh", AccessToken: "private-access", ExpiresAt: 1}
			if err := config.SaveCredentials(server.URL, &cred); err != nil {
				t.Fatal(err)
			}
			commands := [][]string{
				{"workspace", "todo", "--pending"},
				{"workspace", "todo", "create", "--title", "fixture", "--json"},
				{"account", "token"},
			}
			for _, args := range commands {
				got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
				if got.Output != "" || got.Err == nil || strings.Contains(got.Err.Error(), "private") || strings.Contains(got.Err.Error(), server.URL) ||
					strings.Contains(got.Err.Error(), "account login") != tc.login ||
					(!tc.login && !strings.Contains(got.Err.Error(), "try again later")) {
					t.Errorf("unexpected refresh result %v", got.Err)
				}
			}
			if calls.Load() != 0 || int(refreshes.Load()) != len(commands) {
				t.Errorf("got %d business calls and %d refresh attempts for %d commands", calls.Load(), refreshes.Load(), len(commands))
			}
			saved, err := config.LoadCredentials(server.URL)
			if err != nil || saved == nil || *saved != cred {
				t.Errorf("failed refresh changed the saved login, error = %v", err)
			}
		})
	}
}

func TestCancelledRefreshStopsDuringDiscoveryAndExchange(t *testing.T) {
	for _, phase := range []string{"discovery", "exchange"} {
		for _, args := range [][]string{
			{"workspace", "todo", "--pending"},
			{"workspace", "todo", "create", "--title", "fixture"},
			{"workspace", "todo", "complete", "fixture"},
			{"workspace", "todo", "update", "fixture", "--title", "fixture"},
			{"workspace", "todo", "delete", "fixture", "--yes"},
			{"api", "workspace/todos"},
			{"account", "token"},
		} {
			t.Run(phase+" "+strings.Join(args, " "), func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Content-Type", "application/json")
					if phase == "exchange" && r.URL.Path == "/.well-known/oauth-authorization-server/api/auth" {
						_ = json.NewEncoder(w).Encode(map[string]string{"token_endpoint": "http://" + r.Host + "/token"})
						return
					}
					cancel()
					w.WriteHeader(http.StatusServiceUnavailable)
				}))
				defer server.Close()
				t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
				t.Setenv("LIFE_USTC_SERVER", server.URL)
				cred := config.Credential{RefreshToken: "fixture", AccessToken: "fixture", ExpiresAt: 1}
				if err := config.SaveCredentials(server.URL, &cred); err != nil {
					t.Fatal(err)
				}
				cmd := NewCmdRoot()
				cmd.SetContext(ctx)
				got := specification.Execute(t, cmd, specification.Input{Arguments: args})
				want := int32(1)
				if phase == "exchange" {
					want = 2
				}
				if got.Output != "" || !errors.Is(got.Err, context.Canceled) || calls.Load() != want {
					t.Errorf("got %d requests, err=%v", calls.Load(), got.Err)
				}
			})
		}
	}
}

func TestAccountTokenDoesNotPrintUnsavedLogin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/.well-known/oauth-authorization-server/api/auth" {
			_ = json.NewEncoder(w).Encode(map[string]string{"token_endpoint": "http://" + r.Host + "/token"})
			return
		}
		// The CLI read the old login, but the store goes offline during renewal.
		file := filepath.Join(dir, "credentials.json")
		if err := os.Rename(file, file+".old"); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(file, 0o700); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{"access_token":"private-access","refresh_token":"private-refresh","expires_in":3600,"token_type":"Bearer"}`))
	}))
	defer server.Close()
	t.Setenv("LIFE_USTC_SERVER", server.URL)
	if err := config.SaveCredentials(server.URL, &config.Credential{ClientID: "fixture", RefreshToken: "fixture", AccessToken: "old", ExpiresAt: 1}); err != nil {
		t.Fatal(err)
	}
	got := runAccount(t, "token", "--json")
	if !errors.Is(got.Err, auth.ErrSaveLogin) || got.Output != "" || strings.Contains(got.Err.Error(), dir) {
		t.Errorf("unexpected save failure, err=%v, output bytes=%d", got.Err, len(got.Output))
	}
}

func TestAccountTokenRefreshFailureKeepsSavedLoginAndOmitsProviderDetails(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"invalid_grant", "life-ustc account login"},
		{"invalid_scope", "life-ustc account login"},
		{"invalid_target", "life-ustc account login"},
		{"invalid_client", "life-ustc account login"},
		{"unauthorized_client", "life-ustc account login"},
		{"private-code", "HTTP 400"},
		{"server_error", "HTTP 400"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var requests atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("/.well-known/oauth-authorization-server/api/auth", func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]string{"token_endpoint": "http://" + r.Host + "/token"})
			})
			mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error": tc.code, "error_description": "private-details", "error_uri": "https://example.test/private",
				})
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			t.Setenv("LIFE_USTC_SERVER", server.URL)
			cred := config.Credential{
				ClientID: "fixture", RefreshToken: "private-refresh", AccessToken: "private-access", ExpiresAt: 1,
			}
			if err := config.SaveCredentials(server.URL, &cred); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"token"}, {"token", "--json"}} {
				got := runAccount(t, args...)
				if got.Output != "" || got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) ||
					strings.Contains(got.Err.Error(), "private") || strings.Count(got.Err.Error(), "refresh failed") > 1 ||
					(tc.want == "HTTP 400" && strings.Contains(got.Err.Error(), "account login")) {
					t.Errorf("expected a safe diagnostic and empty token output, got %v", got.Err)
				}
				saved, err := config.LoadCredentials(server.URL)
				if err != nil || saved == nil || *saved != cred {
					t.Fatalf("failed refresh changed the saved login, error = %v", err)
				}
			}
			if requests.Load() != 2 {
				t.Fatalf("expected one refresh per command, got %d", requests.Load())
			}
		})
	}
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

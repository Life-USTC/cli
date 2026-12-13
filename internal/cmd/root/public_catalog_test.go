package root

import (
	"io"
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

func TestCatalogIgnoresSavedSessions(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/links" || r.Header.Get("Authorization") != "" {
			t.Errorf("expected one anonymous link lookup, got %s %s, authenticated=%t", r.Method, r.URL.Path, r.Header.Get("Authorization") != "")
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"links":[{"title":"Library","slug":"library","url":"https://lib.example/"}]}`)
	}))
	defer server.Close()

	for _, state := range []string{"clean", "active", "expired", "malformed"} {
		t.Run(state, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "settings")
			creds := filepath.Join(dir, "credentials.json")
			t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
			t.Setenv("LIFE_USTC_SERVER", server.URL)
			switch state {
			case "active":
				saveTestCredentials(t, server.URL)
			case "expired":
				if err := config.SaveCredentials(server.URL, &config.Credential{
					AccessToken: "expired", RefreshToken: "fixture", ExpiresAt: 1,
				}); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				// A configured default must still work when only the login store is damaged.
				t.Setenv("LIFE_USTC_SERVER", "")
				if err := config.SetDefaultServer(server.URL); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(creds, []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			original, err := os.ReadFile(creds)
			if err != nil && state != "clean" {
				t.Fatal(err)
			}
			before := calls.Load()
			got := specification.Execute(t, NewCmdRoot(), specification.Input{
				Arguments: []string{"catalog", "link", "--query", "library", "--jq", ".links[].title"},
			})
			if got.Err != nil || got.Output != "Library\n" || calls.Load() != before+1 {
				t.Fatalf("response=%q err=%v requests=%d", got.Output, got.Err, calls.Load()-before)
			}
			if state == "clean" {
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Errorf("public read created a settings directory: %v", err)
				}
			} else if data, err := os.ReadFile(creds); err != nil || string(data) != string(original) {
				t.Errorf("public read changed the login store: %v", err)
			}
		})
	}
}

func TestCatalogAndPersonalScheduleUseDistinctClients(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/catalog/schedules", "/api/catalog/sections/match-codes", "/api/publications":
			if r.Header.Get("Authorization") != "" {
				t.Errorf("account token on public %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"data":[],"sections":[],"publications":[]}`)
		case "/api/workspace/schedules":
			if r.Header.Get("Authorization") != "Bearer fixture-token" {
				t.Error("missing account token on personal request")
			}
			_, _ = io.WriteString(w, `{"schedules":[]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	for _, command := range []string{
		"catalog schedule --section-jw-id 178547", "catalog section match 210710.01",
		"catalog publication list --limit 5", "workspace schedule", "api workspace/schedules",
	} {
		args := append(strings.Fields(command), "--server", server.URL, "--json")
		before := calls.Load()
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if got.Err != nil || calls.Load() != before+1 {
			t.Fatalf("%s: err=%v requests=%d", command, got.Err, calls.Load()-before)
		}
	}
}

func TestCatalogRejectsAmbiguousServer(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, target := range []string{"", "localhost", "https://fixture@localhost", "https://localhost?key=fixture"} {
		got := specification.Execute(t, NewCmdRoot(), specification.Input{
			Arguments: []string{"catalog", "link", "--server", target},
		})
		if got.Err == nil || strings.Contains(got.Err.Error(), "fixture") || got.Output != "" {
			t.Fatalf("unexpected result for invalid target: %v", got.Err)
		}
	}
}

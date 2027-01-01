package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/auth"
	"github.com/Life-USTC/CLI/internal/config"
)

func TestRefreshAcrossProcesses(t *testing.T) {
	for _, flow := range []string{"expired credentials", "request rejected"} {
		t.Run(flow, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var exchanges atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/.well-known/oauth-authorization-server/api/auth":
					_ = json.NewEncoder(w).Encode(map[string]string{"token_endpoint": "http://" + r.Host + "/refresh"})
				case "/refresh":
					if r.ParseForm() != nil || r.Form.Get("refresh_token") != "fixture-old-refresh" {
						t.Error("expected the original refresh token")
					}
					if exchanges.Add(1) != 1 {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
						return
					}
					_, _ = io.WriteString(w, `{"access_token":"fixture-new-access","refresh_token":"fixture-new-refresh","token_type":"Bearer","expires_in":3600}`)
				case "/check":
					if r.Header.Get("Authorization") == "Bearer fixture-new-access" {
						_, _ = io.WriteString(w, `{"ok":true}`)
						return
					}
					w.WriteHeader(http.StatusUnauthorized)
				default:
					t.Errorf("unexpected request path %q", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			expires, secondMode := float64(1), "token"
			if flow == "request rejected" {
				expires, secondMode = float64(time.Now().Add(time.Hour).Unix()), "api"
			}
			old := &config.Credential{
				AccessToken: "fixture-old-access", RefreshToken: "fixture-old-refresh",
				ClientID: "fixture-client", ExpiresAt: expires,
			}
			if err := config.SaveCredentials(server.URL, old); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			// Start both subprocesses and let them load the original credential
			// before allowing either one to contact the server.
			first := startRefreshChild(t, ctx, server.URL, "api")
			second := startRefreshChild(t, ctx, server.URL+"/", secondMode)
			for _, child := range []*refreshChild{first, second} {
				child.run(t)
			}
			for _, child := range []*refreshChild{first, second} {
				if err := child.cmd.Wait(); err != nil {
					t.Errorf("subprocess failed: %v (%s)", err, child.stderr.String())
				}
			}
			saved, err := config.LoadCredentials(server.URL)
			rotated := saved != nil && saved.RefreshToken == "fixture-new-refresh"
			if exchanges.Load() != 1 || err != nil || !rotated {
				t.Fatalf("exchanges = %d, rotated token persisted = %t, load error = %v", exchanges.Load(), rotated, err)
			}
		})
	}
}

type refreshChild struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr bytes.Buffer
}

func startRefreshChild(t *testing.T, ctx context.Context, server, mode string) *refreshChild {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := &refreshChild{cmd: exec.CommandContext(ctx, program, "-test.run", "^TestRefreshChildProcess$")}
	child.cmd.Env = append(os.Environ(), "LIFE_USTC_REFRESH_TEST_SERVER="+server, "LIFE_USTC_REFRESH_TEST_MODE="+mode)
	child.cmd.Stderr = &child.stderr
	stdout, err := child.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	child.stdin, err = child.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.cmd.ProcessState == nil {
			_ = child.cmd.Process.Kill()
			_ = child.cmd.Wait()
		}
	})
	reader := bufio.NewReader(stdout)
	if ready, err := reader.ReadString('\n'); err != nil || ready != "ready\n" {
		t.Fatalf("subprocess did not load the original login: %q, %v", ready, err)
	}
	go func() { _, _ = io.Copy(io.Discard, reader) }()
	return child
}

func (c *refreshChild) run(t *testing.T) {
	t.Helper()
	if _, err := c.stdin.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := c.stdin.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshChildProcess(t *testing.T) {
	server := os.Getenv("LIFE_USTC_REFRESH_TEST_SERVER")
	if server == "" {
		return
	}
	waitForParent := func() {
		fmt.Println("ready")
		if _, err := io.ReadFull(os.Stdin, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
	}
	switch mode := os.Getenv("LIFE_USTC_REFRESH_TEST_MODE"); mode {
	case "token":
		saved, err := config.LoadCredentials(server)
		if err != nil || saved == nil {
			t.Fatal("subprocess could not load credentials")
		}
		waitForParent()
		cred, err := auth.RefreshSavedCredential(t.Context(), server, saved, nil)
		if err != nil || cred == nil || cred.AccessToken != "fixture-new-access" {
			t.Fatalf("subprocess could not read renewed credentials: %v", err)
		}
	case "api":
		client, err := NewClient(server, true)
		if err != nil {
			t.Fatal(err)
		}
		waitForParent()
		resp, err := client.DoRaw(t.Context(), http.MethodGet, "/check", nil, nil, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("authorized request returned HTTP %d", resp.StatusCode)
		}
	default:
		t.Fatalf("unknown subprocess mode %q", mode)
	}
}

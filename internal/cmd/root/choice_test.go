//go:build darwin || linux

package root

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/creack/pty"
)

func TestInvalidRowStopsInteractiveMutations(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var reads, writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes.Add(1)
			http.Error(w, "unexpected write", http.StatusBadRequest)
			return
		}
		reads.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/workspace/todos" {
			_, _ = io.WriteString(w, `{"todos":[{"id":"2","title":"Read"},{"id":"other","title":"Write"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"one","title":"Read","filename":"notes.txt","completionRequired":true}],"pagination":{"page":1,"total":1,"totalPages":1}}`)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	for _, tc := range []struct{ command, choice, wantErr string }{
		{"workspace todo complete", "2", "ambiguous choice"},
		{"workspace todo update --priority high", "3", "choose 1-2"},
		{"workspace homework complete", "０", "choose 1 or pass an ID"},
		{"workspace upload delete --yes", "999999999999999999999999999999999", "choose 1 or pass an ID"},
		{"community section-homework update --title sample", "-1", "choose 1 or pass an ID"},
		{"workspace todo delete --yes", "", ""},
	} {
		t.Run(tc.command, func(t *testing.T) {
			terminal, device, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			oldIn, oldOut, opts := os.Stdin, os.Stdout, output.Current
			t.Cleanup(func() {
				os.Stdin, os.Stdout, output.Current = oldIn, oldOut, opts
				_ = device.Close()
				_ = terminal.Close()
			})
			os.Stdout, os.Stdin = device, device
			output.Current = &output.Opts{Format: "table", NoColor: true}
			if _, err := io.WriteString(terminal, tc.choice+"\n\x04"); err != nil {
				t.Fatal(err)
			}
			before := reads.Load()
			cmd := NewCmdRoot()
			cmd.SetArgs(append(strings.Fields(tc.command), "--server", server.URL, "--no-color"))
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			err = cmd.Execute()
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("choice %q returned %v", tc.choice, err)
			}
			if reads.Load() != before+1 || writes.Load() != 0 {
				t.Errorf("reads=%d writes=%d", reads.Load()-before, writes.Load())
			}
		})
	}
}

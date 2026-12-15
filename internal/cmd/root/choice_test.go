//go:build darwin || linux

package root

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/creack/pty"
)

func runInteractive(t *testing.T, origin, command, input string) error {
	t.Helper()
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
	// Supply EOF even if a regression introduces another prompt.
	if _, err := io.WriteString(terminal, input+strings.Repeat("\x04", 5)); err != nil {
		t.Fatal(err)
	}
	_, err = Execute(append(strings.Fields(command), "--server", origin, "--no-color"))
	return err
}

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
		_, _ = io.WriteString(w, `{"data":[{"id":"one","title":"Read","filename":"notes.txt","completionRequired":true}],"pagination":{"page":1,"pageSize":`+r.URL.Query().Get("pageSize")+`,"total":1,"totalPages":1}}`)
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
			before := reads.Load()
			err := runInteractive(t, server.URL, tc.command, tc.choice+"\n")
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("choice %q returned %v", tc.choice, err)
			}
			if reads.Load() != before+1 || writes.Load() != 0 {
				t.Errorf("reads=%d writes=%d", reads.Load()-before, writes.Load())
			}
		})
	}
}

func TestInteractiveCreationChoices(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const homework = "community section-homework create"
	const todo = "workspace todo create"
	const comment = "community comment create --target-id 91 --body Thanks"
	for _, tc := range []struct {
		name, command, input, wantErr string
		wantBody                      map[string]any
	}{
		{"closed section", homework + " --title Proof", "", "", nil},
		{"blank section", homework + " --title Proof", "\n", "", nil},
		{"unlisted section", homework + " --title Proof", "9\n", "choose 1-2", nil},
		{"conflicting section", homework + " --title Proof", "2\n", "ambiguous choice", nil},
		{"listed ID", homework + " --title Proof", "37\n", "", map[string]any{"sectionId": "37", "title": "Proof"}},
		{"full-width row", homework + " --title Proof", "１\n", "", map[string]any{"sectionId": "2", "title": "Proof"}},
		{"manual ID", homework + " 9", "Proof\n\n\n", "", map[string]any{"sectionId": "9", "title": "Proof"}},
		{"closed description", homework + " 9 --submission-due 2027-01-08", "Proof\n", "", nil},
		{"closed deadline", homework + " 9", "Proof\n\n", "", nil},
		{"closed content", todo + " --priority high --due 2027-01-08", "Read\n", "", nil},
		{"closed priority", todo + " --content Book --due 2027-01-08", "Read\n", "", nil},
		{"closed due", todo, "Read\n\n3\n", "", nil},
		{"unknown priority", todo, "Read\n\n4\n", "choose 1-3", nil},
		{"skip optional fields", todo, "Read\n\n\n\n", "", map[string]any{"title": "Read"}},
		{"named priority", todo, "Read\n\nHiGh\n\n", "", map[string]any{"title": "Read", "priority": "high"}},
		{"closed target", comment, "", "", nil},
		{"blank target", comment, "\n", "", nil},
		{"unknown target", comment, "7\n", "choose 1-6", nil},
		{"selected target", comment, "２\n", "", map[string]any{
			"targetType": "course", "targetId": "91", "body": "Thanks", "isAnonymous": false, "visibility": "public",
		}},
		{"closed confirmation", "workspace todo delete item", "", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet && r.URL.Path == "/api/workspace/subscriptions/current" {
					_, _ = io.WriteString(w, `{"subscription":{"sections":[{"id":2},{"id":37}]}}`)
					return
				}
				writes.Add(1)
				var got map[string]any
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, tc.wantBody) {
					t.Errorf("%s %s body %v, want %v (decode error %v)", r.Method, r.URL.Path, got, tc.wantBody, err)
				}
				_, _ = io.WriteString(w, `{"id":"task","homework":{"id":"homework"}}`)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			err := runInteractive(t, server.URL, tc.command, tc.input)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("got %v, want error containing %q", err, tc.wantErr)
			}
			var wantWrites int32
			if tc.wantBody != nil {
				wantWrites = 1
			}
			if writes.Load() != wantWrites {
				t.Errorf("issued %d writes, want %d", writes.Load(), wantWrites)
			}
		})
	}
}

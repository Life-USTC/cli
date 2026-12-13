package root

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestCancelledCommandsDoNotSendRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("LIFE_USTC_SERVER", server.URL)
	saveTestCredentials(t, server.URL)

	for _, args := range [][]string{
		{"account", "client", "activity"},
		{"account", "locale", "en-us"},
		{"catalog", "section", "list", "--limit", "1"},
		{"catalog", "weather"},
		{"community", "user", "get", "fixture"},
		{"community", "section-homework", "update", "fixture", "--title", "Updated"},
		{"workspace", "subscription", "kind", "123", "regular"},
		{"workspace", "upload", "delete", "fixture", "--yes"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			cmd := NewCmdRoot()
			cmd.SetContext(ctx)
			got := specification.Execute(t, cmd, specification.Input{Arguments: append(args, "--json")})
			if n := calls.Swap(0); n != 0 || !errors.Is(got.Err, context.Canceled) || got.Output != "" {
				t.Fatalf("requests=%d err=%v output=%q", n, got.Err, got.Output)
			}
		})
	}
}

func TestCancellationDuringPreferenceReadStopsTheWrite(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var reads, writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		reads.Add(1)
		cancel()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"preference":{"preferredOriginCampusId":1,"preferredDestinationCampusId":2,"showDepartedTrips":false}}`))
	}))
	defer server.Close()
	t.Setenv("LIFE_USTC_SERVER", server.URL)
	saveTestCredentials(t, server.URL)

	cmd := NewCmdRoot()
	cmd.SetContext(ctx)
	got := specification.Execute(t, cmd, specification.Input{Arguments: []string{"workspace", "bus-preferences", "set", "--show-departed", "--json"}})
	if reads.Load() != 1 || writes.Load() != 0 || !errors.Is(got.Err, context.Canceled) || got.Output != "" {
		t.Fatalf("reads=%d writes=%d err=%v output=%q", reads.Load(), writes.Load(), got.Err, got.Output)
	}
}

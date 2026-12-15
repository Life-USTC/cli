package room

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/specification"
)

func TestSpecFetchRoomMapUsesRoomCodePath(t *testing.T) {
	t.Run("room-map.cli-request", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func acceptanceAdapter(t *testing.T, in specification.Input) specification.Observation {
	if in.Action == "normalize" {
		value, err := normalizeRoomCode(in.Value)
		return specification.Observation{Output: value, Err: err}
	}
	client, err := api.NewTypedClient(in.ServerURL, false)
	if err != nil {
		return specification.Observation{Err: err}
	}
	data, err := fetchRoomMap(t.Context(), client, "B001")
	return specification.Observation{Data: data, Err: err}
}

func TestUnavailableRoomMapOffersDirectoryInText(t *testing.T) {
	for _, basePath := range []string{"", "/proxy%20space/a%2Fb"} {
		t.Run("base"+basePath, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.EscapedPath() != basePath+"/api/catalog/rooms/ROOMX/map" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected map request %s %s", r.Method, r.URL.EscapedPath())
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, `{"code":"ROOMX","status":"unavailable","building":null,"floor":null,"imageUrl":null,"sourceImageUrl":null}`)
			}))
			defer server.Close()
			run := func(format string) string {
				t.Helper()
				got := specification.Execute(t, NewCmdRoom(), specification.Input{
					ServerURL: server.URL + basePath + "///", Arguments: []string{"map", "ROOMX"}, Format: format,
				})
				if got.Err != nil {
					t.Fatal(got.Err)
				}
				return got.Output
			}
			plain := run("table")
			for _, want := range []string{"ROOMX", "unavailable", "No map is published for this code.",
				"Browse classroom maps to check the code:\n" + server.URL + basePath + "/catalog/rooms\n"} {
				if strings.Count(plain, want) != 1 {
					t.Fatalf("expected one %q in %q", want, plain)
				}
			}
			var raw map[string]any
			if err := json.Unmarshal([]byte(run("json")), &raw); err != nil {
				t.Fatal(err)
			}
			if len(raw) != 6 || raw["code"] != "ROOMX" || raw["status"] != "unavailable" || calls.Load() != 2 {
				t.Fatalf("unexpected data or request count: %#v, %d", raw, calls.Load())
			}
			for _, key := range []string{"building", "floor", "imageUrl", "sourceImageUrl"} {
				if value, ok := raw[key]; !ok || value != nil {
					t.Errorf("expected null %s, got %#v", key, raw)
				}
			}
		})
	}
}

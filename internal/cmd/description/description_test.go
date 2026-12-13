package description

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
)

func descriptionFixture(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	if err := config.SaveCredentials(server.URL, &config.Credential{
		AccessToken: "fixture-token", ExpiresAt: float64(time.Now().Add(time.Hour).Unix()),
	}); err != nil {
		t.Fatal(err)
	}
	return server.URL
}

func TestDescriptionReadsAndEditsUseOneReference(t *testing.T) {
	for _, tc := range []struct{ kind, flag, id, field, content string }{
		{"section", "section-jw-id", "178547", "sectionJwId", "  Markdown  \n "},
		{"course", "course-jw-id", "16777217", "courseJwId", strings.Repeat("🙂", 2000)},
		{"teacher", "teacher-id", "2147483647", "teacherId", ""},
		{"homework", "homework-id", "hw-1", "homeworkId", "Homework tips"},
		{"section", "target-id", "54", "targetId", "  "},
		{"course", "target-id", "42", "targetId", "Office hours"},
		{"teacher", "target-id", "7", "targetId", "Notes"},
		{"homework", "target-id", "hw-2", "targetId", " **bold** "},
	} {
		t.Run(tc.kind+"-"+tc.flag, func(t *testing.T) {
			var calls atomic.Int32
			server := descriptionFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if r.URL.Path != "/api/community/descriptions" || r.Header.Get("Authorization") != "Bearer fixture-token" {
					t.Errorf("unexpected route or auth for %v", r.URL)
				}
				want := map[string]string{"targetType": tc.kind, tc.field: tc.id}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case http.MethodGet:
					query := r.URL.Query()
					if n != 1 || len(query) != len(want) || query.Get(tc.field) != tc.id || query.Get("targetType") != tc.kind {
						t.Errorf("unexpected request %d, query %v", n, query)
					}
					_, _ = io.WriteString(w, `{"description":{"content":"Previous"},"history":[],"viewer":{}}`)
				case http.MethodPost:
					var got map[string]string
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Error(err)
						return
					}
					want["content"] = tc.content
					if n != 2 || !maps.Equal(got, want) {
						t.Errorf("request %d did not preserve the selected identifier and content", n)
					}
					_, _ = io.WriteString(w, `{"id":"description-1","updated":false}`)
				default:
					t.Errorf("unexpected method %s", r.Method)
				}
			})
			flags := []string{"--target-type", tc.kind, "--" + tc.flag, tc.id}
			for _, mode := range []string{"get", "set"} {
				args := append([]string{mode}, flags...)
				if mode == "set" {
					args = append(args, "--content", tc.content)
				}
				got := specification.Execute(t, NewCmdDescription(), specification.Input{ServerURL: server, Arguments: args, Format: "json"})
				if got.Err != nil || !json.Valid([]byte(got.Output)) {
					t.Fatalf("%s returned %s err=%v", mode, got.Output, got.Err)
				}
				if mode == "set" {
					var receipt struct {
						ID      string `json:"id"`
						Updated *bool  `json:"updated"`
					}
					if err := json.Unmarshal([]byte(got.Output), &receipt); err != nil || receipt.ID != "description-1" || receipt.Updated == nil || *receipt.Updated {
						t.Fatalf("creation response %q", got.Output)
					}
				}
			}
			if calls.Load() != 2 {
				t.Errorf("calls=%d, want 2", calls.Load())
			}
		})
	}
}

func TestInvalidDescriptionInputNeverSendsARequest(t *testing.T) {
	var calls atomic.Int32
	server := descriptionFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	for _, mode := range []string{"get", "set"} {
		for _, args := range [][]string{
			{"--target-type", "section", "--target-id", "2", "extra"},
			{"--target-type", "section", "--target-id", "2", "--section-jw-id", "4"},
			{"--target-type", "teacher", "--course-jw-id", "4"},
			{"--target-type", "homework", "--homework-id", "  "},
			{"--target-type", "section", "--section-jw-id", "0"},
			{"--target-type", "course", "--target-id", "2147483648"},
			{"--target-type", "teacher", "--target-id", "-2"},
			{"--target-type", "course", "--target-id", "abc"},
			{"--target-type", "course", "--target-id", ""},
			{"--target-type", "unknown", "--target-id", "3"},
			{"--target-type", "teacher"},
		} {
			full := append([]string{mode}, args...)
			if mode == "set" {
				full = append(full, "--content", "An edit")
			}
			got := specification.Execute(t, NewCmdDescription(), specification.Input{ServerURL: server, Arguments: full, Format: "json"})
			if got.Err == nil || got.Output != "" || calls.Load() != 0 {
				t.Fatalf("%v: output=%q err=%v calls=%d", full, got.Output, got.Err, calls.Load())
			}
		}
	}
	for _, content := range []string{" " + strings.Repeat("x", 4000), strings.Repeat("🙂", 2000) + "x"} {
		got := specification.Execute(t, NewCmdDescription(), specification.Input{ServerURL: server, Arguments: []string{"set", "--target-type", "course", "--target-id", "3", "--content", content}})
		if got.Err == nil || !strings.Contains(got.Err.Error(), "4000") || got.Output != "" || calls.Load() != 0 {
			t.Errorf("oversized edit returned %q err=%v calls=%d", got.Output, got.Err, calls.Load())
		}
	}
}

func TestDescriptionAcknowledgmentDistinguishesMissingFromFalse(t *testing.T) {
	for i, tc := range []struct{ response, message string }{
		{`{"id":"d","updated":false}`, "Description created."},
		{`{"id":"d","updated":true}`, "Description updated."},
		{`{"id":"d"}`, ""},
		{`{"id":"d","updated":null}`, ""},
		{`{"updated":true}`, ""},
		{`{}`, ""},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			var calls atomic.Int32
			server := descriptionFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			})
			got := specification.Execute(t, NewCmdDescription(), specification.Input{ServerURL: server, Arguments: []string{"set", "--target-type", "course", "--target-id", "3", "--content", "Office hours"}})
			if calls.Load() != 1 {
				t.Fatalf("calls=%d", calls.Load())
			}
			if tc.message == "" {
				if got.Err == nil || !strings.Contains(got.Err.Error(), "before retrying") || got.Output != "" {
					t.Errorf("unconfirmed result %+v", got)
				}
			} else if got.Err != nil || !strings.Contains(got.Output, tc.message) {
				t.Errorf("confirmation %+v", got)
			}
		})
	}
}

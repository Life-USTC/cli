package comment

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestYoungEventCommentTargetRequiresYoungID(t *testing.T) {
	target := commentTarget{targetType: "young-event"}
	cmd := newCmdList()
	if err := target.resolve(cmd); err == nil {
		t.Fatal("young-event target without young ID was accepted")
	}
	target.youngID = "young-1"
	if err := target.resolve(cmd); err != nil {
		t.Fatal(err)
	}
}

func TestYoungEventCommentListUsesYoungIDQuery(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	seenPages := map[string]bool{}
	var seenPagesMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/community/comments" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		if got := r.URL.Query().Get("targetType"); got != "young-event" {
			t.Fatalf("targetType = %q", got)
		}
		if got := r.URL.Query().Get("youngId"); got != "young-1" {
			t.Fatalf("youngId = %q", got)
		}
		if r.URL.Query().Get("pageSize") != "100" {
			t.Fatalf("pageSize = %q", r.URL.Query().Get("pageSize"))
		}
		w.Header().Set("Content-Type", "application/json")
		page := r.URL.Query().Get("page")
		seenPagesMu.Lock()
		seenPages[page] = true
		seenPagesMu.Unlock()
		switch page {
		case "1":
			_, _ = io.WriteString(w, `{"data":[{"id":"comment-1","body":"one"}],"pagination":{"page":1,"pageSize":100,"total":2,"totalPages":2},"meta":{}}`)
		case "2":
			_, _ = io.WriteString(w, `{"data":[{"id":"comment-2","body":"two"}],"pagination":{"page":2,"pageSize":100,"total":2,"totalPages":2},"meta":{}}`)
		default:
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	cmd := commandWithServer(server.URL)
	if err := runCommentList(cmd, commentTarget{targetType: "young-event", youngID: "young-1"}, 0, 0); err != nil {
		t.Fatal(err)
	}
	seenPagesMu.Lock()
	pageCount := len(seenPages)
	pageOne, pageTwo := seenPages["1"], seenPages["2"]
	seenPagesMu.Unlock()
	if !pageOne || !pageTwo || pageCount != 2 {
		t.Fatalf("pages fetched = %v (page 1: %v, page 2: %v), want pages 1 and 2", pageCount, pageOne, pageTwo)
	}
}

func TestYoungEventCommentCreateUsesYoungIDBody(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/community/comments" {
			t.Fatalf("request = %s %s", r.Method, r.URL)
		}
		gotAuth = r.Header.Get("Authorization")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(body), `{"body":"hello","isAnonymous":false,"targetType":"young-event","visibility":"public","youngId":"young-1"}`; got != want {
			t.Fatalf("body = %q, want %q", got, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"comment-1"}`)
	}))
	defer server.Close()
	if err := config.SaveCredentials(server.URL, &config.Credential{
		AccessToken: "access-token",
		ExpiresAt:   float64(time.Now().Add(time.Hour).Unix()),
	}); err != nil {
		t.Fatal(err)
	}
	cmd := commandWithServer(server.URL)
	if err := runCommentCreate(cmd, commentTarget{targetType: "young-event", youngID: "young-1"}, "hello", "public", "", false); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer access-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func commandWithServer(server string) *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	cmd.PersistentFlags().String("server", server, "")
	cmd.SetContext(context.Background())
	return cmd
}

func TestReportCommentBatchResults_AllSuccess(t *testing.T) {
	data := map[string]any{
		"results": []any{
			map[string]any{"id": "c1", "success": true},
			map[string]any{"id": "c2", "success": true},
		},
	}
	if err := reportCommentBatchResults(data, []string{"c1", "c2"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReportCommentBatchResults_PartialFailure(t *testing.T) {
	data := map[string]any{
		"results": []any{
			map[string]any{"id": "c1", "success": true},
			map[string]any{"id": "c2", "success": false, "error": map[string]any{"message": "not found"}},
		},
	}
	err := reportCommentBatchResults(data, []string{"c1", "c2"})
	if err == nil {
		t.Fatal("expected error for partial failure, got nil")
	}
	if !strings.Contains(err.Error(), "c2: not found") {
		t.Errorf("expected error to contain failed item, got %v", err)
	}
}

func TestCommentBatchLabel(t *testing.T) {
	if got := commentBatchLabel([]string{"c1"}); got != "comment c1" {
		t.Errorf("single ID label = %q", got)
	}
	if got := commentBatchLabel([]string{"c1", "c2"}); got != "2 comments" {
		t.Errorf("multiple ID label = %q", got)
	}
}

func TestCommentOutputKeepsReplyIDsAndDeletedPlaceholders(t *testing.T) {
	root := map[string]any{"id": "root", "body": "root body", "replies": []any{map[string]any{"id": "reply", "body": "", "status": "deleted"}}}
	rows := flattenComments([]map[string]any{root})
	if len(rows) != 2 || rows[1]["id"] != "reply" || rows[1]["parentId"] != "root" || rows[1]["body"] != "[deleted comment]" {
		t.Fatalf("rows=%#v", rows)
	}
	if _, ok := root["parentId"]; ok {
		t.Fatal("raw JSON was modified")
	}
}

func commentFixture(t *testing.T, handler http.HandlerFunc) string {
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

func TestMalformedCommentCommandsMakeNoRequest(t *testing.T) {
	var calls atomic.Int32
	server := commentFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	})
	create := func(flags ...string) []string {
		return append([]string{"create", "--target-type", "course", "--target-id", "54", "--body", "reply"}, flags...)
	}
	for _, args := range [][]string{
		create("--parent-id", ""), create("--parent-id", " "), create("--parent-id", "a/b"),
		create("--young-id", "e"), create("--teacher-id", "2"), create("--section-id", "3"),
		create("--course-jw-id", "54"), create("--section-jw-id", "2"), create("--visibility", ""),
		{"create", "--target-type", "section", "--target-id", "0", "--body", "x"},
		{"create", "--target-type", "course", "--target-id", "a", "--body", "x"},
		{"create", "--target-type", "course", "--course-jw-id", "3", "--body", " "},
		{"create", "--target-type", "course", "--course-jw-id", "3", "--body", strings.Repeat("🙂", 4001)},
		{"create", "--target-type", "teacher", "--teacher-id", "3", "--target-id", "2", "--body", "x"},
		{"create", "--target-type", "young-event", "--young-id", "x", "--target-id", "y", "--body", "x"},
		{"create", "--target-type", "section-teacher", "--target-id", "1", "--teacher-id", "2", "--section-id", "3", "--body", "x"},
		{"list", "--target-type", "section-teacher", "--teacher-id", "4", "--section-id", "6", "--section-jw-id", "8"},
		{"list", "--target-type", "section-teacher", "--section-jw-id", "8"},
		{"list", "--target-type", "section", "--section-jw-id", "0"},
		{"list", "--target-type", "teacher", "--target-id", "-2"},
		{"list", "--target-type", "course"}, {"list", "--target-type", "homework", "--target-id", "  "},
		{"list", "--target-type", "section", "--target-id", "2", "--limit", "101"},
		{"list", "--target-type", "course", "--course-jw-id", "3", "--page", "0"},
		{"update", "bad/id", "--body", "text"}, {"update", "id", "--visibility", "public"},
		{"update", "id", "--body", "x", "--visibility", ""}, {"update", "id", "--body", "x", "--visibility", "anonymous"},
		{"update", "id", "--body", strings.Repeat("a", 8001)}, {"update", "--body", "text"},
		{"delete", "--yes"}, {"react", "id", "--type", "👍"}, {"react", "id", "--type", "", "--remove"},
	} {
		got := specification.Execute(t, NewCmdComment(), specification.Input{ServerURL: server, Arguments: args, Format: "json"})
		if got.Err == nil || got.Output != "" || calls.Load() != 0 {
			t.Fatalf("invalid command %.120s returned %q, err=%v, calls=%d", strings.Join(args, " "), got.Output, got.Err, calls.Load())
		}
	}
}

func TestCommentReadsAndRepliesAddressTheSameTarget(t *testing.T) {
	for _, tc := range []struct {
		name, flags string
		target      map[string]string
	}{
		{"section", "section --section-jw-id 178547", map[string]string{"targetType": "section", "sectionJwId": "178547"}},
		{"course", "course --course-jw-id 139530", map[string]string{"targetType": "course", "courseJwId": "139530"}},
		{"internal", "course --target-id 54", map[string]string{"targetType": "course", "targetId": "54"}},
		{"teacher", "teacher --teacher-id 3", map[string]string{"targetType": "teacher", "teacherId": "3"}},
		{"assignment", "homework --target-id hw-123", map[string]string{"targetType": "homework", "targetId": "hw-123"}},
		{"event alias", "young-event --target-id activity", map[string]string{"targetType": "young-event", "youngId": "activity"}},
		{"class teacher", "section-teacher --section-jw-id 178547 --teacher-id 3", map[string]string{"targetType": "section-teacher", "sectionJwId": "178547", "teacherId": "3"}},
		{"internal pair", "section-teacher --section-id 7 --teacher-id 3", map[string]string{"targetType": "section-teacher", "sectionId": "7", "teacherId": "3"}},
		{"direct relation", "section-teacher --target-id 47", map[string]string{"targetType": "section-teacher", "targetId": "47"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := commentFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if r.URL.Path != commentsPath || r.Header.Get("Authorization") != "Bearer fixture-token" {
					t.Errorf("unexpected route or authentication for %s", r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				got := map[string]string{}
				switch r.Method {
				case http.MethodGet:
					if n != 1 || r.URL.Query().Get("pageSize") != "10" {
						t.Errorf("unexpected read %d %s", n, r.URL)
					}
					for k, v := range r.URL.Query() {
						if k != "pageSize" {
							got[k] = v[0]
						}
					}
					_, _ = io.WriteString(w, `{"data":[],"pagination":{"page":1,"pageSize":10,"total":0,"totalPages":1},"meta":{}}`)
				case http.MethodPost:
					body := map[string]any{}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					if n != 2 || body["parentId"] != "post-1" || body["body"] != "A reply" || body["isAnonymous"] != true || body["visibility"] != "logged_in_only" {
						t.Errorf("incorrect reply %d, %+v", n, body)
					}
					for _, key := range []string{"body", "parentId", "isAnonymous", "visibility"} {
						delete(body, key)
					}
					for k, v := range body {
						got[k] = fmt.Sprint(v)
					}
					_, _ = io.WriteString(w, `{"id":"post-2"}`)
				default:
					t.Errorf("unexpected method %s", r.Method)
				}
				if !maps.Equal(got, tc.target) {
					t.Errorf("%s target=%v want=%v", r.Method, got, tc.target)
				}
			})
			for _, mode := range []string{"list", "create"} {
				args := append([]string{mode, "--target-type"}, strings.Fields(tc.flags)...)
				if mode == "list" {
					args = append(args, "--limit", "10")
				} else {
					args = append(args, "--body", "A reply", "--parent-id", "  post-1 ", "--anonymous", "--visibility", "logged_in_only")
				}
				got := specification.Execute(t, NewCmdComment(), specification.Input{ServerURL: server, Arguments: args, Format: "json"})
				if got.Err != nil || !json.Valid([]byte(got.Output)) {
					t.Fatalf("%s returned %s err=%v", mode, got.Output, got.Err)
				}
			}
			if calls.Load() != 2 {
				t.Fatalf("got %d requests, want two", calls.Load())
			}
		})
	}
}

func TestCommentWritesRequireAcknowledgmentAndNeverReplay(t *testing.T) {
	for _, tc := range []struct{ cmd, response string }{
		{"create --target-type course --target-id 42 --body text", `{}`},
		{"update post-1 --body text", `{"success":true,"comment":{"id":"other"}}`},
		{"update post-1 --body text", `{"success":false,"comment":{"id":"post-1"}}`},
		{"react post-1 --type heart", `{"success":false}`},
		{"react post-1 --type eyes --remove", `{}`},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			var calls atomic.Int32
			server := commentFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			})
			got := specification.Execute(t, NewCmdComment(), specification.Input{ServerURL: server, Arguments: strings.Fields(tc.cmd), Format: "json"})
			if got.Err == nil || !strings.Contains(got.Err.Error(), "before retrying") || got.Output != "" || calls.Load() != 1 {
				t.Errorf("ambiguous result output=%q err=%v calls=%d", got.Output, got.Err, calls.Load())
			}
		})
	}
}

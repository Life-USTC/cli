package root

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
	openapi "github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"
)

func TestCommentFlagChoicesMatchTheAPI(t *testing.T) {
	root := NewCmdRoot()
	for _, tc := range []struct{ command, flag, prefix, want string }{
		{"react", "type", "he", "heart"},
		{"create", "visibility", "log", "logged_in_only"},
		{"update", "visibility", "pu", "public"},
	} {
		cmd := findCommand(root, "community", "comment", tc.command)
		complete, ok := cmd.GetFlagCompletionFunc(tc.flag)
		if !ok {
			t.Fatalf("missing completion for %s --%s", tc.command, tc.flag)
		}
		values, directive := complete(cmd, nil, tc.prefix)
		if len(values) != 1 || values[0] != tc.want || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%s --%s %q produced %v, directive %v", tc.command, tc.flag, tc.prefix, values, directive)
		}
		all, _ := complete(cmd, nil, "")
		for _, value := range all {
			if tc.flag == "type" {
				if !openapi.CommentReactionRequestSchemaType(value).Valid() || !openapi.RemoveCommentReactionParamsType(value).Valid() {
					t.Errorf("unsupported reaction %q", value)
				}
			} else if !openapi.CommentCreateRequestSchemaVisibility(value).Valid() || !openapi.CommentUpdateRequestSchemaVisibility(value).Valid() {
				t.Errorf("unsupported visibility %q", value)
			}
		}
	}
}

func TestDeleteNeverConfirmsFromPipedInput(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdin
	os.Stdin = read
	t.Cleanup(func() { os.Stdin = original; _ = read.Close() })
	if _, err := io.WriteString(write, "y\n"); err != nil {
		t.Fatal(err)
	}
	_ = write.Close()
	for _, target := range []string{"workspace todo", "workspace upload", "community comment", "community section-homework"} {
		for _, mode := range [][]string{nil, {"--json"}, {"--jq", "."}} {
			args := append(strings.Fields(target), "delete", "fixture", "--server", server.URL)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, mode...)})
			if got.Err == nil || !strings.Contains(got.Err.Error(), "--yes") || got.Output != "" {
				t.Errorf("%s %q: %+v", target, mode, got)
			}
		}
	}
	remaining, err := io.ReadAll(read)
	if err != nil || string(remaining) != "y\n" || calls.Load() != 0 {
		t.Errorf("piped confirmation consumed or request sent: remaining=%q err=%v requests=%d", remaining, err, calls.Load())
	}
}

func TestInvalidHomeworkAndDeleteTargetsStopBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	batch := []string{"workspace", "homework", "complete"}
	for i := range 101 {
		batch = append(batch, fmt.Sprint(i+1))
	}
	cases := [][]string{
		batch, {"workspace", "homework", "complete", "  "},
		{"workspace", "homework", "reopen", "first", " first "},
		{"community", "section-homework", "create", "1", "--title", strings.Repeat("😀", 101)},
		{"community", "section-homework", "create", "1", "--title", "A", "--description", strings.Repeat("A", 4001)},
		{"community", "section-homework", "create", "1", "--title", "A", "--published-at", "2027-02-29"},
		{"community", "section-homework", "create", "1", "--title", "A", "--submission-due", "2027-01-01T01:00Z", "--submission-start", "2027-01-01 09:01"},
		{"community", "section-homework", "update", "a", "--title", " ", "--major"},
		{"community", "section-homework", "update", "a", "--submission-due", "", "--not-major"},
		{"community", "section-homework", "update", "a", "--submission-start", "2027-01-01T10:00:00+08:60"},
		{"community", "section-homework", "update", "a", "--major", "--not-major"},
		{"community", "section-homework", "update", "a", "--requires-team", "--no-team"},
		{"community", "section-homework", "update", "a", "--no-team=false", "--not-major=false", "--clear-submission-due=false"},
		{"community", "section-homework", "update", "a", "--clear-published-at", "--submission-start", "2027-01-02", "--submission-due", "2027-01-01"},
		{"community", "section-homework", "update", "a"},
		{"community", "section-homework", "update", " ", "--not-major"},
		{"community", "section-homework", "delete", " ", "--yes"},
		{"workspace", "upload", "list", "unexpected"},
		{"workspace", "upload", "ls", "unexpected"},
		{"workspace", "upload", "rename", " ", "--filename", "notes.pdf"},
		{"workspace", "upload", "rename", "a", "--filename", " \ufeff "},
		{"workspace", "upload", "rename", "a", "--filename", "\nnotes.pdf"},
		{"workspace", "upload", "mv", "a", "--filename", "notes\x7f.pdf"},
		{"workspace", "upload", "mv", "a", "--filename", strings.Repeat("😀", 128)},
		{"workspace", "upload", "delete", " ", "--yes"},
		{"community", "comment", "delete", "a", " a ", "--yes"},
		{"community", "description", "set", "--target-type", "section", "--target-id", "", "--content", "Text"},
		{"community", "description", "set", "--target-type", "course", "--section-jw-id", "7", "--content", "Text"},
	}
	for _, signedIn := range []bool{false, true} {
		if signedIn {
			saveTestCredentials(t, server.URL)
		}
		for _, args := range cases {
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, "--json", "--server", server.URL)})
			if got.Err == nil || strings.Contains(got.Err.Error(), "not logged in") || got.Output != "" {
				t.Errorf("signedIn=%t %q: %+v", signedIn, args[:3], got)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid input sent %d requests", calls.Load())
	}
}

func TestHomeworkUpdateRequiresExplicitDateClears(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, name := range []string{"published-at", "submission-start", "submission-due"} {
		clear := "--clear-" + name
		for _, flags := range [][]string{{"--" + name, " "}, {"--" + name, "2027-01-08", clear}, {"--" + name, "", clear}} {
			args := append([]string{"community", "section-homework", "update", "a", "--title", "Review"}, flags...)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			if got.Err == nil || !strings.Contains(got.Err.Error(), clear) || got.Output != "" {
				t.Errorf("%q should explain %s before login, got %+v", flags, clear, got)
			}
		}
	}
}

func TestHomeworkUpdateSendsOnlyRequestedFields(t *testing.T) {
	const due = "2027-01-08T10:00:00.015Z"
	for _, tc := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{"explicit false", []string{"--major=false", "--requires-team=false"}, map[string]any{"isMajor": false, "requiresTeam": false}},
		{"agreeing flags", []string{"--major=false", "--not-major", "--requires-team=false", "--no-team"}, map[string]any{"isMajor": false, "requiresTeam": false}},
		{"disabled inverses", []string{"--not-major=false", "--no-team=false", "--title", "Review"}, map[string]any{"title": "Review"}},
		{"publish later", []string{"--clear-published-at", "--major"}, map[string]any{"publishedAt": nil, "isMajor": true}},
		{"change deadline", []string{"--clear-submission-start", "--submission-due", due, "--clear-submission-due=false"},
			map[string]any{"submissionStartAt": nil, "submissionDueAt": due}},
		{"remove deadline", []string{"--clear-submission-due", "--requires-team"}, map[string]any{"submissionDueAt": nil, "requiresTeam": true}},
		{"clear dates and text", []string{"--clear-published-at", "--clear-submission-start", "--clear-submission-due", "--description", ""},
			map[string]any{"publishedAt": nil, "submissionStartAt": nil, "submissionDueAt": nil, "description": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				if req.Method != http.MethodPatch || req.URL.Path != "/api/community/section-homeworks/a" {
					t.Errorf("unexpected %s %s", req.Method, req.URL)
				}
				var fields map[string]any
				if err := json.NewDecoder(req.Body).Decode(&fields); err != nil || !reflect.DeepEqual(fields, tc.want) {
					t.Errorf("patch = %#v, want %#v (decode error %v)", fields, tc.want, err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"success":true,"homework":{"id":"a"}}`)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			args := append([]string{"community", "section-homework", "update", "a", "--server", server.URL, "--jq", ".homework.id"}, tc.args...)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			if got.Err != nil || strings.TrimSpace(got.Output) != "a" || calls.Load() != 1 {
				t.Fatalf("expected one successful update, got %+v and %d requests", got, calls.Load())
			}
		})
	}
}

func TestDescriptionJQReadsTheReceiptWithoutRepeatingWrites(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/api/community/descriptions" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"description-1","updated":false}`)
	}))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	for _, tc := range []struct{ filter, want, wantErr string }{
		{".id", "description-1", ""},
		{".updated", "false", ""},
		{`error("fixture")`, "", "before retrying"},
	} {
		args := []string{"community", "description", "set", "--target-type", "section", "--section-jw-id", "178547", "--content", "Text", "--jq", tc.filter, "--server", server.URL}
		before := calls.Load()
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if calls.Load() != before+1 || strings.TrimSpace(got.Output) != tc.want || (got.Err == nil) != (tc.wantErr == "") || (got.Err != nil && !strings.Contains(got.Err.Error(), tc.wantErr)) {
			t.Errorf("--jq %q returned %+v, calls=%d", tc.filter, got, calls.Load()-before)
		}
	}
}

func TestUploadCreateChecksFileBeforeReservation(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	saveTestCredentials(t, server.URL)
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file, contentType, wantErr string
	}{
		{empty, "", "non-empty"},
		{dir, "", "regular file"},
		{" \ufeff ", "", "filename cannot be blank"},
		{"notes\t.txt", "", "control characters"},
		{"notes\xff.txt", "", "UTF-8"},
		{"notes.txt", "text/plain\r\n", "--content-type"},
	} {
		args := []string{"workspace", "upload", "create", tc.file, "--content-type", tc.contentType, "--server", server.URL, "--json"}
		got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
		if got.Err == nil || !strings.Contains(got.Err.Error(), tc.wantErr) || got.Output != "" {
			t.Errorf("%q, %q: %+v", tc.file, tc.contentType, got)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("made %d requests with invalid input", calls.Load())
	}
}

func checkUploadJSON(t *testing.T, output, receipt string) {
	t.Helper()
	var actual, expected any
	if json.Unmarshal([]byte(output), &actual) != nil || json.Unmarshal([]byte(receipt), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		t.Errorf("unexpected JSON receipt: %q", output)
	}
}

func TestUploadCreateChecksTheReceiptBeforePrinting(t *testing.T) {
	const receipt = `{"upload":{"id":"file-17","filename":"notes.txt","key":"reserved","size":5,"createdAt":"2026-05-04T08:30:00+08:00"},"usedBytes":12,"quotaBytes":2000}`
	const check = "workspace upload list"
	file := filepath.Join(t.TempDir(), "\ufeff notes.txt")
	if err := os.WriteFile(file, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, response string
		mode           []string
		calls          int32
		want, wantErr  string
	}{
		{"receipt", receipt, []string{"--json"}, 3, receipt, ""},
		{"format", receipt, []string{"--format", "json"}, 3, receipt, ""},
		{"ID", receipt, []string{"--jq", ".upload.id"}, 3, "file-17", ""},
		{"display error", receipt, []string{"--jq", `error("fixture")`}, 3, "", "before retrying"},
		{"failed PUT", `{"success":false}`, nil, 2, "", check},
		{"missing upload", `{}`, nil, 3, "", check},
		{"malformed", `{`, nil, 3, "", check},
		{"wrong key only", `{"upload":{"key":"completed-key"}}`, nil, 3, "", check},
		{"wrong key", strings.Replace(receipt, "reserved", "other", 1), []string{"--json"}, 3, "", check},
		{"blank ID", strings.Replace(receipt, "file-17", " ", 1), []string{"--jq", ".upload.id"}, 3, "", check},
		{"wrong name", strings.Replace(receipt, "notes.txt", "other.txt", 1), nil, 3, "", check},
		{"wrong size", strings.Replace(receipt, `"size":5`, `"size":6`, 1), nil, 3, "", check},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			steps := []string{"POST /api/workspace/uploads", "PUT /api/workspace/uploads/object", "POST /api/workspace/uploads/complete"}
			responses := []string{`{"key":"reserved"}`, `{"success":true}`, ""}
			responses[tc.calls-1] = tc.response
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				n := calls.Add(1)
				if n > tc.calls || r.Method+" "+r.URL.Path != steps[n-1] {
					t.Errorf("unexpected request %d: %s %s", n, r.Method, r.URL)
					return
				}
				_, _ = io.WriteString(w, responses[n-1])
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			args := []string{"workspace", "upload", "create", file, "--server", server.URL}
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, tc.mode...)})
			if calls.Load() != tc.calls || (tc.wantErr == "") != (got.Err == nil) || (got.Err != nil && !strings.Contains(got.Err.Error(), tc.wantErr)) {
				t.Errorf("got %+v, calls=%d", got, calls.Load())
			}
			if tc.want == receipt {
				checkUploadJSON(t, got.Output, receipt)
			} else if strings.TrimSpace(got.Output) != tc.want {
				t.Errorf("output = %q, want %q", got.Output, tc.want)
			}
		})
	}
}

func TestUploadRenameChecksTheReceiptBeforePrinting(t *testing.T) {
	const receipt = `{"upload":{"id":"a","filename":"实验 notes.pdf","key":"k","size":128,"createdAt":"2026-05-04T08:30:00+08:00"}}`
	for _, tc := range []struct {
		name          string
		status        int
		response      string
		mode          []string
		want, wantErr string
	}{
		{"receipt", 200, receipt, []string{"--json"}, receipt, ""},
		{"name", 200, receipt, []string{"--jq", ".upload.filename"}, "实验 notes.pdf", ""},
		{"display error", 200, receipt, []string{"--jq", `error("fixture")`}, "", "before retrying"},
		{"wrong ID", 200, strings.Replace(receipt, `"a"`, `"b"`, 1), []string{"--jq", ".upload.id"}, "", "workspace upload list"},
		{"old name", 200, strings.Replace(receipt, "实验 notes.pdf", "old", 1), nil, "", "workspace upload list"},
		{"missing upload", 200, "{}", nil, "", "workspace upload list"},
		{"truncated", 200, "{", nil, "", "workspace upload list"},
		{"timeout", 408, "{}", nil, "", "workspace upload list"},
		{"unavailable", 503, "{}", nil, "", "workspace upload list"},
		{"rejected", 404, "{}", nil, "", "404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var patch map[string]string
				if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
					t.Error(err)
				}
				if r.Method != "PATCH" || r.URL.Path != "/api/workspace/uploads/a" || len(patch) != 1 || patch["filename"] != "实验 notes.pdf" {
					t.Errorf("unexpected rename: %s %s %v", r.Method, r.URL, patch)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			args := []string{"workspace", "upload", "mv", " a ", "--filename", "\ufeff 实验 notes.pdf  ", "--server", server.URL}
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, tc.mode...)})
			if tc.status == 404 && got.Err != nil && strings.Contains(got.Err.Error(), "before retrying") {
				t.Errorf("a rejected rename is not an ambiguous write: %v", got.Err)
			}
			if calls.Load() != 1 || (tc.wantErr == "") != (got.Err == nil) || (got.Err != nil && !strings.Contains(got.Err.Error(), tc.wantErr)) {
				t.Errorf("got %+v, calls=%d", got, calls.Load())
			}
			if tc.want == receipt {
				checkUploadJSON(t, got.Output, receipt)
			} else if strings.TrimSpace(got.Output) != tc.want {
				t.Errorf("output = %q, want %q", got.Output, tc.want)
			}
		})
	}
}

func TestScriptedWritesVerifyTargetsAndNeverReplay(t *testing.T) {
	const (
		section  = "/api/community/section-homeworks"
		comments = "/api/community/comments/batch"
		batch    = "/api/workspace/homeworks/completions"
		upload   = "/api/workspace/uploads/a"
	)
	cases := []struct {
		args                              []string
		method, path, response, want, err string
	}{
		{[]string{"community", "section-homework", "create", "7", "--title", "PS1", "--submission-start", "2027-01-08 18:00", "--submission-due", "2027-01-08T10:00:00.015Z", "--jq", ".homework.id"},
			"POST", section, `{"id":"a","homework":{"id":"a"}}`, "a", ""},
		{[]string{"community", "section-homework", "update", "a", "--description", "Details", "--no-team", "--jq", ".success"},
			"PATCH", section + "/a", `{"success":true,"homework":{"id":"a"}}`, "true", ""},
		{[]string{"community", "section-homework", "delete", "a", "--yes", "--json"},
			"DELETE", section + "/a", `{"success":true}`, "{\n  \"success\": true\n}", ""},
		{[]string{"workspace", "upload", "delete", "a", "--yes", "--jq", ".deletedId"},
			"DELETE", upload, `{"deletedId":"a","deletedSize":128}`, "a", ""},
		{[]string{"community", "comment", "delete", "a", "b", "--yes", "--jq", ".results[] | select(.success == false) | .id"},
			"DELETE", comments, `{"results":[{"id":"a","success":true},{"id":"b","success":false,"error":{"message":"gone"}}]}`, "b", "b: gone"},
		{[]string{"workspace", "homework", "complete", "a", "b", "--jq", ".results[] | select(.success == false) | .homeworkId"},
			"PUT", batch, `{"results":[{"homeworkId":"a","completed":true,"success":true},{"homeworkId":"b","success":false,"completed":true,"error":{"message":"gone"}}]}`, "b", "b: gone"},
		{[]string{"workspace", "homework", "reopen", "a", "--jq", ".results[0].completed"},
			"PUT", batch, `{"results":[{"homeworkId":"a","completed":false,"success":true}]}`, "false", ""},
		{[]string{"community", "section-homework", "create", "7", "--title", "PS1", "--json"},
			"POST", section, `{}`, "", "before retrying"},
		{[]string{"community", "section-homework", "update", "a", "--major", "--json"},
			"PATCH", section + "/a", `{"success":true,"homework":{"id":"other"}}`, "", "before retrying"},
		{[]string{"community", "section-homework", "delete", "a", "--yes"},
			"DELETE", section + "/a", `{"success":false}`, "", "before retrying"},
		{[]string{"community", "section-homework", "delete", "a", "--yes", "--jq", "error"},
			"DELETE", section + "/a", `{"success":true}`, "", "before retrying"},
		{[]string{"workspace", "upload", "delete", "a", "--yes"},
			"DELETE", upload, `{"deletedId":"other"}`, "", "before retrying"},
		{[]string{"community", "comment", "delete", "a", "--yes", "--json"},
			"DELETE", comments, `{"results":[]}`, "", "before retrying"},
		{[]string{"workspace", "homework", "complete", "a", "--json"},
			"PUT", batch, `{"results":[{"homeworkId":"a","completed":false,"success":true}]}`, "", "before retrying"},
		{[]string{"workspace", "homework", "complete", "a", "b"},
			"PUT", batch, `{"results":[{"homeworkId":"a","completed":true,"success":true},{"homeworkId":"a","completed":true,"success":true}]}`, "", "before retrying"},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%s-%s-%d", tc.args[1], tc.args[2], i), func(t *testing.T) {
			t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
				if tc.err == "" && (tc.method == "POST" || tc.method == "PATCH") {
					var fields map[string]any
					if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
						t.Error(err)
					}
					if tc.method == "POST" && (fields["sectionId"] != "7" || fields["submissionStartAt"] != "2027-01-08 18:00" || fields["submissionDueAt"] != "2027-01-08T10:00:00.015Z") {
						t.Errorf("changed request: %v", fields)
					}
					if tc.method == "PATCH" && (fields["description"] != "Details" || fields["requiresTeam"] != false || fields["isMajor"] != nil) {
						t.Errorf("wrong update fields: %v", fields)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.response)
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(tc.args, "--server", server.URL)})
			if strings.TrimSpace(got.Output) != tc.want || calls.Load() != 1 || (tc.err == "") != (got.Err == nil) || (got.Err != nil && !strings.Contains(got.Err.Error(), tc.err)) {
				t.Errorf("got %+v, calls=%d, want output %q, error containing %q", got, calls.Load(), tc.want, tc.err)
			}
		})
	}
}

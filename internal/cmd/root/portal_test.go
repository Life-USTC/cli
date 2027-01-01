package root

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	api "github.com/Life-USTC/client-core/school/portal"
)

func TestPortalDirectoryCoversCoreOnce(t *testing.T) {
	t.Setenv("USTC_PORTAL_SESSION_FILE", filepath.Join(t.TempDir(), "never-opened"))
	got := helpResult(t, "portal", "list", "--json")
	var rows []struct {
		Name, Command string
		RequiresLogin bool
	}
	if got.Err != nil || json.Unmarshal([]byte(got.Output), &rows) != nil || len(rows) != len(api.Operations()) {
		t.Fatalf("invalid offline directory: %v, %d rows", got.Err, len(rows))
	}
	root := NewCmdRoot()
	seen := map[string]bool{}
	for _, row := range rows {
		segments := strings.Fields(row.Command)
		if len(segments) != 4 || segments[0] != "life-ustc" || segments[1] != "portal" {
			t.Fatalf("invalid command %q", row.Command)
		}
		leaf := findCommand(root, segments[1:]...)
		if leaf == nil || leaf.RunE == nil || leaf.Annotations["portalOperation"] != row.Name || seen[row.Name] {
			t.Errorf("missing or duplicate command for %s", row.Name)
			continue
		}
		seen[row.Name] = true
		if row.RequiresLogin != (leaf.Flags().Lookup("identity") != nil) {
			t.Errorf("%s inconsistent identity support", row.Name)
		}
	}
	for _, op := range api.Operations() {
		if !seen[op.Name] {
			t.Error("missing", op.Name)
		}
	}
}

func TestPortalDiscoveryIsOffline(t *testing.T) {
	t.Setenv("USTC_PORTAL_SESSION_FILE", filepath.Join(t.TempDir(), "never-opened"))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"portal", "list", "班车", "--json=command", "-q", "map(.command)|index(\"life-ustc portal bus schedule\") != null"}, "true"},
		{[]string{"portal", "features", "教室", "-q", "[.[].operations[]?] | index(\"teaching.rooms\") != null"}, "true"},
		{[]string{"help", "portal", "academic", "scores", "-q", ".jsonFields | index(\"courseName\") != null"}, "true"},
		{[]string{"portal", "activity", "ls", "--help", "--jq", ".operation"}, "young.active"},
		{[]string{"help", "portal", "teaching", "lessons", "--jq", ".flags[] | select(.required) | .name"}, "semester-id"},
		{[]string{"portal", "schema", "home.search", "-q", ".input.required[0]"}, "keyword"},
		{[]string{"help", "formatting", "--json", "--jq", ".command"}, "life-ustc formatting"},
	} {
		got := helpResult(t, tc.args...)
		if got.Err != nil || strings.TrimSpace(got.Output) != tc.want {
			t.Errorf("%v: %q, %v", tc.args, got.Output, got.Err)
		}
	}
}

func TestPortalRejectsInvalidInputBeforeSession(t *testing.T) {
	t.Setenv("USTC_PORTAL_SESSION_FILE", filepath.Join(t.TempDir(), "never-opened"))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"teaching", "rooms", "--date", "2025-02-29"}, "--date"},
		{[]string{"activity", "list", "--limit", "0"}, "--limit"},
		{[]string{"service", "search", "--keyword", "  "}, "--keyword"},
		{[]string{"academic", "schedule"}, "semester-id"},
		{[]string{"academic", "scores", "--json", "courseName,invalid"}, "unknown JSON field"},
		{[]string{"auth", "status", "--fields", "token"}, "unknown JSON field"},
		{[]string{"api", "teaching.lessons", `{"semesterID":2}`}, "invalid query"},
	} {
		got := helpResult(t, append([]string{"portal"}, tc.args...)...)
		if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || got.Output != "" {
			t.Errorf("%v: %q, %v", tc.args, got.Output, got.Err)
		}
	}
}

func TestPortalCompletionsAreOffline(t *testing.T) {
	t.Setenv("USTC_PORTAL_SESSION_FILE", filepath.Join(t.TempDir(), "never-opened"))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"portal", "academic", "scores", "--json", "c"}, "courseName"},
		{[]string{"portal", "academic", "scores", "--json=s"}, "score"},
		{[]string{"portal", "activity", "list", "--fields", "items,p"}, "items,pageSize"},
		{[]string{"portal", "activity", "list", "--jq", ".i"}, ".items"},
		{[]string{"portal", "academic", "scores", "--identity", "g"}, "graduate"},
		{[]string{"portal", "schema", "young.e"}, "young.ended"},
	} {
		got := helpResult(t, append([]string{"__completeNoDesc"}, tc.args...)...)
		lines := strings.Split(got.Output, "\n")
		if got.Err != nil || !slices.Contains(lines, tc.want) || !slices.Contains(lines, ":4") {
			t.Errorf("%v: %q, %v", tc.args, got.Output, got.Err)
		}
	}
}

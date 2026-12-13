package root

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestRawAPIRejectsBlankOptionsBeforeSendingFields(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{""}, "path"},
		{[]string{"  "}, "path"},
		{[]string{"demo", "--method="}, "--method"},
		{[]string{"demo", "-X", "  "}, "--method"},
		{[]string{"demo", "--input="}, "--input"},
		{[]string{"demo", "--input", "  "}, "--input"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			args := []string{"api", "--server", server.URL, "-f", "title=Sample"}
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, tc.args...)})
			if got.Err == nil || !strings.Contains(got.Err.Error(), tc.want) || got.Output != "" {
				t.Errorf("wanted a %s error without stdout, got %+v", tc.want, got)
			}
			if n := calls.Swap(0); n != 0 {
				t.Errorf("sent %d unexpected requests", n)
			}
		})
	}
}

func TestRawAPIAppendsFieldsWithoutRewritingTheInlineQuery(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(r.Method + " " + r.RequestURI); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"catalog/sections?campusId=22", "-X", "get", "-f", "search=a+b"}, "GET /api/catalog/sections?campusId=22&search=a%2Bb"},
		{[]string{"/api/demo?name=a%20b&tag=x&tag=y#fragment", "-X", "DELETE", "-F", "id=42"}, "DELETE /api/demo?name=a%20b&tag=x&tag=y&id=42"},
		{[]string{"api/demo?", "-X", "GET", "-F", "id=42"}, "GET /api/demo?id=42"},
		{[]string{"demo?state=new&", "-X", "GET", "-f", "id=42"}, "GET /api/demo?state=new&id=42"},
		{[]string{"demo", "-f", "title=Sample"}, "POST /api/demo"},
		{[]string{"demo"}, "GET /api/demo"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			args := []string{"api", "--server", server.URL, "--jq", "."}
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, tc.args...)})
			if got.Err != nil || got.Output != tc.want+"\n" {
				t.Fatalf("want %q, got %+v", tc.want, got)
			}
		})
	}
}

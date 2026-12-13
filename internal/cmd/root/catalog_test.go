package root

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestAcademicInputFailsBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()

	cases := [][]string{
		{"catalog", "course", "get", ""}, {"catalog", "section", "get", " "},
		{"catalog", "section", "schedules", ""}, {"catalog", "section", "calendar", ""},
		{"catalog", "teacher", "get", "0"}, {"catalog", "course", "get", "2147483648"},
		{"catalog", "course", "list", "extra"}, {"catalog", "section", "ls", "extra"},
		{"catalog", "teacher", "list", "extra"}, {"catalog", "teacher", "--department-id", ""},
		{"catalog", "section", "list", "--limit", "-1"}, {"catalog", "course", "--limit", "101"},
		{"catalog", "teacher", "--page", "101"}, {"catalog", "teacher", "list", "--page", "0"},
		{"catalog", "course", "--category-id", "2.0"}, {"catalog", "section", "--course-id", "0"},
		{"catalog", "section", "--ids", "1,,2"}, {"catalog", "section", "--ids", ""},
		{"catalog", "section", "--ids", strings.Repeat("1,", 100) + "1"},
		{"catalog", "course", "--interactive", "--no-interactive"}, {"catalog", "section", "--interactive"},
		{"community", "section-homework", "list", ""}, {"community", "section-homework", "list", "3", "--page", "2"},
		{"community", "section-homework", "create", " ", "--title", "Assignment"},
		{"community", "section-homework", "create", "3", "--title", " "},
		{"workspace", "homework", "list", "extra"}, {"workspace", "homework", "--section-id", ""},
	}
	for _, signedIn := range []bool{false, true} {
		if signedIn {
			saveTestCredentials(t, server.URL)
		}
		for _, args := range cases {
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(args, "--server", server.URL, "--json")})
			if got.Err == nil || strings.Contains(got.Err.Error(), "not logged in") || got.Output != "" {
				t.Errorf("signedIn=%t %q expected a local validation error, got %+v", signedIn, args, got)
			}
		}
	}
	if requests.Load() != 0 {
		t.Errorf("invalid input sent %d requests", requests.Load())
	}
}

func TestAcademicCommandsPreserveRouteAndFilters(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"catalog", "course", "get", " 42 "}, "/api/catalog/courses/42"},
		{[]string{"catalog", "section", "get", "9"}, "/api/catalog/sections/9"},
		{[]string{"catalog", "section", "schedules", "08"}, "/api/catalog/sections/8/schedules"},
		{[]string{"catalog", "teacher", "show", "2147483647"}, "/api/catalog/teachers/2147483647"},
		{[]string{"catalog", "course", "list", "--education-level-id", "2", "--class-type-id", "3", "--category-id", "4", "--limit", "100", "--page", "100"}, "/api/catalog/courses?categoryId=4&classTypeId=3&educationLevelId=2&page=100&pageSize=100"},
		{[]string{"catalog", "section", "--ids", "1,2", "--course-id", "08", "--teacher-id", "9"}, "/api/catalog/sections?courseId=8&ids=1%2C2&teacherId=9"},
		{[]string{"catalog", "teacher", "-s", " 张 ", "--department-id", "6"}, "/api/catalog/teachers?departmentId=6&name=%E5%BC%A0"},
		{[]string{"catalog", "teacher", "-s", "张三"}, "/api/catalog/teachers?search=%E5%BC%A0%E4%B8%89"},
		{[]string{"catalog", "teacher", "-s", "𠮷"}, "/api/catalog/teachers?search=%F0%A0%AE%B7"},
		{[]string{"catalog", "course", "-s", "数"}, "/api/catalog/courses?name=%E6%95%B0"},
		{[]string{"catalog", "section", "-s", "数"}, "/api/catalog/sections?courseName=%E6%95%B0"},
		{[]string{"catalog", "teacher", "ls", "--department-id", "6"}, "/api/catalog/teachers?departmentId=6"},
		{[]string{"community", "section-homework", "list", "3"}, "/api/community/section-homeworks?includeDeleted=false&page=1&pageSize=50&sectionId=3"},
		{[]string{"workspace", "homework", "--section-id", "3"}, "/api/community/section-homeworks?page=1&pageSize=50&sectionId=3"},
		{[]string{"workspace", "homework", "list"}, "/api/workspace/homeworks?page=1&pageSize=50"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				normalized := *r.URL
				normalized.RawQuery = r.URL.Query().Encode()
				if r.Method != http.MethodGet || normalized.RequestURI() != tc.want {
					t.Errorf("got %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.want)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[],"pagination":{"page":1,"pageSize":50,"total":0,"totalPages":0}}`))
			}))
			defer server.Close()
			saveTestCredentials(t, server.URL)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: append(tc.args, "--server", server.URL, "--json")})
			if got.Err != nil || calls.Load() != 1 || got.Output == "" {
				t.Fatalf("wanted one successful request, got %d calls and %+v", calls.Load(), got)
			}
		})
	}
}

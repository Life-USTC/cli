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

func TestAcademicInputFailsBeforeRequests(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()

	cases := [][]string{
		{"catalog", "semester", "current", "461"}, {"catalog", "semester", "list", "461"},
		{"catalog", "semester", "--page", "0"}, {"catalog", "semester", "ls", "-L", "-1"},
		{"catalog", "semester", "list", "-p", "101"}, {"catalog", "semester", "--limit", "101"},
		{"catalog", "metadata", "extra"}, {"catalog", "metadata", "--locale", ""},
		{"catalog", "course", "--locale", "fr"}, {"catalog", "course", "list", "--locale", " "},
		{"catalog", "teacher", "--locale", ""}, {"catalog", "teacher", "ls", "--locale", "en"},
		{"catalog", "course", "get", "42", "--locale", ""}, {"catalog", "teacher", "show", "7", "--locale", "fr-fr"},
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
		{"catalog", "section", "--jw-ids", ""}, {"catalog", "section", "ls", "--jw-ids", "1, ,2"},
		{"catalog", "section", "--jw-ids", strings.Repeat("1,", 100) + "1"},
		{"catalog", "section", "--course-jw-id", "0"}, {"catalog", "section", "--semester-jw-id", "2147483648"},
		{"catalog", "section", "match", " "}, {"catalog", "section", "match", "IS3003.01", "--semester-id", ""},
		{"catalog", "section", "match", "IS3003.01,IS3003.02"}, {"catalog", "section", "match", strings.Repeat("x", 65)},
		append([]string{"catalog", "section", "match"}, strings.Fields(strings.Repeat("IS3003.01 ", 501))...),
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
		{[]string{"catalog", "semester"}, "/api/catalog/semesters"},
		{[]string{"catalog", "semester", "ls", "-p", "1", "-L", "100"}, "/api/catalog/semesters?page=1&pageSize=100"},
		{[]string{"catalog", "semester", "list", "--limit", "1", "--page", "100"}, "/api/catalog/semesters?page=100&pageSize=1"},
		{[]string{"catalog", "section", "list", "--semester-jw-id", "461"}, "/api/catalog/sections?semesterJwId=461"},
		{[]string{"catalog", "section", "list", "--semester-id", "17"}, "/api/catalog/sections?semesterId=17"},
		{[]string{"catalog", "course", "get", "42", "--locale", " en-US "}, "/api/catalog/courses/42?locale=en-us"},
		{[]string{"catalog", "teacher", "get", "7", "--locale", "ZH-CN"}, "/api/catalog/teachers/7?locale=zh-cn"},
		{[]string{"catalog", "course", "ls", "--locale", "en-us", "--category-id", "2"}, "/api/catalog/courses?categoryId=2&locale=en-us"},
		{[]string{"catalog", "teacher", "--locale", "zh-cn", "-s", "张"}, "/api/catalog/teachers?locale=zh-cn&name=%E5%BC%A0"},
		{[]string{"catalog", "metadata"}, "/api/catalog/metadata"},
		{[]string{"catalog", "metadata", "--locale", "EN-US"}, "/api/catalog/metadata?locale=en-us"},
		{[]string{"catalog", "section", "get", "9"}, "/api/catalog/sections/9"},
		{[]string{"catalog", "section", "schedules", "08"}, "/api/catalog/sections/8/schedules"},
		{[]string{"catalog", "teacher", "show", "2147483647"}, "/api/catalog/teachers/2147483647"},
		{[]string{"catalog", "course", "list", "--education-level-id", "2", "--class-type-id", "3", "--category-id", "4", "--limit", "100", "--page", "100"}, "/api/catalog/courses?categoryId=4&classTypeId=3&educationLevelId=2&page=100&pageSize=100"},
		{[]string{"catalog", "section", "--ids", "1,2", "--course-id", "08", "--teacher-id", "9"}, "/api/catalog/sections?courseId=8&ids=1%2C2&teacherId=9"},
		{[]string{"catalog", "section", "list", "--jw-ids", " 01, 2 ", "--course-jw-id", "08", "--semester-jw-id", "9"}, "/api/catalog/sections?courseJwId=8&jwIds=1%2C2&semesterJwId=9"},
		{[]string{"catalog", "section", "--ids", " 2 ", "--jw-ids", "9002"}, "/api/catalog/sections?ids=2&jwIds=9002"},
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
				if strings.HasPrefix(normalized.Path, "/api/catalog/") && r.Header.Get("Authorization") != "" {
					t.Error("public lookup sent saved credentials")
				}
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

func TestCatalogDetailLinksKeepBothIDs(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const semester = `{"id":17,"jwId":461,"code":"2026FY1","nameCn":"2026秋季","startDate":"2026-09-01T00:00:00+08:00","endDate":"2027-01-10T23:59:59+08:00"}`
	const section = `{"id":23,"jwId":173702,"code":"ATMS4003.01","course":{"id":51,"jwId":143129,"namePrimary":"Python"},"semester":{"nameCn":"春季"},"campus":{"nameCn":"高新区","namePrimary":"Gaoxin Campus"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/catalog/semesters":
			_, _ = w.Write([]byte(`{"data":[` + semester + `],"total":1}`))
		case "GET /api/catalog/semesters/current":
			_, _ = w.Write([]byte(semester))
		case "GET /api/catalog/courses/143129":
			_, _ = w.Write([]byte(`{"id":51,"jwId":143129,"namePrimary":"Python","nameSecondary":"程序设计","educationLevel":{"nameCn":"本科生","namePrimary":"Undergraduate"},"sections":[` + section + `]}`))
		case "GET /api/catalog/teachers/73":
			_, _ = w.Write([]byte(`{"id":73,"department":{"nameCn":"数学","namePrimary":"Mathematics"},"teacherTitle":{"nameCn":"教授","namePrimary":"Professor"},"sections":[` + section + `]}`))
		case "GET /api/catalog/metadata":
			_, _ = w.Write([]byte(`{"campuses":[{"id":2,"nameCn":"高新区","namePrimary":"Gaoxin Campus"},{"id":7,"nameCn":"东校区"}]}`))
		case "GET /api/catalog/sections/173702":
			_, _ = w.Write([]byte(section))
		case "POST /api/catalog/sections/match-codes":
			var body struct {
				Codes      []string `json:"codes"`
				SemesterID string   `json:"semesterId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Codes) != 1 || body.Codes[0] != "ATMS4003.01" || body.SemesterID != "7" {
				t.Errorf("unexpected match request %+v, error %v", body, err)
			}
			_, _ = w.Write([]byte(`{"total":1,"sections":[` + section + `]}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	const related = "JW ID INTERNAL ID CODE"
	const row = "173702 23 ATMS4003.01"
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"course", "get", "143129"}, []string{"JW ID: 143129 Internal ID: 51", related, row, "Other name: 程序设计", "Level: Undergraduate", "Gaoxin Campus"}},
		{[]string{"teacher", "get", "73"}, []string{"ID: 73", related, row, "Department: Mathematics", "Title: Professor"}},
		{[]string{"metadata", "--locale", "en-us"}, []string{"Gaoxin Campus 2", "东校区 7"}},
		{[]string{"semester"}, []string{"JW ID INTERNAL ID", "461 17", "2026-09-01 2027-01-10"}},
		{[]string{"semester", "ls"}, []string{"JW ID INTERNAL ID", "461 17"}},
		{[]string{"semester", "current"}, []string{"JW ID: 461 Internal ID: 17", "Start: 2026-09-01"}},
		{[]string{"semester", "list", "--jq", ".data[] | [.jwId,.id,.startDate] | @csv"}, []string{`461,17,"2026-09-01"`}},
		{[]string{"semester", "current", "--jq", "[.id,.jwId,.endDate] | @csv"}, []string{`17,461,"2027-01-10"`}},
		{[]string{"section", "match", " ATMS4003.01 ", "--semester-id", "07"}, []string{related, row, "Python", "春季"}},
		{[]string{"section", "get", "173702"}, []string{"JW ID: 173702 Internal ID: 23", "Course JW ID: 143129"}},
		{[]string{"section", "get", "173702", "--jq", "[.jwId,.id,.course.jwId] | @csv"}, []string{"173702,23,143129"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			args := append([]string{"--server", server.URL, "--no-color", "catalog"}, tc.args...)
			got := specification.Execute(t, NewCmdRoot(), specification.Input{Arguments: args})
			if got.Err != nil {
				t.Fatal(got.Err)
			}
			text := strings.Join(strings.Fields(got.Output), " ")
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in %q", want, text)
				}
			}
		})
	}
}

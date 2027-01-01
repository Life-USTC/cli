package portal

import (
	"errors"
	"io"
	"strings"
	"testing"

	core "github.com/Life-USTC/client-core/school/portal"
)

func TestPortalResultTableFieldsMatchSchemas(t *testing.T) {
	for name, view := range resultViews {
		t.Run(name, func(t *testing.T) {
			op, ok := core.Lookup(name)
			if !ok {
				t.Fatal("no query for view")
			}
			contract, err := op.Schema()
			if err != nil {
				t.Fatal(err)
			}
			records := contract.Output
			if view.rows != "" {
				records = records.Properties[view.rows]
			}
			if records == nil || records.Items == nil {
				t.Fatal("view does not point to an array")
			}
			for _, field := range strings.Fields(view.columns) {
				_, keys, _ := strings.Cut(field, "=")
				for _, key := range strings.Split(keys, "|") {
					schema := records.Items
					for _, segment := range strings.Split(key, ".") {
						if schema != nil {
							schema = schema.Properties[segment]
						}
					}
					if schema == nil {
						t.Errorf("view field %q is absent from the row", key)
					}
				}
			}
		})
	}
}

func TestPortalResultViews(t *testing.T) {
	for _, tc := range []struct {
		op    string
		value any
		want  []string
	}{
		{"home.services", []core.HomeServiceGroup{{Name: "Campus", Services: []core.HomeService{{ID: 9007199254740993, Name: "Map\x1b[31m\x07\u202e guide"}}}}, []string{"Campus", "9007199254740993", "Map guide"}},
		{"home.search", core.HomeSearchResult{Items: []core.HomeService{{ID: 9007199254740993, Name: "Map guide"}}}, []string{"9007199254740993", "Map guide"}},
		{"home.services", []core.HomeServiceGroup{}, []string{"No results."}},
		{"bus.schedule", core.CampusBusSchedule{Directions: []core.BusScheduleDirection{
			{From: "East", Via: "Campus", To: "West", WorkdayTrips: []core.BusDeparture{{Time: "07:30"}}, HolidayTrips: []core.BusDeparture{{Time: "08:15"}}},
		}}, []string{"East", "West", "Campus", "Workday", "Holiday", "07:30", "08:15"}},
		{"teaching.lessons", []core.OfferedLesson{{ID: 11, Course: &core.CatalogCourse{English: "Algebra"}}}, []string{"11", "Algebra"}},
		{"young.active", core.YoungPage{Items: []core.YoungActivity{{ID: "a", Name: "Lecture", RegistrationEnd: "18:00"}}}, []string{"Lecture", "18:00"}},
		{"news.detail", core.NewsArticle{Title: "News", Text: "First paragraph.\n\nSecond paragraph."}, []string{"News", "First paragraph.\n\nSecond paragraph."}},
		{"my.todos", core.PersonalCount{Count: 0}, []string{"To-dos 0"}},
	} {
		t.Run(tc.op, func(t *testing.T) {
			var b strings.Builder
			if err := writeResult(&b, tc.op, tc.value); err != nil {
				t.Fatal(err)
			}
			for _, fragment := range tc.want {
				if !strings.Contains(b.String(), fragment) {
					t.Errorf("missing %q in output %q", fragment, b.String())
				}
			}
			if strings.ContainsAny(b.String(), "\a\x1b\u202e") {
				t.Fatalf("control characters in output %q", b.String())
			}
		})
	}
}

func TestPortalResultReportsOutputError(t *testing.T) {
	if err := writeResult(brokenViewWriter{}, "home.services", []core.HomeServiceGroup{}); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("got %v, want closed pipe", err)
	}
}

type brokenViewWriter struct{}

func (brokenViewWriter) Write(_ []byte) (int, error) { return 0, io.ErrClosedPipe }

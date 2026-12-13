package young_event

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestYoungEventFlagsMapToCanonicalPageSize(t *testing.T) {
	var opts listOpts
	cmd := &cobra.Command{}
	addListFlags(cmd, &opts)
	if err := cmd.ParseFlags([]string{"--active", "true", "--category", "系列项目", "--search", "robotics", "--page", "2", "--limit", "20"}); err != nil {
		t.Fatal(err)
	}
	params, err := buildListParams(opts)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"active": "true", "category": "系列项目", "search": "robotics", "page": "2", "pageSize": "20",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("params[%s] = %q, want %q", key, got, want)
		}
	}
	if len(params) != 5 {
		t.Fatalf("params = %#v", params)
	}
}

func TestYoungEventFlagsMapNewFilters(t *testing.T) {
	params, err := buildListParams(listOpts{
		organizerID: "org-1",
		dateFrom:    "2026-09-01",
		dateTo:      "2026-09-30",
		timeBasis:   "registration",
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"organizerId": "org-1", "dateFrom": "2026-09-01", "dateTo": "2026-09-30", "timeBasis": "registration",
	} {
		if got := params.Get(key); got != want {
			t.Errorf("params[%s] = %q, want %q", key, got, want)
		}
	}
}

func TestNormalizeActiveRejectsUnknownValue(t *testing.T) {
	if _, err := normalizeActive("yes"); err == nil {
		t.Fatal("normalizeActive accepted unknown value")
	}
}

func TestBuildListParamsRejectsNegativePagination(t *testing.T) {
	if _, err := buildListParams(listOpts{page: -1}); err == nil {
		t.Fatal("buildListParams accepted a negative page")
	}
	if _, err := buildListParams(listOpts{pageSize: -1}); err == nil {
		t.Fatal("buildListParams accepted a negative limit")
	}
}

func TestBuildListParamsRequiresDatePair(t *testing.T) {
	if _, err := buildListParams(listOpts{dateFrom: "2026-09-01"}); err == nil {
		t.Fatal("buildListParams accepted an unpaired date-from")
	}
}

func TestBuildListParamsSupportsUnknownDateFilter(t *testing.T) {
	params, err := buildListParams(listOpts{dateUnknown: "true"})
	if err != nil {
		t.Fatal(err)
	}
	if got := params.Get("dateUnknown"); got != "true" {
		t.Fatalf("dateUnknown = %q, want true", got)
	}
	if _, err := buildListParams(listOpts{dateUnknown: "true", dateFrom: "2026-09-01", dateTo: "2026-09-30"}); err == nil {
		t.Fatal("buildListParams accepted dateUnknown with date bounds")
	}
}

func TestBuildListParamsKeepsFalseDistinctFromAbsent(t *testing.T) {
	params, err := buildListParams(listOpts{active: " false ", dateUnknown: "false", search: " 科大 & club "})
	if err != nil {
		t.Fatal(err)
	}
	if len(params) != 3 || params.Get("active") != "false" || params.Get("dateUnknown") != "false" || params.Get("search") != "科大 & club" {
		t.Fatalf("params = %#v", params)
	}
	absent, err := buildListParams(listOpts{})
	if err != nil || len(absent) != 0 {
		t.Fatalf("absent filters = %#v, %v", absent, err)
	}
	if _, err := buildListParams(listOpts{dateUnknown: "false", dateFrom: "2026-09-01", dateTo: "2026-09-30"}); err == nil {
		t.Fatal("CLI accepted explicit dateUnknown=false with date bounds")
	}
}

func TestEventWindowUsesCampusDates(t *testing.T) {
	const (
		begin = "2026-12-20T15:30:00Z"
		end   = "2026-12-21T00:30:00+08:00"
	)
	for _, tc := range []struct {
		start, end any
		want       string
	}{
		{begin, "2026-12-20T15:55:00Z", "2026-12-20 23:30–23:55"},
		{begin, end, "2026-12-20 23:30–2026-12-21 00:30"},
		{begin, "2026-12-20T16:00:00Z", "2026-12-20 23:30–2026-12-21 00:00"},
		{begin, nil, "Starts 2026-12-20 23:30"},
		{nil, end, "Ends 2026-12-21 00:30"},
		{nil, nil, ""},
	} {
		if got := eventWindow(tc.start, tc.end); got != tc.want {
			t.Errorf("eventWindow(%v, %v) = %q, want %q", tc.start, tc.end, got, tc.want)
		}
	}
}

func TestEventListRowUsesPublishedUnitAndKeepsSourceFields(t *testing.T) {
	event := map[string]any{"department": "旧院系", "isActive": false, "sourceMissing": true}
	row := eventListRow(event, "activity")
	if row["unit"] != "旧院系" || row["activity"] != "Unknown" || row["sourceList"] != "Missing" {
		t.Fatalf("unexpected legacy row: %v", row)
	}
	event["organizingUnit"] = map[string]any{"sourceId": "current", "name": nil}
	row = eventListRow(event, "signup")
	if row["unit"] != nil || row["signup"] != "Unknown" || row["activity"] != "" {
		t.Fatalf("unexpected row for an unnamed unit: %v", row)
	}
	if _, ok := event["sourceList"]; ok || len(event) != 4 {
		t.Fatalf("presentation fields leaked into the source: %v", event)
	}
}

func TestYoungDetailDisplayKeepsRawPayloadAndKnownZero(t *testing.T) {
	raw := map[string]any{"description": "<p>First &amp; second</p><p>Next</p>", "allowedAttachmentTypes": []any{"pdf", "docx"}, "tagIds": []any{}, "requiresSignupInfo": false, "appliedCount": 0}
	shown := youngDetailDisplay(raw).(map[string]any)
	if shown["description"] != "First & second\nNext" {
		t.Fatalf("description: %q", shown["description"])
	}
	if shown["allowedAttachmentTypes"] != "pdf, docx" || shown["tagIds"] != "" {
		t.Fatal(shown)
	}
	if shown["requiresSignupInfo"] != false || shown["appliedCount"] != 0 {
		t.Fatal("lost false or zero")
	}
	if raw["description"] != "<p>First &amp; second</p><p>Next</p>" {
		t.Fatal("mutated raw payload")
	}
}

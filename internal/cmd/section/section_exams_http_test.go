package section

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestSectionViewShowsPublishedExamTimes(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/catalog/sections/910002" || r.URL.Query().Encode() != "locale=en-us" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected public section request %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jwId":910002,"course":{"namePrimary":"Physics"},"exams":[
  {"id":802,"examDate":"2027-01-07T16:00:00Z","startTime":2300,"endTime":100,"examMode":"笔试",
   "examRooms":[{"room":"DEMO-101"},{"room":"DEMO-1"}]},
  {"id":803,"examDate":"2027-01-07T16:00:00Z","startTime":0,"endTime":null,"examRooms":[]},
  {"id":804,"examDate":"2027-01-07T16:00:00Z","startTime":null,"endTime":1430,"examRooms":[]}
]}`)
	}))
	defer server.Close()

	args := []string{"910002", "--locale", "en-us"}
	text := specification.Execute(t, newCmdView(), specification.Input{ServerURL: server.URL, Arguments: args, Format: "table"})
	if text.Err != nil {
		t.Fatal(text.Err)
	}
	for _, want := range []string{"Exams", "2027-01-08", "23:00–01:00 (+1)", "00:00–…", "…–14:30", "DEMO-101, DEMO-1", "笔试"} {
		if !strings.Contains(text.Output, want) {
			t.Errorf("missing %q in %q", want, text.Output)
		}
	}

	wire := specification.Execute(t, newCmdView(), specification.Input{ServerURL: server.URL, Arguments: args, Format: "json"})
	var detail struct {
		Exams []struct {
			ExamDate           string
			StartTime, EndTime *int
		}
	}
	if wire.Err != nil || json.Unmarshal([]byte(wire.Output), &detail) != nil || len(detail.Exams) != 3 {
		t.Fatalf("unexpected section JSON %q, error %v", wire.Output, wire.Err)
	}
	if exam := detail.Exams[0]; exam.ExamDate != "2027-01-07T16:00:00Z" || exam.EndTime == nil || *exam.EndTime != 100 || detail.Exams[1].EndTime != nil {
		t.Fatalf("changed exam wire fields: %#v", detail.Exams)
	}
	if requests.Load() != 2 {
		t.Fatalf("got %d section requests for two views", requests.Load())
	}
}

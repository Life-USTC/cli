package root

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

const savedRoute = `{"preference":{"preferredOriginCampusId":1,"preferredDestinationCampusId":2,"showDepartedTrips":true}}`

type preferenceRequests struct {
	reads  int
	writes []string
}

func setBusPreferences(t *testing.T, saved, reply string, args ...string) (specification.Observation, preferenceRequests) {
	t.Helper()
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	var calls preferenceRequests
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/workspace/bus-preferences" {
			t.Errorf("unexpected route %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			calls.reads++
			_, _ = io.WriteString(w, saved)
		case http.MethodPost:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			calls.writes = append(calls.writes, string(body))
			if reply == "" {
				_, _ = io.WriteString(w, `{"preference":`+string(body)+"}")
				return
			}
			_, _ = io.WriteString(w, reply)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	t.Cleanup(server.Close)
	saveTestCredentials(t, server.URL)
	got := specification.Execute(t, NewCmdRoot(), specification.Input{
		Arguments: append([]string{"workspace", "bus-preferences", "set", "--server", server.URL}, args...),
	})
	server.Close()
	return got, calls
}

func preferenceObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var preference map[string]any
	if err := json.Unmarshal([]byte(raw), &preference); err != nil {
		t.Fatalf("invalid preferences %q: %v", raw, err)
	}
	return preference
}

func TestBusPreferenceUpdatesPreserveOmittedFields(t *testing.T) {
	for _, test := range []struct {
		args  []string
		reads int
		want  string
	}{
		{[]string{"--raw-json", `{"showDepartedTrips":false}`}, 1, `{"preferredOriginCampusId":1,"preferredDestinationCampusId":2,"showDepartedTrips":false}`},
		{[]string{"--show-departed=false"}, 1, `{"preferredOriginCampusId":1,"preferredDestinationCampusId":2,"showDepartedTrips":false}`},
		{[]string{"--raw-json", `{"preferredDestinationCampusId":null}`}, 1, `{"preferredOriginCampusId":1,"preferredDestinationCampusId":null,"showDepartedTrips":true}`},
		{[]string{"--origin", "4"}, 1, `{"preferredOriginCampusId":4,"preferredDestinationCampusId":2,"showDepartedTrips":true}`},
		{[]string{"--origin", "2", "--destination", "3", "--show-departed=false"}, 0, `{"preferredOriginCampusId":2,"preferredDestinationCampusId":3,"showDepartedTrips":false}`},
		{[]string{"--raw-json", `{"preferredOriginCampusId":null,"preferredDestinationCampusId":null,"showDepartedTrips":false}`}, 0, `{"preferredOriginCampusId":null,"preferredDestinationCampusId":null,"showDepartedTrips":false}`},
	} {
		got, calls := setBusPreferences(t, savedRoute, "", append(test.args, "--json")...)
		if got.Err != nil || calls.reads != test.reads || len(calls.writes) != 1 {
			t.Fatalf("%q: %+v, calls=%+v", test.args, got, calls)
		}
		want := preferenceObject(t, test.want)
		body := preferenceObject(t, calls.writes[0])
		result := preferenceObject(t, got.Output)
		if !reflect.DeepEqual(want, body) || !reflect.DeepEqual(want, result) {
			t.Errorf("%q: request %q, result %q, want %q", test.args, calls.writes, got.Output, test.want)
		}
	}
	got, calls := setBusPreferences(t, savedRoute, "", "--destination", "3", "--jq", ".preferredDestinationCampusId")
	if got.Err != nil || got.Output != "3\n" || calls.reads != 1 || len(calls.writes) != 1 {
		t.Fatalf("filtered saved preference: %+v, calls=%+v", got, calls)
	}
}

func TestBusPreferenceInvalidInputMakesNoRequests(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--origin", "0"}, {"--destination", "-1"}, {"--origin", "2", "extra"},
		{"--raw-json", ""}, {"--raw-json", "{}"}, {"--raw-json", `{"preferredOriginCampusId":0}`},
		{"--raw-json", `{"showDepartedTrips":null}`},
		{"--raw-json", `{"showDepartedTrips":true,"showDepartedTrips":false}`},
		{"--raw-json", `{"showDepartedTrips":false}`, "--destination", "3"},
	} {
		got, calls := setBusPreferences(t, savedRoute, "", args...)
		if got.Err == nil || got.Output != "" || calls.reads != 0 || len(calls.writes) != 0 {
			t.Errorf("%q sent a request or reported success: %+v, calls=%+v", args, got, calls)
		}
	}
}

func TestBusPreferencesRequireCompleteReadAndConfirmedWrite(t *testing.T) {
	for _, body := range []string{
		"{}", `{"preference":null}`, `{"preference":{"showDepartedTrips":false}}`,
		`{"preference":{"preferredOriginCampusId":null,"preferredDestinationCampusId":null,"showDepartedTrips":null}}`,
		`{"preference":{"preferredOriginCampusId":null,"preferredDestinationCampusId":null}}`,
		`{"preference":{"preferredOriginCampusId":1,"preferredDestinationCampusId":-1,"showDepartedTrips":true}}`,
	} {
		got, calls := setBusPreferences(t, body, "", "--destination", "3", "--json")
		if got.Err == nil || got.Output != "" || calls.reads != 1 || len(calls.writes) != 0 || !strings.Contains(got.Err.Error(), "No changes sent") {
			t.Errorf("read %q: %+v, calls=%+v", body, got, calls)
		}
	}
	for _, body := range []string{"{}", "null", savedRoute} {
		got, calls := setBusPreferences(t, savedRoute, body, "--destination", "3", "--json")
		if got.Err == nil || got.Output != "" || calls.reads != 1 || len(calls.writes) != 1 || !strings.Contains(got.Err.Error(), "bus-preferences get") {
			t.Errorf("write %q: %+v, calls=%+v", body, got, calls)
		}
	}
}

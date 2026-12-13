package weather

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/specification"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

func TestFetchWeatherUsesCanonicalLocationKey(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("locationKey"); got != "ustc-gaoxin" {
			t.Errorf("locationKey = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"location":{"key":"ustc-gaoxin","name":"Gaoxin"},"fetchedAt":"2026-01-01T00:00:00Z","providers":[],"current":{"temperature":1},"daily":[],"hourly":[],"alerts":[],"extensions":{}}`)
	}))
	defer server.Close()
	client, err := api.NewTypedClient(server.URL, false)
	if err != nil {
		t.Fatal(err)
	}
	key := openapi.CatalogWeatherGetParamsLocationKey("ustc-gaoxin")
	data, err := fetchWeather(t.Context(), client, &openapi.CatalogWeatherGetParams{LocationKey: &key})
	if err != nil {
		t.Fatal(err)
	}
	if got := data.(map[string]any)["location"].(map[string]any)["key"]; got != "ustc-gaoxin" {
		t.Fatalf("location key = %#v", got)
	}
}

func TestWeatherCommandPreservesObservationsAndAlerts(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const response = `{
		"location":{"key":"ustc-main","name":"Main campus","adcode":"340100"},
		"fetchedAt":"2026-12-31T16:05:00Z","providers":["amap","open-meteo"],
		"current":{"source":"amap","observedAt":"2026-12-31T15:55:00Z","temperature":0,
			"feelsLike":-1.5,"humidity":0,"condition":{"text":"Clear","icon":"wmo-0"}},
		"alerts":[{"title":"Campus exercise","level":"Blue","content":"Sample notice","issuedAt":"2026-12-31T16:02:00Z"}],
		"daily":[{"date":"2027-01-01","temperatureLow":-4,"temperatureHigh":0}],
		"hourly":[],"extensions":{}
	}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/catalog/weather?locationKey=ustc-main" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	run := func(format string) string {
		t.Helper()
		result := specification.Execute(t, NewCmdWeather(), specification.Input{ServerURL: server.URL, Format: format})
		if result.Err != nil {
			t.Fatal(result.Err)
		}
		return result.Output
	}
	reply := run("table")
	for _, fact := range []string{"UTC+8", "Observed", "2026-12-31 23:55", "Fetched", "2027-01-01 00:05",
		"amap", "open-meteo", "0°C", "-1.5°C", "0%", "Campus exercise", "Blue", "Sample notice", "2027-01-01 00:02"} {
		if !strings.Contains(reply, fact) {
			t.Errorf("missing %q in %q", fact, reply)
		}
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(run("json")), &raw); err != nil {
		t.Fatal(err)
	}
	current := raw["current"].(map[string]any)
	if current["observedAt"] != "2026-12-31T15:55:00Z" || current["temperature"] != 0.0 || current["humidity"] != 0.0 {
		t.Fatalf("machine values changed: %#v", raw)
	}
}

func TestForecastOnlyKeepsTheDateAndFullCondition(t *testing.T) {
	condition := strings.Repeat("Strong winds, ", 12) + "then clear"
	raw := map[string]any{
		"current": map[string]any{"temperature": nil, "condition": map[string]any{"text": "未知"}},
		"daily": []any{map[string]any{"date": "2027-01-02", "temperatureLow": 0.0, "temperatureHigh": 4.5,
			"condition": map[string]any{"text": condition}}},
	}
	result := specification.Capture(t, "table", func() error { return render(raw) })
	if result.Err != nil || !strings.Contains(result.Output, "No reading") || strings.Contains(result.Output, "Observed") ||
		!strings.Contains(result.Output, "2027-01-02") || !strings.Contains(result.Output, condition) || !strings.Contains(result.Output, "4.5") {
		t.Fatalf("forecast-only output = %q, error = %v", result.Output, result.Err)
	}
}

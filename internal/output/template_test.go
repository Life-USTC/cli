package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestTemplateProjectionAndPrivacy(t *testing.T) {
	prior := Current
	t.Cleanup(func() { Current = prior })
	for _, input := range []string{
		`{"list":{"items":[{"n":18446744073709551615,"name":"lesson","note":"private"}]}}`,
		`[{"n":18446744073709551615,"name":"lesson","note":"private"}]`,
	} {
		Current = &Opts{Format: "table", ItemPath: "list.items", Fields: []string{"n", "name"}, Template: `{{range .}}{{.n}} {{.name}}{{end}}`}
		if err := Current.Prepare(); err != nil {
			t.Fatal(err)
		}
		var result bytes.Buffer
		if err := JSONTo(&result, json.RawMessage(input)); err != nil || result.String() != "18446744073709551615 lesson" {
			t.Fatalf("result %q, err %v", result.String(), err)
		}
	}
	Current = &Opts{Format: "table", Template: `{{.note}}{{.missing}}`}
	var result bytes.Buffer
	err := JSONTo(&result, map[string]any{"note": "private"})
	if err == nil || result.Len() != 0 || strings.Contains(err.Error(), "private") {
		t.Fatal("failed template leaked output or silently succeeded")
	}
}

func TestItemSelectionChecksResponseShape(t *testing.T) {
	prior := Current
	t.Cleanup(func() { Current = prior })
	Current = &Opts{Format: "json", Fields: []string{"name"}, ItemPath: "items", JQ: ".[].name"}
	for _, value := range []string{`{"missing":[]}`, `{"items":"not a list"}`, `{"items":{}}`} {
		var result bytes.Buffer
		if err := JSONTo(&result, json.RawMessage(value)); err == nil || result.Len() > 0 {
			t.Fatalf("invalid envelope accepted: %s", value)
		}
	}
	var result bytes.Buffer
	if err := JSONTo(&result, json.RawMessage(`{"items":[{"name":"a","other":"b"}]}`)); err != nil || result.String() != "a\n" {
		t.Fatalf("result %q, err %v", result.String(), err)
	}
}

package data

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestCollectorProtocol(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		output  string
		wantErr string
	}{
		{
			name:   "request",
			input:  `{"operation":"catalog.semesters","arguments":null,"decision":false}`,
			output: `{"method":"GET","url":"https://catalog.ustc.edu.cn/api/teach/semester/list"}`,
		},
		{
			name:   "decision",
			input:  `{"operation":"young.event_page","arguments":{"list":"active","page_size":1,"payload":{"success":true,"result":{"total":1,"records":[{"id":"example"}]}}},"decision":true}`,
			output: `{"total":1,"ids":["example"],"done":true}`,
		},
		{
			name:   "type error",
			input:  `{"operation":"young.event_page","arguments":{"list":"active","page_size":1,"payload":{"success":true,"result":{"total":"invalid","records":[{"id":"example"}]}}},"decision":true}`,
			output: `{"error":"Young endpoint returned an invalid total","error_kind":"type"}`,
		},
		{
			name:   "service error",
			input:  `{"operation":"young.event_page","arguments":{"list":"active","page_size":1,"payload":{"success":false,"message":"fixture unavailable"}},"decision":true}`,
			output: `{"error":"Young endpoint active failed: fixture unavailable","error_kind":"service"}`,
		},
		{
			name:   "value error",
			input:  `{"operation":"does-not-exist"}`,
			output: `{"error":"unknown collector operation","error_kind":"value"}`,
		},
		{
			name:    "invalid input",
			input:   `{"operation":`,
			wantErr: "invalid collector input",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			cmd := NewCmdData()
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			cmd.SetIn(strings.NewReader(tt.input))
			cmd.SetOut(&stdout)
			cmd.SetArgs([]string{"collector"})
			err := cmd.Execute()
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr || stdout.Len() != 0 {
					t.Fatalf("got output %q, error %v", stdout.String(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := stdout.String(); got != tt.output+"\n" {
				t.Fatalf("got %q, want %q followed by a newline", got, tt.output)
			}
		})
	}
}

func TestCollectorRejectsOutputFilters(t *testing.T) {
	var stdout bytes.Buffer
	root := &cobra.Command{Use: "life-ustc", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().StringP("jq", "q", "", "test jq filter")
	root.AddCommand(NewCmdData())
	root.SetArgs([]string{"data", "collector", "--jq", ".method"})
	root.SetIn(strings.NewReader(`{"operation":"catalog.semesters"}`))
	root.SetOut(&stdout)
	err := root.Execute()
	if err == nil || err.Error() != "data collector uses a fixed JSON format" || stdout.Len() != 0 {
		t.Fatalf("got output %q, error %v", stdout.String(), err)
	}
}

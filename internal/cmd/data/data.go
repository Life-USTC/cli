// Package data exposes the file and pipe interfaces used by data collectors.
package data

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/Life-USTC/client-core/school/collector"
	"github.com/spf13/cobra"
)

// NewCmdData adds the commands used by campus data pipelines.
func NewCmdData() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "data",
		Short: "Work with campus data collection",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "collector",
		Short: "Describe campus requests and validate responses over a JSON pipe",
		Long: `Read one JSON object from stdin with operation, optional arguments, and
optional decision. By default the command prints an HTTP request description.
Set decision to true to inspect a response supplied by the caller.

The caller runs the HTTP request. This command emits the collector protocol's
fixed JSON format. Operation errors use the error and error_kind fields with
exit status 0. Invalid JSON input exits with a nonzero status.`,
		Example: `  printf '%s\n' '{"operation":"catalog.semesters"}' | life-ustc data collector`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			for _, flag := range []string{"format", "json", "jq", "fields", "template"} {
				if cmd.Flags().Changed(flag) {
					return errors.New("data collector uses a fixed JSON format")
				}
			}
			return runCollector(cmd.InOrStdin(), cmd.OutOrStdout())
		},
	})
	return cmd
}

func runCollector(input io.Reader, output io.Writer) error {
	var call struct {
		Operation string          `json:"operation"`
		Arguments json.RawMessage `json:"arguments"`
		Decision  bool            `json:"decision"`
	}
	if err := json.NewDecoder(input).Decode(&call); err != nil {
		return errors.New("invalid collector input")
	}

	var response any
	var err error
	if call.Decision {
		response, err = collector.Decide(call.Operation, call.Arguments)
	} else {
		response, err = collector.Build(call.Operation, call.Arguments)
	}
	if err != nil {
		response = struct {
			Error string `json:"error"`
			Kind  string `json:"error_kind"`
		}{Error: err.Error(), Kind: collector.ErrorKind(err)}
	}
	if err := json.NewEncoder(output).Encode(response); err != nil {
		return errors.New("could not write collector output")
	}
	return nil
}

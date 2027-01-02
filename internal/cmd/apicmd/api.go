package apicmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/output"
)

var knownAPIPaths = generatedAPIPaths

func NewCmdAPI() *cobra.Command {
	var (
		method    string
		headers   []string
		rawFields []string
		fields    []string
		inputFile string
		include   bool
	)

	cmd := &cobra.Command{
		Use:   "api <path>",
		Short: "Make a raw API request",
		Long: `Make a raw request against the Life@USTC API.

Paths are relative to /api. Supplying fields or an input file selects POST
unless you specify a method with --method. For GET and DELETE, fields
append to the query string already in the path.`,
		Example: `  # Fetch the current semester
  life-ustc api catalog/semesters/current

  # Search one campus and print matching section codes
  life-ustc api -X GET 'catalog/sections?campusId=22' -f search=计算机视觉 --jq '.data[].code'

  # Create a todo with form-like fields
  life-ustc api workspace/todos -F title='Write report' -F priority=high

  # Send an exact JSON body from a file
  life-ustc api -X POST workspace/todos --input ./todo.json`,
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeAPIPaths,
		RunE: func(cmd *cobra.Command, args []string) error {
			if include && output.IsJSON() {
				return fmt.Errorf("--include cannot be combined with --json or --jq")
			}

			if strings.TrimSpace(args[0]) == "" {
				return fmt.Errorf("API path cannot be blank")
			}
			if cmd.Flags().Changed("input") && strings.TrimSpace(inputFile) == "" {
				return fmt.Errorf("--input cannot be blank")
			}

			if inputFile != "" && (len(fields) > 0 || len(rawFields) > 0) {
				return fmt.Errorf("--input cannot be combined with --field or --raw-field")
			}

			requestMethod := strings.ToUpper(strings.TrimSpace(method))
			if requestMethod == "" {
				if cmd.Flags().Changed("method") {
					return fmt.Errorf("--method cannot be blank. Use -X GET for query fields")
				}
				if inputFile != "" || len(fields) > 0 || len(rawFields) > 0 {
					requestMethod = http.MethodPost
				} else {
					requestMethod = http.MethodGet
				}
			}

			params := url.Values{}
			var (
				body        io.Reader
				contentType string
			)

			if inputFile != "" {
				payload, err := readInputFile(inputFile)
				if err != nil {
					return err
				}
				body = bytes.NewReader(payload)
				contentType = "application/json"
			} else if len(fields) > 0 || len(rawFields) > 0 {
				values, err := buildFields(fields, rawFields)
				if err != nil {
					return err
				}
				if requestMethod == http.MethodGet || requestMethod == http.MethodDelete {
					for key, value := range values {
						params.Set(key, fmt.Sprint(value))
					}
				} else {
					payload, err := json.Marshal(values)
					if err != nil {
						return err
					}
					body = bytes.NewReader(payload)
					contentType = "application/json"
				}
			}

			extraHeaders, err := parseHeaders(headers)
			if err != nil {
				return err
			}
			if ct := extraHeaders.Get("Content-Type"); ct != "" {
				contentType = ct
				extraHeaders.Del("Content-Type")
			}

			client, err := api.NewClient(cmdutil.ServerFromCmd(cmd), false)
			if err != nil {
				return err
			}
			resp, err := client.DoRaw(cmd.Context(), requestMethod, normalizeAPIPath(args[0]), params, body, contentType, extraHeaders)
			if err != nil {
				return err
			}
			if include {
				_, _ = fmt.Fprintf(output.Writer(), "HTTP %d %s\n", resp.StatusCode, http.StatusText(resp.StatusCode))
				for key, values := range resp.Header {
					_, _ = fmt.Fprintf(output.Writer(), "%s: %s\n", key, strings.Join(values, ", "))
				}
				_, _ = fmt.Fprintln(output.Writer())
			}

			bodyBytes, contentType, err := api.ReadResponse(resp, err)
			if err != nil {
				return err
			}

			if len(bodyBytes) == 0 {
				return nil
			}

			if api.IsJSONContentType(contentType) {
				// Keep integers intact for field selection and jq. Other API
				// callers depend on their existing decoded response types.
				var decoded any
				decoder := json.NewDecoder(bytes.NewReader(bodyBytes))
				decoder.UseNumber()
				if decoder.Decode(&decoded) != nil || decoder.Decode(new(any)) != io.EOF {
					decoded = string(bodyBytes)
				}
				return output.JSON(decoded)
			}

			_, err = fmt.Fprintln(output.Writer(), string(bodyBytes))
			return err
		},
	}

	cmd.Flags().StringVarP(&method, "method", "X", "", "HTTP method to use (default: GET, or POST when fields/input are provided)")
	_ = cmd.RegisterFlagCompletionFunc("method", cmdutil.CompleteChoices([]string{
		cobra.CompletionWithDesc(http.MethodGet, "Fetch a resource"),
		cobra.CompletionWithDesc(http.MethodPost, "Create or invoke an action"),
		cobra.CompletionWithDesc(http.MethodPut, "Replace a resource"),
		cobra.CompletionWithDesc(http.MethodPatch, "Partially update a resource"),
		cobra.CompletionWithDesc(http.MethodDelete, "Delete a resource"),
	}))
	cmd.Flags().StringArrayVarP(&headers, "header", "H", nil, "Add an HTTP header in 'Key: Value' form")
	cmd.Flags().StringArrayVarP(&rawFields, "raw-field", "f", nil, "Add a string parameter in key=value form")
	cmd.Flags().StringArrayVarP(&fields, "field", "F", nil, "Add a typed parameter in key=value form")
	cmd.Flags().StringVar(&inputFile, "input", "", "Read the request body from a file ('-' for stdin)")
	_ = cmd.MarkFlagFilename("input")
	cmd.Flags().BoolVarP(&include, "include", "i", false, "Print response status and headers before the body")

	return cmd
}

func completeAPIPaths(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) != 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	// Keep the spelling the user started (catalog/…, api/catalog/… or /api/catalog/…).
	trim := "/api/"
	if strings.HasPrefix(toComplete, "/") {
		trim = ""
	} else if toComplete == "api" || strings.HasPrefix(toComplete, "api/") {
		trim = "/"
	}
	var completions []string
	for _, path := range knownAPIPaths {
		candidate := strings.TrimPrefix(path, trim)
		if strings.HasPrefix(candidate, toComplete) {
			completions = append(completions, candidate)
		}
	}
	if len(completions) == 0 {
		completions = cobra.AppendActiveHelp(completions, "Use a full path like '/api/catalog/courses' or a relative path like 'catalog/courses'.")
	}
	return completions, cobra.ShellCompDirectiveNoFileComp
}

func normalizeAPIPath(path string) string {
	if strings.HasPrefix(path, "/") {
		return path
	}
	if strings.HasPrefix(path, "api/") {
		return "/" + path
	}
	return "/api/" + path
}

func buildFields(typedFields, rawFields []string) (map[string]any, error) {
	values := make(map[string]any, len(typedFields)+len(rawFields))
	for _, raw := range rawFields {
		key, value, err := splitField(raw)
		if err != nil {
			return nil, err
		}
		values[key] = value
	}
	for _, raw := range typedFields {
		key, value, err := splitField(raw)
		if err != nil {
			return nil, err
		}
		parsed, err := parseTypedValue(value)
		if err != nil {
			return nil, err
		}
		values[key] = parsed
	}
	return values, nil
}

func splitField(raw string) (string, string, error) {
	key, value, ok := strings.Cut(raw, "=")
	if !ok || strings.TrimSpace(key) == "" {
		return "", "", fmt.Errorf("invalid field %q: expected key=value", raw)
	}
	return strings.TrimSpace(key), value, nil
}

func parseTypedValue(raw string) (any, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}

	if strings.HasPrefix(raw, "@") {
		payload, err := readInputFile(strings.TrimPrefix(raw, "@"))
		if err != nil {
			return nil, err
		}
		return string(payload), nil
	}

	if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return i, nil
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		return f, nil
	}
	return raw, nil
}

func readInputFile(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func parseHeaders(values []string) (http.Header, error) {
	headers := make(http.Header)
	for _, raw := range values {
		key, value, ok := strings.Cut(raw, ":")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("invalid header %q: expected 'Key: Value'", raw)
		}
		headers.Add(strings.TrimSpace(key), strings.TrimSpace(value))
	}
	return headers, nil
}

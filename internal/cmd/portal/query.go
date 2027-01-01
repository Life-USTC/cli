package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Life-USTC/CLI/internal/output"
	api "github.com/Life-USTC/client-core/school/portal"
	"github.com/spf13/cobra"
)

// Core defines input types and required fields. Only flag spelling, help and
// example values are presentation decisions.
type option struct{ flag, usage, example string }

var options = map[string]option{
	"id":         {"id", "Record ID from the list command", "1"},
	"semesterId": {"semester-id", "Semester ID from this topic's semesters command", "123"},
	"date":       {"date", "Campus date (YYYY-MM-DD)", "2027-03-15"},
	"page":       {"page", "Page number, starting at 1", "1"},
	"pageSize":   {"limit", "Items per page", "5"},
	"keyword":    {"keyword", "Search text", "班车"},
	"categoryId": {"category-id", "Category ID from faq categories", "1"},
	"tagId":      {"tag-id", "Tag ID from ai tags", "1"},
	"name":       {"name", "Teacher name", "张"},
	"research":   {"research", "Research area", "数学"},
	"zoneNum":    {"zone-count", "Number of learning zones", "2"},
	"courseNum":  {"course-count", "Courses per zone", "5"},
}

func identityFlag(cmd *cobra.Command, role *string) {
	cmd.Flags().StringVar(role, "identity", "", "Use undergraduate or graduate for this call only")
	_ = cmd.RegisterFlagCompletionFunc("identity", func(_ *cobra.Command, _ []string, word string) ([]string, cobra.ShellCompDirective) {
		var result []string
		for _, role := range []string{"undergraduate", "graduate"} {
			if strings.HasPrefix(role, word) {
				result = append(result, role)
			}
		}
		return result, cobra.ShellCompDirectiveNoFileComp
	})
}

func newQuery(topic string, a action, c api.Contract) *cobra.Command {
	cmd := &cobra.Command{Use: a.verb, Short: c.Description, Args: cobra.NoArgs, ValidArgsFunction: cobra.NoFileCompletions, Annotations: annotations(fields(c))}
	cmd.Annotations["portalOperation"] = a.operation
	if c.Output.Items != nil {
		cmd.Annotations["jsonArray"] = "true"
	}
	cmd.Example = "  life-ustc portal " + topic + " " + a.verb
	if a.verb == "list" {
		cmd.Aliases = []string{"ls"}
	}
	if a.verb == "view" {
		cmd.Aliases = []string{"get"}
	}
	var role string
	if !publicQuery(a.operation) {
		identityFlag(cmd, &role)
	}
	keys := slices.Sorted(maps.Keys(c.Input.Properties))
	for _, key := range keys {
		opt := options[key]
		if opt.flag == "" {
			panic("missing CLI option for " + key)
		}
		switch c.Input.Properties[key].Type {
		case "string":
			cmd.Flags().String(opt.flag, "", opt.usage)
		case "integer":
			cmd.Flags().Int(opt.flag, 0, opt.usage)
			// Omitted parameters use the service default. Zero is not valid.
			cmd.Flags().Lookup(opt.flag).DefValue = ""
		default:
			panic("unsupported CLI flag type for " + key)
		}
		if slices.Contains(c.Input.Required, key) {
			_ = cmd.MarkFlagRequired(opt.flag)
			cmd.Example += " --" + opt.flag + " " + opt.example
		}
		if key == "date" {
			_ = cmd.RegisterFlagCompletionFunc(opt.flag, func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
				now := time.Now().In(time.FixedZone("CST", 8*3600))
				return []string{now.Format(time.DateOnly) + "\t今天", now.AddDate(0, 0, 1).Format(time.DateOnly) + "\t明天"}, cobra.ShellCompDirectiveNoFileComp
			})
		} else {
			_ = cmd.RegisterFlagCompletionFunc(opt.flag, cobra.NoFileCompletions)
		}
	}
	cmd.Example += " --json"
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		input := make(map[string]any)
		for _, key := range keys {
			flag := options[key].flag
			if !cmd.Flags().Changed(flag) {
				continue
			}
			if c.Input.Properties[key].Type == "integer" {
				number, err := cmd.Flags().GetInt(flag)
				if err != nil || number < 1 {
					return fmt.Errorf("--%s must be a positive integer", flag)
				}
				input[key] = number
			} else {
				value, _ := cmd.Flags().GetString(flag)
				if strings.TrimSpace(value) == "" {
					return fmt.Errorf("--%s cannot be empty", flag)
				}
				if key == "date" {
					if _, err := time.Parse(time.DateOnly, value); err != nil {
						return errors.New("--date must be a valid date in YYYY-MM-DD format")
					}
				}
				input[key] = value
			}
		}
		body, err := json.Marshal(input)
		if err != nil {
			return err
		}
		return runQuery(cmd, c, role, body, false)
	}
	return cmd
}

func runQuery(cmd *cobra.Command, c api.Contract, role string, input []byte, raw bool) error {
	// The raw API picks its operation at runtime. The root validates all
	// commands with static field metadata before their handler runs.
	if raw && len(output.Current.Fields) > 0 {
		allowed := fields(c)
		for _, key := range output.Current.Fields {
			if !slices.Contains(allowed, key) {
				return fmt.Errorf("unknown JSON field %q for %s. Available fields: %s", key, c.Name, strings.Join(allowed, ", "))
			}
		}
	}
	client, err := queryClient(cmd.Context(), c.Name, role)
	if err != nil {
		return err
	}
	value, err := client.Call(cmd.Context(), c.Name, input)
	if err != nil {
		return err
	}
	if raw || output.IsJSON() {
		return output.JSONTo(cmd.OutOrStdout(), value)
	}
	return writeResult(cmd.OutOrStdout(), c.Name, value)
}

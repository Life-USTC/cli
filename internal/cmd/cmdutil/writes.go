package cmdutil

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/output"
)

// CanPrompt excludes script output even when the command runs in a terminal.
func CanPrompt() bool {
	return !output.IsJSON() && IsInteractive()
}

func ConfirmDelete(label string, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	if !CanPrompt() {
		return false, fmt.Errorf("deleting in non-interactive mode requires --yes")
	}
	answer, err := PromptText("Delete " + label + "? (y/N)")
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(answer, "y") {
		output.Warning("Cancelled.")
		return false, nil
	}
	return true, nil
}

// WriteResult runs after the mutation. A display failure does not undo the write.
func WriteResult(data any, message string) error {
	if !output.IsJSON() {
		output.Success(message)
		return nil
	}
	return writeJSONResult(data)
}

func writeJSONResult(data any) error {
	if err := output.JSON(data); err != nil {
		return fmt.Errorf("could not display the returned result (%w). Verify the saved change before retrying", err)
	}
	return nil
}

// ValidateClearFlag requires an explicit --clear-<name> to remove a value.
func ValidateClearFlag(cmd *cobra.Command, name, value string, clear bool) error {
	if !cmd.Flags().Changed(name) {
		return nil
	}
	if clear {
		return fmt.Errorf("--%s and --clear-%s cannot be used together", name, name)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("--%s cannot be blank (use --clear-%s to remove it)", name, name)
	}
	return nil
}

func ValidateBatchIDs(ids []string, resource string, maxCount int) error {
	if len(ids) < 1 || len(ids) > maxCount {
		return fmt.Errorf("provide between 1 and %d %s IDs", maxCount, resource)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("%s ID cannot be blank", resource)
		}
		if seen[id] {
			return fmt.Errorf("duplicate %s ID %q", resource, id)
		}
		seen[id] = true
	}
	return nil
}

type BatchAction struct {
	IDField   string
	Labels    map[string]string
	Success   string
	Completed *bool
}

// Report checks the entire response before printing any successes. A partial
// failure still emits the full response for scripts and returns a nonzero exit.
func (report BatchAction) Report(data any, ids []string) error {
	pending := make(map[string]bool, len(ids))
	for _, id := range ids {
		pending[id] = true
	}
	results, _ := AsMap(data)["results"].([]any)
	var successes, failures []string
	for _, raw := range results {
		result := AsMap(raw)
		id, _ := result[report.IDField].(string)
		success, ok := result["success"].(bool)
		if !pending[id] || !ok {
			return fmt.Errorf("unexpected batch result. Check your list before retrying")
		}
		delete(pending, id)
		if !success {
			message, _ := AsMap(result["error"])["message"].(string)
			if message != "" {
				id += ": " + message
			}
			failures = append(failures, id)
			continue
		}
		if report.Completed != nil && result["completed"] != *report.Completed {
			return fmt.Errorf("unexpected completion state for %s. Check your list before retrying", id)
		}
		label := report.Labels[id]
		if label == "" {
			label = id
		}
		successes = append(successes, label)
	}
	if len(pending) != 0 {
		return fmt.Errorf("missing %d batch result(s). Check your list before retrying", len(pending))
	}
	if output.IsJSON() {
		if err := writeJSONResult(data); err != nil {
			return err
		}
	} else {
		for _, label := range successes {
			output.Success(report.Success + ": " + label)
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d of %d changes failed:\n%s", len(failures), len(ids), strings.Join(failures, "\n"))
	}
	return nil
}

func ReportCompletion(data any, ids []string, key string, labels map[string]string, completed bool) error {
	report := BatchAction{IDField: key, Labels: labels, Success: "Completed", Completed: &completed}
	if !completed {
		report.Success = "Reopened"
	}
	return report.Report(data, ids)
}

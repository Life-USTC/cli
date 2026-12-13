package calendar

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	openapi "github.com/Life-USTC/client-core/server/openapi"
)

const maxSelection = 500

var numericRef = regexp.MustCompile(`^[+-]?[0-9]+$`)

type subscriptionSelection struct {
	ids      []int
	codes    []string
	semester cmdutil.CatalogID
}

func newSelectionCommand(name, short string, action openapi.CalendarSubscriptionBatchRequestSchemaAction) *cobra.Command {
	var semester cmdutil.CatalogID
	var codes []string
	codesOnly := name == "import"
	cmd := &cobra.Command{
		Use:     name + " [section-id-or-code]...",
		Short:   short,
		Long:    short + ". Positional numbers are internal section IDs. Use --code for a numeric course code. Preview shows all matches. Changes require one active section per code.",
		Example: "  life-ustc workspace subscription " + name + " --code 022063 --semester-id 17\n  life-ustc workspace subscription " + name + " 022063.01",
		RunE: func(cmd *cobra.Command, args []string) error {
			selection, err := parseSelection(args, codes, codesOnly)
			if err != nil {
				return err
			}
			selection.semester = semester
			client, err := api.NewTypedClient(cmdutil.ServerFromCmd(cmd), true)
			if err != nil {
				return err
			}
			return selection.run(cmd, client, action)
		},
	}
	if codesOnly {
		cmd.Use = "import <code>..."
		cmd.Long = "Import section or course codes, keeping leading zeros. Each code must match one active section. Use preview --code to review matches, or add to subscribe by internal section ID."
		cmd.Example = "  life-ustc workspace subscription preview --code 022063 --semester-id 17\n  life-ustc workspace subscription import 022063 --semester-id 17"
		cmd.Args = cobra.MinimumNArgs(1)
	} else {
		cmd.Flags().StringArrayVar(&codes, "code", nil, "Literal section or course code, including leading zeros (repeatable)")
	}
	cmd.Flags().Var(&semester, "semester-id", "Internal semester ID for the selection (codes default to the current semester)")
	return cmd
}

// Only mixed positional arguments use the historical numeric ID syntax.
// Import and --code explicitly select by code, even if it is all digits.
func parseSelection(args, codes []string, codesOnly bool) (subscriptionSelection, error) {
	s := subscriptionSelection{}
	for _, arg := range args {
		value := strings.TrimSpace(arg)
		if !codesOnly && numericRef.MatchString(value) {
			id, err := cmdutil.ParseCatalogID("internal section ID", strings.TrimPrefix(value, "+"))
			if err != nil {
				return s, err
			}
			s.ids = append(s.ids, int(id))
			continue
		}
		s.codes = append(s.codes, value)
	}
	s.codes = append(s.codes, codes...)
	if len(s.ids)+len(s.codes) == 0 {
		return s, errors.New("provide a section ID or a code")
	}
	if len(s.ids) > maxSelection || len(s.codes) > maxSelection {
		return s, fmt.Errorf("provide at most %d section IDs and %d codes", maxSelection, maxSelection)
	}
	for i, code := range s.codes {
		s.codes[i] = strings.TrimSpace(code)
		if s.codes[i] == "" || len(utf16.Encode([]rune(s.codes[i]))) > 64 {
			return s, fmt.Errorf("code %d must contain 1-64 characters", i+1)
		}
	}
	return s, nil
}

func (s subscriptionSelection) query(ctx context.Context, client *api.TypedClient) (*http.Response, error) {
	body := openapi.QueryCalendarSubscriptionSectionsJSONRequestBody{}
	if len(s.ids) > 0 {
		body.SectionIds = &s.ids
	}
	if len(s.codes) > 0 {
		body.Codes = &s.codes
	}
	if s.semester != 0 {
		body.SemesterId = new(openapi.CalendarSubscriptionQueryRequestSchema_SemesterId)
		if err := body.SemesterId.FromCalendarSubscriptionQueryRequestSchemaSemesterId0(s.semester.String()); err != nil {
			return nil, err
		}
	}
	return client.QueryCalendarSubscriptionSections(ctx, body)
}

func (s subscriptionSelection) run(cmd *cobra.Command, client *api.TypedClient, action openapi.CalendarSubscriptionBatchRequestSchemaAction) error {
	ctx := cmd.Context()
	if action == "" {
		result, err := api.ParseResponse[openapi.CalendarSubscriptionQueryResponseSchema](s.query(ctx, client))
		if err != nil {
			return err
		}
		return outputCalendarMatchResult(result)
	}
	if len(s.codes) > 0 {
		result, err := api.ReadTypedResponse[openapi.CalendarSubscriptionQueryResponseSchema](s.query(ctx, client))
		if err != nil {
			return fmt.Errorf("could not preview subscriptions. No changes made: %w", err)
		}
		s.ids, err = s.resolvedIDs(result)
		if err != nil {
			code := "CODE"
			if len(s.codes) == 1 && strings.Trim(s.codes[0], "0123456789") == "" {
				code = s.codes[0]
			}
			review := "life-ustc workspace subscription preview --code " + code
			if s.semester != 0 {
				review += " --semester-id " + s.semester.String()
			}
			return fmt.Errorf("%w.\nNo changes made. Review matches with\n%s\nThen use '%s' with an internal ID", err, review, action)
		}
		s.semester = cmdutil.CatalogID(result.Semester.Id)
	}

	// Apply only the reviewed IDs. Looking up the codes again during the
	// batch could include another offering or a retired section on removal.
	body := openapi.BatchUpdateCalendarSubscriptionJSONRequestBody{Action: action, SectionIds: &s.ids}
	if s.semester != 0 {
		body.SemesterId = new(openapi.CalendarSubscriptionBatchRequestSchema_SemesterId)
		if err := body.SemesterId.FromCalendarSubscriptionBatchRequestSchemaSemesterId0(s.semester.String()); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := api.ReadTypedResponse[openapi.CalendarSubscriptionBatchResponseSchema](client.BatchUpdateCalendarSubscription(ctx, body))
	const check = "Check 'life-ustc workspace subscription list' on the same server before retrying"
	if err != nil {
		if status, ok := errors.AsType[*api.ResponseStatusError](err); ok && status.StatusCode < http.StatusInternalServerError && status.StatusCode != http.StatusRequestTimeout {
			return err
		}
		return fmt.Errorf("could not confirm the change (%w). %s", err, check)
	}
	if !s.confirmed(result, action) {
		return errors.New("could not confirm the change. " + check)
	}
	data, err := api.PresentationData(result)
	if err != nil {
		return err
	}
	return outputCalendarBatchResult(data)
}

// The server returns each requested ID once, matched or unmatched. Unmatched
// IDs are valid results (for example, a section retired after preview).
func (s subscriptionSelection) confirmed(result *openapi.CalendarSubscriptionBatchResponseSchema, action openapi.CalendarSubscriptionBatchRequestSchemaAction) bool {
	if string(result.Action) != string(action) || result.Total != len(result.MatchedSectionIds) ||
		result.UnchangedCount < 0 || result.UnchangedCount > result.Total {
		return false
	}
	changed := result.Total - result.UnchangedCount
	if action == openapi.CalendarSubscriptionBatchRequestSchemaActionAdd && (result.AddedCount != changed || result.RemovedCount != 0) ||
		action == openapi.CalendarSubscriptionBatchRequestSchemaActionRemove && (result.RemovedCount != changed || result.AddedCount != 0) {
		return false
	}
	pending := make(map[int]bool, len(s.ids))
	for _, id := range s.ids {
		pending[id] = true
	}
	for _, ids := range [][]int{result.MatchedSectionIds, result.UnmatchedSectionIds} {
		for _, id := range ids {
			if !pending[id] {
				return false
			}
			delete(pending, id)
		}
	}
	return len(pending) == 0
}

// Preserve the preview order and count a section only once, even when its ID,
// section code and course code were all supplied.
func (s subscriptionSelection) resolvedIDs(result *openapi.CalendarSubscriptionQueryResponseSchema) ([]int, error) {
	if len(result.UnmatchedCodes) > 0 || len(result.UnmatchedSectionIds) > 0 {
		return nil, errors.New("some codes or IDs did not match")
	}
	if result.Total != len(result.Sections) || result.Total > maxSelection || result.Semester == nil ||
		result.Semester.Id < 1 || result.Semester.Id > math.MaxInt32 ||
		s.semester != 0 && int(s.semester) != result.Semester.Id {
		return nil, errors.New("incomplete or inconsistent subscription preview")
	}
	requestedIDs := make(map[int]bool, len(s.ids))
	for _, id := range s.ids {
		requestedIDs[id] = true
	}
	codeIDs := make(map[string]int, len(s.codes))
	for _, code := range s.codes {
		codeIDs[strings.ToUpper(code)] = 0
	}
	if len(result.MatchedSectionIds) != len(requestedIDs) || len(result.MatchedCodes) != len(codeIDs) {
		return nil, errors.New("incomplete subscription preview")
	}

	var ids []int
	seen := make(map[int]bool, result.Total)
	for _, section := range result.Sections {
		id := section.Id
		if id < 1 || id > math.MaxInt32 || seen[id] || section.SemesterId == nil || *section.SemesterId != result.Semester.Id {
			return nil, errors.New("invalid section in subscription preview")
		}
		matched := requestedIDs[id]
		for _, code := range []string{section.Code, section.Course.Code} {
			key := strings.ToUpper(strings.TrimSpace(code))
			previous, requested := codeIDs[key]
			if !requested {
				continue
			}
			if previous != 0 && previous != id {
				return nil, fmt.Errorf("%q matches several sections", code)
			}
			codeIDs[key] = id
			matched = true
		}
		if !matched {
			return nil, errors.New("unexpected section in subscription preview")
		}
		seen[id] = true
		ids = append(ids, id)
	}

	for _, id := range result.MatchedSectionIds {
		if seen[id] {
			delete(requestedIDs, id)
		}
	}
	for _, code := range result.MatchedCodes {
		key := strings.ToUpper(code)
		if codeIDs[key] != 0 {
			delete(codeIDs, key)
		}
	}
	if len(codeIDs) != 0 || len(requestedIDs) != 0 {
		return nil, errors.New("incomplete subscription preview")
	}
	return ids, nil
}

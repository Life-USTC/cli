package link

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/server/openapi"
)

func validSlug(slug string) bool {
	return slug != "" && strings.TrimSpace(slug) == slug &&
		output.Literal(slug).String() == slug && !strings.HasSuffix(slug, "…")
}

func confirmedPins(state *openapi.WorkspaceLinkPinResponseSchema, action, slug string) bool {
	if state == nil || state.Error != nil || state.PinnedSlugs == nil || state.MaxPinnedLinks < 1 || len(state.PinnedSlugs) > state.MaxPinnedLinks {
		return false
	}
	seen := make(map[string]bool, len(state.PinnedSlugs))
	for _, saved := range state.PinnedSlugs {
		if !validSlug(saved) || seen[saved] {
			return false
		}
		seen[saved] = true
	}
	switch action {
	case "pin":
		return seen[slug]
	case "unpin":
		return !seen[slug]
	default:
		return action == ""
	}
}

const checkPins = "Check pins on the same server before retrying\nlife-ustc workspace link-pin list"

func showPins(state *openapi.WorkspaceLinkPinResponseSchema, err error, action, slug string) error {
	if err != nil {
		if action == "" {
			return fmt.Errorf("could not read pinned websites: %w", api.SafeResponseError(err))
		}
		if api.WriteRejected(err) {
			if status, ok := errors.AsType[*api.ResponseStatusError](err); ok && status.StatusCode == http.StatusBadRequest {
				return errors.New("pin change rejected (HTTP 400). Check the slug with 'life-ustc catalog link'")
			}
			return fmt.Errorf("pin change rejected: %w", api.SafeResponseError(err))
		}
		return fmt.Errorf("could not confirm the pin change (%w).\n%s", api.SafeResponseError(err), checkPins)
	}
	if !confirmedPins(state, action, slug) {
		if action == "" {
			return errors.New("could not verify the list of pinned websites")
		}
		return errors.New("could not confirm the pin change.\n" + checkPins)
	}
	if output.IsJSON() {
		data, err := api.PresentationData(state)
		if err != nil {
			return err
		}
		return output.JSON(data)
	}
	switch action {
	case "pin":
		output.Success("Pinned " + slug)
	case "unpin":
		output.Success("Unpinned " + slug)
	}
	count := len(state.PinnedSlugs)
	output.Bold(fmt.Sprintf("Pinned websites (%d of %d)", count, state.MaxPinnedLinks))
	for _, item := range state.PinnedSlugs {
		fmt.Println("  " + item)
	}
	switch count {
	case 0:
		output.Hint("find a website with 'life-ustc catalog link'")
	case state.MaxPinnedLinks:
		output.Hint("pinning a new site replaces the oldest pin shown first")
	}
	return nil
}

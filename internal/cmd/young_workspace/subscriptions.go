package young_workspace

import (
	"errors"
	"fmt"

	"github.com/Life-USTC/client-core/server/openapi"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/output"
)

func showEventSubscription(state *openapi.YoungEventSubscriptionStateSchema, err error, id string, change *openapi.YoungEventSubscriptionRequestSchema) error {
	matches := state != nil && state.YoungId == id
	if matches && change != nil {
		matches = confirmsEventChange(state, change)
	}
	if err := checkSubscription(err, matches, change != nil, "young-event-subscription get \"$young_id\""); err != nil {
		return err
	}
	if output.IsJSON() {
		return output.JSON(state)
	}
	fields := []output.KVPair{
		{Key: "Young ID", Value: output.Literal(id)},
		{Key: "Subscribed", Value: state.Subscribed},
	}
	if state.Subscribed {
		fields = append(fields,
			output.KVPair{Key: "Signup reminder", Value: state.RemindSignup},
			output.KVPair{Key: "Deadline reminder", Value: state.RemindDeadline},
			output.KVPair{Key: "Start reminder", Value: state.RemindStart},
		)
	} else {
		// GET supplies defaults for a future subscription. Nothing is scheduled.
		fields = append(fields, output.KVPair{Key: "Reminders", Value: "Inactive"})
	}
	output.KVWithTitle(fields, "Young event subscription")
	return nil
}

func confirmsEventChange(state *openapi.YoungEventSubscriptionStateSchema, change *openapi.YoungEventSubscriptionRequestSchema) bool {
	if !change.Subscribed {
		return !state.Subscribed && !state.RemindSignup && !state.RemindDeadline && !state.RemindStart
	}
	return state.Subscribed &&
		(change.RemindSignup == nil || *change.RemindSignup == state.RemindSignup) &&
		(change.RemindDeadline == nil || *change.RemindDeadline == state.RemindDeadline) &&
		(change.RemindStart == nil || *change.RemindStart == state.RemindStart)
}

func showOrganizerSubscription(state *openapi.YoungOrganizerSubscriptionStateSchema, err error, id string, change *openapi.YoungOrganizerSubscriptionRequestSchema) error {
	matches := state != nil && state.OrganizerId == id && (change == nil || state.Subscribed == change.Subscribed)
	if err := checkSubscription(err, matches, change != nil, "young-organizer-subscription get \"$organizer_id\""); err != nil {
		return err
	}
	if output.IsJSON() {
		return output.JSON(state)
	}
	output.KVWithTitle([]output.KVPair{
		{Key: "Organizer ID", Value: output.Literal(id)},
		{Key: "Subscribed", Value: state.Subscribed},
	}, "Young organizer subscription")
	return nil
}

func checkSubscription(err error, matches, saving bool, lookup string) error {
	if err == nil && matches {
		return nil
	}
	if saving && api.WriteRejected(err) {
		return fmt.Errorf("subscription change rejected (%w)", api.SafeResponseError(err))
	}
	reason := errors.New("reply did not match the request")
	if err != nil {
		reason = api.SafeResponseError(err)
	}
	if !saving {
		return fmt.Errorf("could not read this subscription (%w)", reason)
	}
	return fmt.Errorf("could not confirm the change\n  %w\nCheck on the same server before retrying\n  life-ustc workspace %s", reason, lookup)
}

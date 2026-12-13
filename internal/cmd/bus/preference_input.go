package bus

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Life-USTC/client-core/server/openapi"
	"github.com/spf13/cobra"
)

type preferenceFlags struct {
	origin, destination int
	showDeparted        bool
	raw                 string
}

// A campus can be omitted, assigned an ID, or explicitly reset to null.
type preferenceField[T any] struct {
	set   bool
	value *T
}

func (f *preferenceField[T]) UnmarshalJSON(data []byte) error {
	if f.set {
		return errors.New("a bus preference may only be supplied once")
	}
	f.set = true
	return json.Unmarshal(data, &f.value)
}

type preferenceUpdate struct {
	Origin      preferenceField[int]  `json:"preferredOriginCampusId"`
	Destination preferenceField[int]  `json:"preferredDestinationCampusId"`
	Departed    preferenceField[bool] `json:"showDepartedTrips"`
}

func (f *preferenceFlags) parse(cmd *cobra.Command) (preferenceUpdate, error) {
	changed := cmd.Flags().Changed
	fields := changed("origin") || changed("destination") || changed("show-departed")
	var update preferenceUpdate
	if changed("raw-json") {
		if fields {
			return update, errors.New("choose either --raw-json or individual bus preference flags")
		}
		decoder := json.NewDecoder(strings.NewReader(f.raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&update); err != nil {
			return update, fmt.Errorf("invalid --raw-json: %w", err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return update, errors.New("--raw-json requires one bus preference object")
		}
	} else {
		if changed("origin") {
			update.Origin = preferenceField[int]{true, &f.origin}
		}
		if changed("destination") {
			update.Destination = preferenceField[int]{true, &f.destination}
		}
		if changed("show-departed") {
			update.Departed = preferenceField[bool]{true, &f.showDeparted}
		}
	}
	if !update.Origin.set && !update.Destination.set && !update.Departed.set {
		return update, errors.New("provide --origin, --destination, --show-departed or a nonempty --raw-json object")
	}
	if update.Departed.set && update.Departed.value == nil {
		return update, errors.New("showDepartedTrips must be true or false")
	}
	return update, validateCampuses(update.Origin.value, update.Destination.value)
}

func validateCampuses(origin, destination *int) error {
	if origin != nil && *origin <= 0 || destination != nil && *destination <= 0 {
		return errors.New("campus IDs must be positive. Run 'life-ustc catalog bus campuses' for IDs")
	}
	return nil
}

func (u preferenceUpdate) complete() bool {
	return u.Origin.set && u.Destination.set && u.Departed.set
}

func (u preferenceUpdate) apply(body *openapi.WorkspaceBusPreferencesSetJSONRequestBody) {
	if u.Origin.set {
		body.PreferredOriginCampusId = u.Origin.value
	}
	if u.Destination.set {
		body.PreferredDestinationCampusId = u.Destination.value
	}
	if u.Departed.set {
		body.ShowDepartedTrips = *u.Departed.value
	}
}

// Package api provides the HTTP client for the Life@USTC API.
//
// typed.go bridges the generated OpenAPI client with the shared
// auth/token-refresh logic by injecting its transport into the
// standard http.Client used by the generated code.
package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Life-USTC/CLI/internal/config"
	coreserver "github.com/Life-USTC/client-core/server"
	"github.com/Life-USTC/client-core/server/openapi"
)

// TypedClient wraps the generated OpenAPI client with auth support.
type TypedClient struct {
	*openapi.Client
}

// ResponseStatusError adds the HTTP status to a failed typed response.
type ResponseStatusError struct {
	StatusCode int
	err        error
}

func (e *ResponseStatusError) Error() string { return e.err.Error() }
func (e *ResponseStatusError) Unwrap() error { return e.err }

// NewCatalogClient makes public catalog requests without reading, refreshing
// or sending a saved account token. Keep normal timeouts and verbose logging.
func NewCatalogClient(server string) (*TypedClient, error) {
	if err := config.ValidateServer(server); err != nil {
		return nil, err
	}
	return &TypedClient{Client: coreserver.NewRESTClient(server, newHTTPClient(http.DefaultTransport))}, nil
}

// NewTypedClient uses a saved account when available. Set requireAuth for
// private operations, and use NewCatalogClient for anonymous catalog lookups.
func NewTypedClient(server string, requireAuth bool) (*TypedClient, error) {
	client, err := NewClientWithRefresh(server, requireAuth, nil)
	if err != nil {
		return nil, err
	}
	return &TypedClient{Client: coreserver.NewRESTClient(client.Server, client.HTTPClient)}, nil
}

// ParseResponse decodes the generated response model before adapting it for
// the shared table, JSON and jq presentation layer.
func ParseResponse[T any](resp *http.Response, err error) (any, error) {
	model, err := ReadTypedResponse[T](resp, err)
	if err != nil {
		return nil, err
	}
	return PresentationData(model)
}

// PresentationData preserves the same output shape after a command has
// inspected a typed response (for example, to verify a mutation receipt).
func PresentationData(model any) (any, error) {
	encoded, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	return DecodeResponseBody(encoded, "application/json", false)
}

// ReadTypedResponse retains the generated model for callers that derive another request.
func ReadTypedResponse[T any](resp *http.Response, err error) (*T, error) {
	return readTypedResponse[T](resp, err, nil)
}

// ReadTypedDocument also retains the original JSON for commands that need
// the server's exact wire representation after validating the generated model.
func ReadTypedDocument[T any](resp *http.Response, err error) (*T, json.RawMessage, error) {
	var raw json.RawMessage
	model, err := readTypedResponse[T](resp, err, &raw)
	return model, raw, err
}

func readTypedResponse[T any](resp *http.Response, err error, raw *json.RawMessage) (*T, error) {
	model, responseErr := readModel[T](resp, requestError(err), raw)
	if err == nil && responseErr != nil && resp != nil && resp.StatusCode >= http.StatusBadRequest {
		return nil, &ResponseStatusError{StatusCode: resp.StatusCode, err: responseErr}
	}
	return model, responseErr
}

// Some required fields have meaningful zero values. Check their presence on
// the wire before decoding the generated model.
func readModel[T any](resp *http.Response, err error, raw *json.RawMessage) (*T, error) {
	var validate func([]byte) error
	switch any((*T)(nil)).(type) {
	case *openapi.BusPreferenceResponseSchema:
		validate = coreserver.RequireBusPreferenceFields
	case *openapi.SubscribedSchedulesResponseSchema:
		validate = checkSubscribedScheduleList
	case *openapi.SavedItemPage, *openapi.FavoritePage,
		*openapi.SubscribedExamsResponseSchema,
		*openapi.PersonalCalendarPageSchema,
		*openapi.HomeworksListResponseSchema,
		*openapi.SubscribedHomeworksResponseSchema,
		*openapi.CommentsListResponseSchema,
		*openapi.UploadsListResponseSchema,
		*openapi.PaginatedYoungEventResponseSchema,
		*openapi.PaginatedYoungOrganizerResponseSchema,
		*openapi.YoungEventSubscriptionListSchema,
		*openapi.YoungOrganizerSubscriptionListSchema,
		*openapi.YoungNotificationListSchema:
		validate = checkPaginatedList
	case *openapi.DescriptionUpsertResponseSchema:
		validate = checkDescriptionUpdate
	case *openapi.WorkspaceLinkPinResponseSchema:
		validate = checkLinkPinStatus
	case *openapi.YoungEventSubscriptionStateSchema:
		validate = requiredBooleans("subscribed", "remindSignup", "remindDeadline", "remindStart")
	case *openapi.SavedItemState, *openapi.FavoriteState:
		validate = requiredBooleans("saved")
	case *openapi.YoungOrganizerSubscriptionStateSchema:
		validate = requiredBooleans("subscribed")
	}
	if validate == nil && raw == nil {
		return coreserver.ReadJSONResponse[T](resp, err)
	}
	doc, err := coreserver.ReadJSONResponse[json.RawMessage](resp, err)
	if err != nil {
		return nil, err
	}
	if validate != nil {
		if err := validate(*doc); err != nil {
			return nil, err
		}
	}
	var model T
	if err := json.Unmarshal(*doc, &model); err != nil {
		return nil, err
	}
	if raw != nil {
		*raw = *doc
	}
	return &model, nil
}

func checkSubscribedScheduleList(doc []byte) error {
	var fields struct {
		Schedules json.RawMessage `json:"schedules"`
	}
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	// Older servers represent an empty timetable with an explicit null.
	if fields.Schedules == nil {
		return errors.New("incomplete timetable response. Retry")
	}
	return nil
}

func checkPaginatedList(doc []byte) error {
	var fields struct {
		Data       json.RawMessage `json:"data"`
		Pagination struct {
			Page       *int `json:"page"`
			PageSize   *int `json:"pageSize"`
			Total      *int `json:"total"`
			TotalPages *int `json:"totalPages"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	p := fields.Pagination
	// An empty array and zero totals are meaningful. Decoding the typed
	// models first would make missing counts indistinguishable from zeros.
	if len(fields.Data) == 0 || fields.Data[0] != '[' ||
		p.Page == nil || *p.Page < 1 || p.PageSize == nil || *p.PageSize < 1 ||
		p.Total == nil || *p.Total < 0 || p.TotalPages == nil || *p.TotalPages < 0 {
		return errors.New("incomplete paginated response. Retry the request")
	}
	return nil
}

// A missing or null flag must not become a confirmed false in the Go model.
func requiredBooleans(names ...string) func([]byte) error {
	return func(doc []byte) error {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(doc, &fields); err != nil {
			return err
		}
		for _, name := range names {
			switch string(fields[name]) {
			case "true", "false":
				continue
			default:
				return errors.New("missing or invalid " + name)
			}
		}
		return nil
	}
}

// A successful pin response explicitly returns error: null. A missing field
// otherwise decodes to the same nil pointer in the generated model.
func checkLinkPinStatus(doc []byte) error {
	var fields struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	if string(fields.Error) != "null" {
		return errors.New("unconfirmed link pin status")
	}
	return nil
}

// An explicit false means the description was created.
func checkDescriptionUpdate(doc []byte) error {
	var fields struct {
		Updated *bool `json:"updated"`
	}
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	if fields.Updated == nil {
		return errors.New("missing description update status")
	}
	return nil
}

func DecodeResponseBody(body []byte, contentType string, fallbackToText bool) (any, error) {
	if !IsJSONContentType(contentType) {
		return string(body), nil
	}
	var result any
	if err := json.Unmarshal(body, &result); err != nil {
		if fallbackToText {
			return string(body), nil
		}
		return nil, err
	}
	return result, nil
}

func ReadResponse(resp *http.Response, err error) ([]byte, string, error) {
	return coreserver.ReadAPIResponse(resp, err)
}

func IsJSONContentType(contentType string) bool {
	return coreserver.IsJSONContentType(contentType)
}

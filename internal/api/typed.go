// Package api provides the HTTP client for the Life@USTC API.
//
// typed.go bridges the generated OpenAPI client with the shared
// auth/token-refresh logic by injecting its transport into the
// standard http.Client used by the generated code.
package api

import (
	"context"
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
	encoded, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	return DecodeResponseBody(encoded, "application/json", false)
}

// ReadTypedResponse retains the generated model for callers that derive another request.
func ReadTypedResponse[T any](resp *http.Response, err error) (*T, error) {
	model, responseErr := readModel[T](resp, requestError(err))
	if err == nil && responseErr != nil && resp != nil && resp.StatusCode >= http.StatusBadRequest {
		return nil, &ResponseStatusError{StatusCode: resp.StatusCode, err: responseErr}
	}
	return model, responseErr
}

// Some required fields have meaningful zero values. Check their presence on
// the wire before decoding the generated model.
func readModel[T any](resp *http.Response, err error) (*T, error) {
	var validate func(json.RawMessage) error
	switch any((*T)(nil)).(type) {
	case *openapi.BusPreferenceResponseSchema:
		validate = checkBusPreferences
	case *openapi.DescriptionUpsertResponseSchema:
		validate = checkDescriptionUpdate
	default:
		return coreserver.ReadJSONResponse[T](resp, err)
	}
	doc, err := coreserver.ReadJSONResponse[json.RawMessage](resp, err)
	if err != nil {
		return nil, err
	}
	if err := validate(*doc); err != nil {
		return nil, err
	}
	var model T
	if err := json.Unmarshal(*doc, &model); err != nil {
		return nil, err
	}
	return &model, nil
}

// Missing campus keys and explicit nulls both decode to nil pointers.
func checkBusPreferences(doc json.RawMessage) error {
	var fields struct {
		Preference struct {
			Origin       json.RawMessage `json:"preferredOriginCampusId"`
			Destination  json.RawMessage `json:"preferredDestinationCampusId"`
			ShowDeparted *bool           `json:"showDepartedTrips"`
		} `json:"preference"`
	}
	if err := json.Unmarshal(doc, &fields); err != nil {
		return err
	}
	p := fields.Preference
	if p.Origin == nil || p.Destination == nil || p.ShowDeparted == nil {
		return errors.New("incomplete bus preference response")
	}
	return nil
}

// An explicit false means the description was created.
func checkDescriptionUpdate(doc json.RawMessage) error {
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

// Ctx returns a background context (convenience for CLI commands).
func Ctx() context.Context {
	return context.Background()
}

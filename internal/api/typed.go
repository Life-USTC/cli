// Package api provides the HTTP client for the Life@USTC API.
//
// typed.go bridges the generated OpenAPI client with the shared
// auth/token-refresh logic by injecting its transport into the
// standard http.Client used by the generated code.
package api

import (
	"context"
	"encoding/json"
	"net/http"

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

// NewTypedClient creates a TypedClient with auth, using the generated OpenAPI client.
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
	model, responseErr := coreserver.ReadJSONResponse[T](resp, err)
	if err == nil && responseErr != nil && resp != nil && resp.StatusCode >= http.StatusBadRequest {
		return nil, &ResponseStatusError{StatusCode: resp.StatusCode, err: responseErr}
	}
	return model, responseErr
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

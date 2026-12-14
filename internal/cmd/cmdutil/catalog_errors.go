package cmdutil

import (
	"errors"
	"net/http"

	"github.com/Life-USTC/CLI/internal/api"
)

// CatalogSearchError preserves the lookup failure with a command to find a current record.
type CatalogSearchError struct {
	cause   error
	Command string
}

func (e *CatalogSearchError) Error() string { return e.cause.Error() }
func (e *CatalogSearchError) Unwrap() error { return e.cause }

func WithCatalogSearchHint(err error, command string) error {
	if response, ok := errors.AsType[*api.ResponseStatusError](err); ok && response.StatusCode == http.StatusNotFound {
		return &CatalogSearchError{cause: err, Command: command}
	}
	return err
}

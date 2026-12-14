package cmdutil

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
)

func TestCatalogSearchHintPreservesTheTypedLookupError(t *testing.T) {
	const command = `life-ustc catalog section list --search "section code"`
	for _, status := range []int{http.StatusNotFound, http.StatusBadRequest, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			response := &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"lookup failed"}`)),
			}
			_, cause := api.ParseResponse[map[string]any](response, nil)
			if cause == nil {
				t.Fatal("expected a typed response error")
			}
			wrapped := fmt.Errorf("read catalog detail: %w", cause)
			got := WithCatalogSearchHint(wrapped, command)
			var hint *CatalogSearchError
			if status != http.StatusNotFound {
				if got != wrapped || errors.As(got, &hint) {
					t.Fatalf("non-404 error changed: %v", got)
				}
				return
			}
			if !errors.As(got, &hint) || hint.Command != command || !errors.Is(got, cause) || got.Error() != wrapped.Error() {
				t.Fatalf("lookup cause or search hint was lost: %v", got)
			}
		})
	}
}

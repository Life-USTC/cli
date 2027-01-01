package auth

import (
	"context"
	"strings"
)

const favoritesScope = "workspace.saved-item:write"

// MissingScopes lists the permissions that this CLI normally requests and the
// session lacks. Favorites are required only on servers that advertise them.
func MissingScopes(granted string, requireFavorites bool) []string {
	have := make(map[string]bool)
	for _, scope := range strings.Fields(granted) {
		have[scope] = true
		if base, write := strings.CutSuffix(scope, ":write"); write {
			have[base+":read"] = true
		}
	}
	missing := []string{}
	for _, scope := range cliOAuthScopes {
		if !have[scope] {
			missing = append(missing, scope)
		}
	}
	if requireFavorites && !have[favoritesScope] {
		missing = append(missing, favoritesScope)
	}
	return missing
}

// FavoritesSupported reads OAuth discovery without making an authenticated
// request. The second result reports whether discovery supplied a scope list.
func FavoritesSupported(ctx context.Context, server string) (supported, known bool) {
	meta, err := discoverOAuthMetadata(ctx, strings.TrimRight(server, "/"))
	if err != nil {
		return false, false
	}
	scopes, ok := meta["scopes_supported"].([]any)
	if !ok || len(scopes) == 0 {
		return false, false
	}
	for _, scope := range scopes {
		if scope == favoritesScope {
			return true, true
		}
	}
	return false, true
}

func HasFavoritesScope(granted string) bool {
	for _, scope := range strings.Fields(granted) {
		if scope == favoritesScope {
			return true
		}
	}
	return false
}

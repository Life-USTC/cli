package auth

import (
	"context"
	"slices"
	"strings"
)

const favoritesScope = "workspace.saved-item:write"

// MissingScopes lists the permissions that this CLI normally requests and the
// session lacks. Favorites are required only on servers that advertise them.
func MissingScopes(granted string, requireFavorites bool) []string {
	have := strings.Fields(granted)
	missing := []string{}
	for _, scope := range cliOAuthScopes {
		if !GrantsScope(have, scope) {
			missing = append(missing, scope)
		}
	}
	if requireFavorites && !GrantsScope(have, favoritesScope) {
		missing = append(missing, favoritesScope)
	}
	return missing
}

// GrantsScope applies the server's rule that a write grant includes reads
// of the same feature.
func GrantsScope(granted []string, scope string) bool {
	if slices.Contains(granted, scope) {
		return true
	}
	feature, read := strings.CutSuffix(scope, ":read")
	return read && slices.Contains(granted, feature+":write")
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
	return GrantsScope(strings.Fields(granted), favoritesScope)
}

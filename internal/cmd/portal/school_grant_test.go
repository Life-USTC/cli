package portal

import (
	"errors"
	"strings"
	"testing"
)

func TestSchoolGrantSelection(t *testing.T) {
	t.Run("use stored identity by default", func(t *testing.T) {
		clearAuthEnv(t)
		store := &memoryStore{data: []byte(fixtureGrant)}
		grant, err := (authSession{store: store}).loadSchoolGrant(t.Context(), "")
		if err != nil || grant.Identity != "graduate" || grant.PortalToken != "only-for-fixtures" || store.loads != 1 {
			t.Fatal("did not load the stored graduate identity")
		}
	})
	t.Run("reject a conflicting stored identity", func(t *testing.T) {
		clearAuthEnv(t)
		store := &memoryStore{data: []byte(fixtureGrant)}
		grant, err := (authSession{store: store}).loadSchoolGrant(t.Context(), "undergraduate")
		if err == nil || grant.PortalToken != "" || strings.Contains(err.Error(), "only-for-fixtures") {
			t.Fatal("conflicting stored authorization was accepted or disclosed")
		}
	})
	t.Run("explicit token cannot inherit stored identity", func(t *testing.T) {
		clearAuthEnv(t)
		t.Setenv("USTC_PORTAL_TOKEN", "only-for-fixtures")
		store := &memoryStore{data: []byte(`{"token":"another-fixture","identity":"undergraduate"}`)}
		s := authSession{store: store, transport: fixtureTransport{}}
		grant, err := s.loadSchoolGrant(t.Context(), "")
		if err != nil || grant.PortalToken != "only-for-fixtures" || grant.Identity != "graduate" || store.loads != 0 {
			t.Fatal("explicit portal authorization did not determine its own identity")
		}
	})
	t.Run("orphaned explicit identity does not use saved token", func(t *testing.T) {
		clearAuthEnv(t)
		t.Setenv("USTC_IDENTITY", "graduate")
		store := &memoryStore{data: []byte(fixtureGrant)}
		grant, err := (authSession{store: store}).loadSchoolGrant(t.Context(), "")
		if err == nil || grant.PortalToken != "" || store.loads != 0 {
			t.Fatal("explicit identity inherited a saved token")
		}
	})
	t.Run("missing grant can select Passport credentials", func(t *testing.T) {
		clearAuthEnv(t)
		_, err := (authSession{store: &memoryStore{}}).loadSchoolGrant(t.Context(), "")
		if !errors.Is(err, ErrNoSchoolPortalGrant) {
			t.Fatal("missing grant was not identified")
		}
	})
	t.Run("service cookies cannot select a separate account", func(t *testing.T) {
		clearAuthEnv(t)
		t.Setenv("USTC_PORTAL_SESSION_FILE", "/not-opened")
		store := &memoryStore{data: []byte(fixtureGrant)}
		grant, err := (authSession{store: store}).loadSchoolGrant(t.Context(), "")
		if err == nil || grant.PortalToken != "" || store.loads != 0 {
			t.Fatal("service cookies fell back to an unrelated campus account")
		}
	})
}

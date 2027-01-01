package school

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/cmd/portal"
	"github.com/Life-USTC/CLI/internal/config"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
)

func TestSchoolAuthorizationSelectsOneSource(t *testing.T) {
	tests := []struct {
		name      string
		auth      authFlags
		all       bool
		file      bool
		env       map[string]string
		programs  []string
		portalErr error
		loaded    bool
		requested string
		want      string
	}{
		{
			name: "stored portal when no Passport settings", loaded: true,
			want: "graduate portal",
		},
		{
			name: "Passport arguments avoid reading the saved portal",
			auth: authFlags{username: "test-user", password: "password"}, want: "undergraduate passport",
		},
		{
			name: "preserve legacy account from Passport file",
			auth: authFlags{preferPassportFile: true}, file: true, want: "undergraduate passport",
		},
		{
			name: "new sync asks for source selection when there are two stored accounts",
			file: true, loaded: true, want: "both a campus portal login and a Passport .env",
		},
		{
			name: "explicit portal bypasses configured Passport file",
			auth: authFlags{method: authPortal}, file: true, loaded: true, want: "graduate portal",
		},
		{
			name: "missing portal allows a Passport file",
			file: true, loaded: true, portalErr: portal.ErrNoSchoolPortalGrant, want: "undergraduate passport",
		},
		{
			name: "an unusable portal grant never substitutes a Passport account",
			file: true, loaded: true, portalErr: errors.New("portal unavailable"), want: "portal unavailable",
		},
		{
			name: "two explicit environment sources are ambiguous",
			env:  map[string]string{"PASSPORT_PASSWORD": "password", "USTC_PORTAL_TOKEN": "token"},
			want: "both present",
		},
		{
			name: "an explicit program is checked against the portal identity",
			auth: authFlags{undergraduate: true}, loaded: true, requested: "undergraduate",
			portalErr: errors.New("different school program"), want: "different school program",
		},
		{
			name:     "configured school program is checked against the portal identity",
			programs: []string{"graduate"}, loaded: true, requested: "graduate", want: "graduate portal",
		},
		{
			name: "explicit portal forbids Passport flags",
			auth: authFlags{method: authPortal, username: "test-user"}, want: "cannot be combined",
		},
		{
			name: "one portal account cannot run multiple programs",
			auth: authFlags{method: authPortal}, all: true, want: "selects one school program",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
			for _, key := range []string{"PASSPORT_UNDERGRADUATE_USERNAME", "PASSPORT_GRADUATE_USERNAME", "PASSPORT_PASSWORD", "PASSPORT_TOTP", "USTC_PORTAL_TOKEN", "USTC_IDENTITY", "USTC_PORTAL_SESSION_FILE"} {
				t.Setenv(key, tc.env[key])
			}
			dotenv := ""
			if tc.file {
				dotenv = "PASSPORT_UNDERGRADUATE_USERNAME=test-undergraduate\nPASSPORT_PASSWORD=test-password\n"
			}
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(dotenv), 0600); err != nil {
				t.Fatal(err)
			}
			if err := config.SetSchoolPrograms(tc.programs); err != nil {
				t.Fatal(err)
			}
			var loaded bool
			testContext, cancel := context.WithCancel(t.Context())
			defer cancel()
			selected, err := resolveSchoolAuthorization(testContext, tc.auth, tc.all, false, func(ctx context.Context, requested string) (ustcschool.Credentials, error) {
				loaded = true
				if ctx != testContext || requested != tc.requested {
					t.Fatalf("portal account lookup got an unexpected context or program %q", requested)
				}
				if tc.portalErr != nil {
					return ustcschool.Credentials{}, tc.portalErr
				}
				return ustcschool.Credentials{PortalToken: "test-token", Identity: "graduate"}, nil
			})
			if loaded != tc.loaded {
				t.Fatalf("portal loaded = %t, want %t", loaded, tc.loaded)
			}
			if err != nil {
				if !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("unexpected error %s", err)
				}
				return
			}
			if len(selected) != 1 {
				t.Fatalf("selected %d accounts", len(selected))
			}
			account := selected[0]
			source := authPassport
			if account.credentials.PortalToken != "" {
				if account.credentials.Password != "" || account.credentials.Username != "" {
					t.Fatal("portal authorization contains Passport fields")
				}
				source = authPortal
			}
			if got := string(account.program) + " " + source; got != tc.want {
				t.Fatalf("selected %s, want %s", got, tc.want)
			}
		})
	}
}

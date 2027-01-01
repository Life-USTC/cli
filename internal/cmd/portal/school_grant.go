package portal

import (
	"context"
	"errors"
	"os"

	login "github.com/Life-USTC/client-core/passport/portal"
	"github.com/Life-USTC/client-core/school"
)

// ErrNoSchoolPortalGrant indicates that there is no configured portal grant.
var ErrNoSchoolPortalGrant = errors.New("no campus portal login. Run life-ustc portal auth login")

// LoadSchoolGrant resolves the portal account used for school reads and
// synchronization. It never combines fields from separate grants.
func LoadSchoolGrant(ctx context.Context, identity string) (school.Credentials, error) {
	return (authSession{store: systemStore{}}).loadSchoolGrant(ctx, identity)
}

func (s authSession) loadSchoolGrant(ctx context.Context, identity string) (school.Credentials, error) {
	if err := ctx.Err(); err != nil {
		return school.Credentials{}, err
	}
	if identity != "" {
		if _, err := login.Category(identity); err != nil {
			return school.Credentials{}, err
		}
	}
	if os.Getenv("USTC_PORTAL_SESSION_FILE") != "" {
		return school.Credentials{}, errors.New("school commands require a campus portal token or Passport credentials. Unset USTC_PORTAL_SESSION_FILE or use --auth passport")
	}
	grant := portalGrant{Token: os.Getenv("USTC_PORTAL_TOKEN"), Identity: os.Getenv("USTC_IDENTITY")}
	if grant.Token == "" {
		if grant.Identity != "" {
			return school.Credentials{}, errors.New("USTC_IDENTITY without USTC_PORTAL_TOKEN cannot select a saved campus account. Unset USTC_IDENTITY or set USTC_PORTAL_TOKEN")
		}
		var err error
		grant, err = s.savedGrant(ctx)
		if err != nil {
			return school.Credentials{}, err
		}
		if grant.Token == "" {
			return school.Credentials{}, ErrNoSchoolPortalGrant
		}
	}
	if !grant.validInput() {
		return school.Credentials{}, errGrant
	}
	if grant.Identity != "" && identity != "" && grant.Identity != identity {
		return school.Credentials{}, errors.New("portal authorization is for a different school program. Select its program, save a matching campus portal login, or use --auth passport")
	}
	if grant.Identity == "" {
		grant.Identity = identity
	}
	if grant.Identity == "" {
		info, err := login.InspectIdentity(ctx, s.transport, grant.Token)
		if err != nil {
			return school.Credentials{}, err
		}
		if info.Current == "" {
			return school.Credentials{}, errIdentityChoice
		}
		grant.Identity = info.Current
	}
	return school.Credentials{PortalToken: grant.Token, Identity: grant.Identity}, nil
}

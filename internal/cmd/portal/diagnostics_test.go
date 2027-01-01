package portal

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Life-USTC/client-core/school"
	campus "github.com/Life-USTC/client-core/school/portal"
)

func TestDiagnosticsRetainSchoolIdentityError(t *testing.T) {
	err := errors.Join(campus.ErrSession, school.ErrIdentityRequired)
	if state, hint := serviceOutcome(err); state != "identity_required" || hint == "" {
		t.Fatalf("unexpected identity diagnosis: %s %s", state, hint)
	}
}

func TestDiagnosticsSelectsOnePortalIdentity(t *testing.T) {
	ctx := t.Context()
	memory := &memoryStore{data: []byte(fixtureGrant)}
	session := authSession{store: memory, transport: fixtureTransport{}}
	offline := session.diagnose(ctx, false, func(string) string { return "" })
	if offline.State != "saved" || offline.Check != "not_checked" || offline.Identity != "graduate" ||
		len(offline.Services) != 0 || memory.loads != 1 {
		t.Fatalf("wrong offline status: %+v", offline)
	}
	explicit := map[string]string{"USTC_PORTAL_TOKEN": "synthetic-environment-token"}
	unselected := session.diagnose(ctx, true, func(name string) string { return explicit[name] })
	if unselected.State != "identity_required" || unselected.Check != "skipped" ||
		len(unselected.Services) != 0 || memory.loads != 1 {
		t.Fatalf("an unselected identity was checked: %+v", unselected)
	}
	file := map[string]string{"USTC_PORTAL_SESSION_FILE": "/private/synthetic-file"}
	configured := session.diagnose(ctx, true, func(name string) string { return file[name] })
	if configured.Source != "session_file" || configured.Check != "skipped" || memory.loads != 1 {
		t.Fatalf("an explicit session was mixed with the saved grant: %+v", configured)
	}
}

func TestPortalDiagnosticsReportsServicesIndependently(t *testing.T) {
	memory := &memoryStore{data: []byte(fixtureGrant)}
	status := (authSession{store: memory, transport: fixtureTransport{}}).diagnose(t.Context(), true, func(string) string { return "" })
	if status.Check != "available" || status.Services[0].State != "available" ||
		status.Services[0].Name != "portal" || status.Services[len(status.Services)-1].Name != "yjs1" ||
		status.Services[len(status.Services)-1].State == "available" || string(memory.data) != fixtureGrant {
		t.Fatalf("wrong online status: %+v", status)
	}
	data, err := json.Marshal(status)
	if err != nil || strings.Contains(string(data), "only-for-fixtures") || strings.Contains(string(data), "synthetic") {
		t.Fatal("diagnostics exposed private data")
	}
}

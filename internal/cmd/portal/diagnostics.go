package portal

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	login "github.com/Life-USTC/client-core/passport/portal"
	"github.com/Life-USTC/client-core/school"
	campus "github.com/Life-USTC/client-core/school/portal"
)

// Diagnostics contains only the source, selected role and check outcomes.
type Diagnostics struct {
	State    string          `json:"state"`
	Source   string          `json:"source,omitempty"`
	Identity string          `json:"identity,omitempty"`
	Check    string          `json:"check"`
	Hint     string          `json:"hint,omitempty"`
	Services []ServiceStatus `json:"services,omitempty"`
}

// ServiceStatus reports whether a bounded, read-only service probe succeeded.
type ServiceStatus struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Hint  string `json:"hint,omitempty"`
}

func Diagnose(ctx context.Context, check bool) Diagnostics {
	return (authSession{store: systemStore{}}).diagnose(ctx, check, os.Getenv)
}

func (s authSession) diagnose(ctx context.Context, check bool, getEnv func(string) string) Diagnostics {
	status := Diagnostics{Check: "not_checked"}
	if check {
		status.Check = "skipped"
	}
	if getEnv("USTC_PORTAL_SESSION_FILE") != "" {
		status.State = "configured"
		status.Source = "session_file"
		if check {
			status.Hint = "Use the selected portal query to verify its service cookie session"
		}
		return status
	}

	grant := portalGrant{Token: getEnv("USTC_PORTAL_TOKEN"), Identity: getEnv("USTC_IDENTITY")}
	if grant.Token != "" || grant.Identity != "" {
		status.State = "configured"
		status.Source = "environment"
		if !grant.validInput() {
			status.State = "invalid"
			status.Hint = "Check USTC_PORTAL_TOKEN and USTC_IDENTITY"
			return status
		}
	} else {
		var err error
		grant, err = s.savedGrant(ctx)
		if err != nil {
			status.State = "unavailable"
			status.Hint = "Check the protected portal credential store"
			return status
		}
		if grant.Token == "" {
			status.State = "signed_out"
			status.Hint = "Run life-ustc portal auth login"
			return status
		}
		status.State = "saved"
		status.Source = "protected_store"
	}

	status.Identity = grant.Identity
	if grant.Identity == "" {
		status.State = "identity_required"
		status.Hint = "Select undergraduate or graduate with USTC_IDENTITY"
		return status
	}
	if !check {
		return status
	}
	return s.checkServices(ctx, grant, getEnv("USTC_YOUNG_TOKEN"), status)
}

type serviceProbe struct {
	name string
	run  func(context.Context) error
}

func (s authSession) checkServices(ctx context.Context, grant portalGrant, youngToken string, status Diagnostics) Diagnostics {
	// A probe covers the full CAS redirect chain and a service read. Match
	// the identity check's deadline, including on slow campus links.
	const probeTimeout = time.Minute
	c, err := campus.NewAuthenticatedClient(&http.Client{Transport: s.transport, Timeout: probeTimeout}, grant.Token, grant.Identity)
	if err != nil {
		status.Check, status.Hint = serviceOutcome(err)
		return status
	}
	if youngToken != "" {
		c = c.WithYoungToken(youngToken)
	}
	probes := []serviceProbe{
		{"portal", func(ctx context.Context) error { _, err := c.Todos(ctx, campus.Empty{}); return err }},
		{"services", func(ctx context.Context) error { _, err := c.TeachingDirectory(ctx, campus.Empty{}); return err }},
		{"campus_bus", func(ctx context.Context) error { _, err := c.BusSchedule(ctx, campus.Empty{}); return err }},
		{"young", func(ctx context.Context) error {
			_, err := c.YoungActive(ctx, campus.Page{PageSize: 1})
			return err
		}},
		{"catalog", func(ctx context.Context) error { _, err := c.Semesters(ctx, campus.Empty{}); return err }},
	}
	academic := func(ctx context.Context) error { _, err := c.Exams(ctx, campus.ExamQuery{}); return err }
	if grant.Identity == "undergraduate" {
		probes = append(probes, serviceProbe{"jw", academic}, serviceProbe{"blackboard", c.CheckBlackboard})
	} else {
		probes = append(probes, serviceProbe{"yjs1", academic})
	}

	status.Services = make([]ServiceStatus, len(probes))
	var checks sync.WaitGroup
	slots := make(chan struct{}, 3)
	for i, probe := range probes {
		checks.Go(func() {
			var err error
			select {
			case slots <- struct{}{}:
				probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
				err = probe.run(probeCtx)
				cancel()
				<-slots
			case <-ctx.Done():
				err = ctx.Err()
			}
			state, hint := serviceOutcome(err)
			status.Services[i] = ServiceStatus{Name: probe.name, State: state, Hint: hint}
		})
	}
	checks.Wait()
	status.Check, status.Hint = status.Services[0].State, status.Services[0].Hint
	return status
}

// Classify only trusted errors and omit provider details and result bodies.
func serviceOutcome(err error) (state, hint string) {
	switch {
	case err == nil:
		return "available", ""
	case errors.Is(err, context.Canceled):
		return "canceled", ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timed_out", "Retry the service check later"
	case errors.Is(err, school.ErrAccountDisabled):
		return "account_disabled", "Check the school account with the service administrator"
	case errors.Is(err, school.ErrPermissionDenied):
		return "permission_denied", "Check the selected school identity's access to this service"
	case errors.Is(err, school.ErrSessionExpired):
		return "session_expired", "Verify the campus portal login and selected identity"
	case errors.Is(err, school.ErrRateLimited):
		return "rate_limited", "Retry the service check later"
	case errors.Is(err, school.ErrNoLessonData):
		return "no_lesson_data", ""
	case errors.Is(err, school.ErrUpstreamUnavailable), errors.Is(err, login.ErrUpstream):
		return "upstream_unavailable", "Retry the service check later"
	case errors.Is(err, login.ErrIdentity), errors.Is(err, school.ErrIdentityRequired):
		return "identity_required", "Select an available school identity"
	case errors.Is(err, school.ErrSchemaChanged), errors.Is(err, campus.ErrResponse):
		return "unexpected_response", "Check the service and CLI version"
	case errors.Is(err, login.ErrSession), errors.Is(err, campus.ErrSession):
		return "session_rejected", "Verify the campus portal login and selected identity"
	default:
		return "unavailable", "Retry the service check later"
	}
}

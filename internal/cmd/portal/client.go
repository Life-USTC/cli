package portal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"

	login "github.com/Life-USTC/client-core/passport/portal"
	"github.com/Life-USTC/client-core/school"
	"github.com/Life-USTC/client-core/school/portal"
	"golang.org/x/net/publicsuffix"
)

func queryClient(ctx context.Context, name, role string) (*portal.Client, error) {
	return (authSession{store: systemStore{}}).queryClient(ctx, name, role)
}

func (s authSession) queryClient(ctx context.Context, name, role string) (*portal.Client, error) {
	hc := &http.Client{Transport: s.transport}
	file, young := os.Getenv("USTC_PORTAL_SESSION_FILE"), os.Getenv("USTC_YOUNG_TOKEN")
	token, identity := os.Getenv("USTC_PORTAL_TOKEN"), os.Getenv("USTC_IDENTITY")
	// An explicitly configured account must never inherit part of a saved one.
	youngOverride := young != "" && strings.HasPrefix(name, "young.")
	if role != "" {
		if _, err := login.Category(role); err != nil {
			return nil, errors.New("--identity requires undergraduate or graduate")
		}
	}
	if role != "" && (file != "" || youngOverride || identity != "") {
		return nil, errors.New("--identity conflicts with an explicit identity or service session")
	}
	if file == "" && !youngOverride && token == "" && identity == "" && !publicQuery(name) {
		grant, err := s.savedGrant(ctx)
		if err != nil {
			return nil, err
		}
		token, identity = grant.Token, grant.Identity
		if token == "" {
			return nil, errors.New("no campus portal login. Run life-ustc portal auth login")
		}
	}
	if role != "" && !publicQuery(name) {
		if token == "" {
			return nil, errors.New("--identity requires a saved portal login or USTC_PORTAL_TOKEN. Run life-ustc portal auth login")
		}
		identity = role
	}
	if file != "" {
		jar, err := readSession(file)
		if err != nil {
			return nil, err
		}
		hc.Jar = jar
	}
	client := portal.NewClient(hc, token)
	if token != "" && identity != "" {
		if hc.Jar == nil {
			var err error
			client, err = portal.NewAuthenticatedClient(hc, token, identity)
			if err != nil {
				return nil, err
			}
		} else {
			client = client.WithSchool(school.NewClient(school.Credentials{PortalToken: token, Identity: identity}, school.Program(identity)))
		}
	} else if strings.HasPrefix(name, "academic.") {
		return nil, errors.New("academic queries require life-ustc portal auth login or USTC_PORTAL_TOKEN and USTC_IDENTITY")
	}
	return client.WithYoungToken(young), nil
}

// Skip credential prompts for sources that never participate in CAS.
func publicQuery(name string) bool {
	return strings.HasPrefix(name, "learn.") || strings.HasPrefix(name, "journal.") ||
		name == "faculty.search" || name == "library.hours" || name == "library.collections"
}

var errSessionFile = errors.New("invalid USTC_PORTAL_SESSION_FILE: expected a private JSON file of host-specific cookie pairs")

// Each cookie is scoped to an exact service host and is never sent over HTTP.
// No host in the supplied file becomes a request target.
func readSession(file string) (http.CookieJar, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, errSessionFile
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return nil, errSessionFile
	}
	var data map[string]map[string]string
	decoder := json.NewDecoder(io.LimitReader(f, 1<<20))
	if decoder.Decode(&data) != nil || decoder.Decode(new(any)) != io.EOF || len(data) == 0 {
		return nil, errSessionFile
	}
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, errSessionFile
	}
	for host, values := range data {
		if !strings.HasSuffix(host, ".ustc.edu.cn") || strings.ContainsAny(host, "/:@?#\\") || len(values) == 0 {
			return nil, errSessionFile
		}
		origin := &url.URL{Scheme: "https", Host: host, Path: "/"}
		for name, value := range values {
			cookie := &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true}
			if cookie.Valid() != nil {
				return nil, errSessionFile
			}
			jar.SetCookies(origin, []*http.Cookie{cookie})
		}
	}
	return jar, nil
}

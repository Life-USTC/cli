package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/Life-USTC/client-core/school/portal"
)

const fixtureGrant = `{"token":"only-for-fixtures","identity":"graduate"}`
const savedStatus = `{"saved":true,"identity":"graduate"}`

// No requests leave the process, even when no credentials have been configured.
type fixtureTransport struct {
	deny  bool
	roles string
}

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp := &http.Response{Request: req, Header: make(http.Header), StatusCode: 200}
	body := ""
	switch req.URL.Host + req.URL.Path {
	case "i.ustc.edu.cn/common/direct-third-url":
		if req.URL.Query().Get("token") != "only-for-fixtures" || req.Header.Get("Cookie") != "" {
			return nil, errors.New("rejected: " + req.URL.String())
		}
		resp.StatusCode = 302
		resp.Header.Set("Location", "https://id.ustc.edu.cn/gate/cas-success")
	case "id.ustc.edu.cn/gate/cas-success":
		resp.Header.Set("Set-Cookie", "SOURCEID_TGC=synthetic; Path=/cas/; Secure; HttpOnly")
	case "id.ustc.edu.cn/gate/getUser":
		body = `{"objectId":"one","username":"fixture"}`
	case "id.ustc.edu.cn/cas/api/user/identity/find/one":
		body = `{"code":200,"data":{"identities":[{"identityId":"one","identityCategoryCode":"03","value":"fixture"}]}}`
		if f.roles != "" {
			body = `{"code":200,"data":{"identities":[` + f.roles + `]}}`
		}
	case "i.ustc.edu.cn/common/actionCasLogin":
		resp.Header.Set("Set-Cookie", "service=synthetic; Path=/; Secure; HttpOnly")
	case "i.ustc.edu.cn/site/get_my_daiban_list":
		if f.deny || req.Header.Get("Cookie") != "service=synthetic" {
			resp.StatusCode = 401
		}
		body = `{"e":0,"d":{"total":7}}`
	default:
		return nil, errors.New("unexpected request")
	}
	resp.Body = io.NopCloser(strings.NewReader(body))
	return resp, nil
}

type memoryStore struct {
	data  []byte
	loads int
}

func (s *memoryStore) Load(context.Context) ([]byte, error) {
	s.loads++
	if s.data == nil {
		return nil, os.ErrNotExist
	}
	return bytes.Clone(s.data), nil
}

func (s *memoryStore) Save(_ context.Context, data []byte) error {
	s.data = bytes.Clone(data)
	return nil
}

func (s *memoryStore) Delete(context.Context) error {
	s.data = nil
	return nil
}

func clearAuthEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"USTC_PORTAL_TOKEN", "USTC_IDENTITY", "USTC_PORTAL_SESSION_FILE", "USTC_YOUNG_TOKEN"} {
		t.Setenv(name, "")
	}
}

func runAuthTest(ctx context.Context, s authSession, in io.Reader, out io.Writer, args ...string) error {
	previous := output.Current
	defer func() { output.Current = previous }()
	output.Current = &output.Opts{Format: "json"}
	cmd := s.newCommand()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs(args)
	cmd.SetIn(in)
	cmd.SetOut(out)
	return cmd.ExecuteContext(ctx)
}

func compactPortalJSON(raw []byte) string {
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return ""
	}
	return out.String()
}

func callTodosTest(ctx context.Context, s authSession, role string, out io.Writer) error {
	client, err := s.queryClient(ctx, "my.todos", role)
	if err != nil {
		return err
	}
	data, err := client.Call(ctx, "my.todos", nil)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(data)
}

func TestCredentialLifecycle(t *testing.T) {
	clearAuthEnv(t)
	store := &memoryStore{}
	for _, step := range []struct{ args, input, want string }{
		{"status", "", `{"saved":false}`},
		{"login --stdin", fixtureGrant, savedStatus},
		{"status", "", savedStatus},
		{"call my.todos", "", `{"count":7}`},
		{"logout", "", `{"saved":false}`},
		{"status", "", `{"saved":false}`},
	} {
		var buf bytes.Buffer
		session := authSession{store: store, transport: fixtureTransport{}}
		var err error
		if step.args == "call my.todos" {
			err = callTodosTest(t.Context(), session, "", &buf)
		} else {
			err = runAuthTest(t.Context(), session, strings.NewReader(step.input), &buf, strings.Fields(step.args)...)
		}
		if err != nil {
			t.Fatalf("%s: %v", step.args, err)
		}
		if compactPortalJSON(buf.Bytes()) != step.want {
			t.Fatalf("unexpected output of %s", step.args)
		}
		if step.args == "login --stdin" && string(store.data) != fixtureGrant {
			t.Fatal("only token and identity should be persisted")
		}
	}
}

func TestLoginDiscoversCurrentIdentity(t *testing.T) {
	for _, source := range []string{"environment", "stdin"} {
		t.Run(source, func(t *testing.T) {
			clearAuthEnv(t)
			store := &memoryStore{}
			var out bytes.Buffer
			session := authSession{store: store, transport: fixtureTransport{}}
			args := []string{"login"}
			var in io.Reader
			if source == "environment" {
				t.Setenv("USTC_PORTAL_TOKEN", "only-for-fixtures")
			} else {
				args = append(args, "--stdin")
				in = strings.NewReader(`{"token":"only-for-fixtures"}`)
			}
			if err := runAuthTest(t.Context(), session, in, &out, args...); err != nil {
				t.Fatal(err)
			}
			if compactPortalJSON(out.Bytes()) != savedStatus || string(store.data) != fixtureGrant {
				t.Fatal("login should save the verified current identity")
			}
		})
	}
}

func TestLoginRequiresChoiceWhenCurrentIdentityIsUnknown(t *testing.T) {
	clearAuthEnv(t)
	const undergraduate = `{"identityId":"two","identityCategoryCode":"02","value":"another"}`
	const graduate = `{"identityId":"three","identityCategoryCode":"03","value":"third"}`
	for _, roles := range []string{undergraduate, undergraduate + "," + graduate} {
		store := &memoryStore{data: []byte(fixtureGrant)}
		var out bytes.Buffer
		session := authSession{store: store, transport: fixtureTransport{roles: roles}}
		err := runAuthTest(t.Context(), session, strings.NewReader(`{"token":"only-for-fixtures"}`), &out, "login", "--stdin")
		if !errors.Is(err, errIdentityChoice) || out.Len() != 0 || string(store.data) != fixtureGrant {
			t.Fatal("login should require an explicit identity and preserve the existing grant")
		}
	}
}

func TestWhoamiUsesEnvironmentOrSavedToken(t *testing.T) {
	clearAuthEnv(t)
	store := &memoryStore{data: []byte(fixtureGrant)}
	var out bytes.Buffer
	session := authSession{store: store, transport: fixtureTransport{}}
	t.Setenv("USTC_PORTAL_TOKEN", "only-for-fixtures")
	for wantLoads := range 2 {
		if err := runAuthTest(t.Context(), session, nil, &out, "whoami"); err != nil {
			t.Fatal(err)
		}
		if store.loads != wantLoads || string(store.data) != fixtureGrant ||
			compactPortalJSON(out.Bytes()) != `{"current":"graduate","available":["graduate"]}` {
			t.Fatal("whoami should report only academic roles and preserve the existing grant")
		}
		out.Reset()
		t.Setenv("USTC_PORTAL_TOKEN", "")
	}
	for _, setting := range []string{"USTC_IDENTITY", "USTC_PORTAL_SESSION_FILE"} {
		t.Setenv(setting, "explicit")
		if err := runAuthTest(t.Context(), session, nil, &out, "whoami"); !errors.Is(err, errIdentityToken) || store.loads != 1 || out.Len() > 0 {
			t.Fatal("whoami used a saved account despite explicit session settings")
		}
		t.Setenv(setting, "")
	}
	store.data = []byte(`{"token":"only-for-fixtures"}`)
	if _, err := session.savedGrant(t.Context()); !errors.Is(err, errSavedGrant) {
		t.Fatal("a saved record still requires an identity")
	}
	store.data = nil
	if err := runAuthTest(t.Context(), session, nil, &out, "whoami"); !errors.Is(err, errIdentityToken) || out.Len() != 0 {
		t.Fatal("whoami should require an issued portal token")
	}
}

func TestServiceDenialDoesNotEraseCredentials(t *testing.T) {
	clearAuthEnv(t)
	store := &memoryStore{data: []byte(fixtureGrant)}
	var buf bytes.Buffer
	session := authSession{store: store, transport: fixtureTransport{deny: true}}
	err := callTodosTest(t.Context(), session, "", &buf)
	if !errors.Is(err, portal.ErrSession) || buf.Len() != 0 || string(store.data) != fixtureGrant {
		t.Fatal("service denial should fail the operation and keep the saved credential")
	}
}

func TestRejectedLoginPreservesPriorGrant(t *testing.T) {
	clearAuthEnv(t)
	store := &memoryStore{data: []byte(fixtureGrant)}
	for _, bad := range []string{
		`{"token":"secret-rejected","identity":"graduate"}`,
		`{"token":"only-for-fixtures","identity":"undergraduate"}`,
		`{"token":"secret-rejected","identity":"unknown"}`,
		`{"identity":"graduate","token":"x\ny"}`,
		`{"identity":"graduate","token":""}`,
		fixtureGrant + "{}",
		strings.Repeat("a", maxGrant+1),
		`{"token":"only-for-fixtures","identity":"graduate","password":"secret-rejected"}`,
	} {
		var out bytes.Buffer
		session := authSession{store: store, transport: fixtureTransport{}}
		err := runAuthTest(t.Context(), session, strings.NewReader(bad), &out, "login", "--stdin")
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "secret-rejected") || strings.Contains(err.Error(), "only-for-fixtures") || string(store.data) != fixtureGrant {
			t.Fatal("login did not fail cleanly")
		}
	}
}

func TestCallWithTemporaryIdentity(t *testing.T) {
	clearAuthEnv(t)
	const original = `{"token":"only-for-fixtures","identity":"undergraduate"}`
	store := &memoryStore{data: []byte(original)}
	var out bytes.Buffer
	session := authSession{store: store, transport: fixtureTransport{}}
	if err := callTodosTest(t.Context(), session, "graduate", &out); err != nil {
		t.Fatal(err)
	}
	if compactPortalJSON(out.Bytes()) != `{"count":7}` || string(store.data) != original || store.loads != 1 {
		t.Fatal("temporary identity must use the selected role without changing local storage")
	}
	for _, key := range []string{"USTC_IDENTITY", "USTC_PORTAL_SESSION_FILE"} {
		t.Setenv(key, "explicit")
		if err := callTodosTest(t.Context(), session, "graduate", &out); err == nil || store.loads != 1 {
			t.Fatal("temporary identity mixed with another session")
		}
		t.Setenv(key, "")
	}
	if err := callTodosTest(t.Context(), session, "invalid", &out); err == nil || store.loads != 1 {
		t.Fatal("invalid identity should be rejected before loading credentials")
	}
}

func TestCredentialSelection(t *testing.T) {
	clearAuthEnv(t)
	store := &memoryStore{data: []byte("invalid")}
	session := authSession{store: store, transport: fixtureTransport{}}
	for _, op := range []string{"library.hours", "library.collections", "journal.topics", "faculty.search", "learn.courses"} {
		if _, err := session.queryClient(t.Context(), op, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"USTC_PORTAL_TOKEN", "USTC_IDENTITY"} {
		t.Setenv(key, "explicit")
		if _, err := session.queryClient(t.Context(), "my.todos", ""); err != nil {
			t.Fatal(err)
		}
		t.Setenv(key, "")
	}
	t.Setenv("USTC_YOUNG_TOKEN", "explicit")
	if _, err := session.queryClient(t.Context(), "young.ended", ""); err != nil {
		t.Fatal(err)
	}
	if store.loads != 0 {
		t.Fatal("explicit or public query accessed credentials")
	}
	if _, err := session.queryClient(t.Context(), "my.todos", ""); !errors.Is(err, errSavedGrant) {
		t.Fatal("a Young override disabled the portal account")
	}
	t.Setenv("USTC_YOUNG_TOKEN", "")
	for _, op := range []string{"my.todos", "library.services", "young.active", "academic.semesters", "teaching.directory", "teaching.lessons"} {
		if _, err := session.queryClient(t.Context(), op, ""); !errors.Is(err, errSavedGrant) {
			t.Errorf("%s ignored a corrupt record", op)
		}
	}
	t.Setenv("USTC_PORTAL_TOKEN", "only-for-fixtures")
	t.Setenv("USTC_IDENTITY", "graduate")
	if err := runAuthTest(t.Context(), session, nil, io.Discard, "login"); err != nil {
		t.Fatal(err)
	}
	if string(store.data) != fixtureGrant {
		t.Fatal("environment login failed")
	}
}

func TestPortalQueryPromptsForMissingCredentials(t *testing.T) {
	clearAuthEnv(t)
	session := authSession{store: &memoryStore{}, transport: fixtureTransport{}}
	if _, err := session.queryClient(t.Context(), "my.todos", ""); err == nil || !strings.Contains(err.Error(), "life-ustc portal auth login") {
		t.Fatalf("expected a login hint, got %v", err)
	}
}

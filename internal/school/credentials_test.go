package school

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCredentialsFallsBackToDotEnv(t *testing.T) {
	t.Setenv("PASSPORT_UNDERGRADUATE_USERNAME", "")
	t.Setenv("PASSPORT_GRADUATE_USERNAME", "")
	t.Setenv("PASSPORT_PASSWORD", "")
	t.Setenv("PASSPORT_TOTP", "")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PASSPORT_UNDERGRADUATE_USERNAME=test-user\nPASSPORT_PASSWORD=test-pass\nPASSPORT_TOTP=123456\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Chdir(dir)

	creds, err := ResolveCredentials("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "test-user" || creds.Password != "test-pass" || creds.TOTP != "123456" {
		t.Fatalf("ResolveCredentials() = %+v", creds)
	}
}

func TestResolveGraduateCredentialsPreferGraduateUsername(t *testing.T) {
	chdirTemp(t)
	t.Setenv("PASSPORT_GRADUATE_USERNAME", "graduate-specific")
	t.Setenv("PASSPORT_UNDERGRADUATE_USERNAME", "undergrad-alias")
	t.Setenv("PASSPORT_PASSWORD", "shared-pass")
	t.Setenv("PASSPORT_TOTP", "123456")

	creds, err := ResolveCredentialsForProgram(ProgramGraduate, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if creds.Username != "graduate-specific" || creds.Password != "shared-pass" {
		t.Fatalf("ResolveCredentialsForProgram() = %+v", creds)
	}
}

func TestResolveCredentialsWithoutTOTP(t *testing.T) {
	chdirTemp(t)
	t.Setenv("PASSPORT_TOTP", "")
	creds, err := ResolveCredentials("fixture-user", "fixture-password", "")
	if err != nil || creds.TOTP != "" {
		t.Fatalf("password-only credential resolution = %v", err)
	}
}

func TestDetectCredentialProgramsUsesProgramSpecificUsernames(t *testing.T) {
	chdirTemp(t)
	t.Setenv("PASSPORT_UNDERGRADUATE_USERNAME", "undergrad-user")
	t.Setenv("PASSPORT_GRADUATE_USERNAME", "graduate-user")

	programs := DetectCredentialPrograms()
	if len(programs) != 2 || programs[0] != ProgramUndergraduate || programs[1] != ProgramGraduate {
		t.Fatalf("DetectCredentialPrograms() = %v, want undergraduate and graduate", programs)
	}
}

func TestDetectCredentialProgramsReturnsNoneWithoutProgramUsernames(t *testing.T) {
	chdirTemp(t)
	t.Setenv("PASSPORT_UNDERGRADUATE_USERNAME", "")
	t.Setenv("PASSPORT_GRADUATE_USERNAME", "")

	if programs := DetectCredentialPrograms(); len(programs) != 0 {
		t.Fatalf("DetectCredentialPrograms() = %v, want none", programs)
	}
}

func chdirTemp(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	// Stop workspace-local temporary directories from inheriting a real .env.
	if err := os.WriteFile(filepath.Join(dir, ".env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
}

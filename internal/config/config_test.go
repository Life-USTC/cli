package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirHonorsChangedOverride(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"first", "second"} {
		want := filepath.Join(root, name)
		t.Setenv("LIFE_USTC_CONFIG_DIR", want)
		if got := Dir(); got != want {
			t.Fatalf("Dir() = %q, want %q", got, want)
		}
		if info, err := os.Stat(want); err != nil || !info.IsDir() {
			t.Fatalf("Dir() did not create directory %q: %v", want, err)
		}
	}
}

func TestServerKeyRequiresAnUnambiguousOrigin(t *testing.T) {
	for server, want := range map[string]string{
		"https://example.com":           "https://example.com:443",
		"https://example.com:443/base/": "https://example.com:443",
		"http://localhost":              "http://localhost:80",
		"http://127.0.0.1:4040":         "http://127.0.0.1:4040",
	} {
		if key, err := serverKey(server); err != nil || key != want {
			t.Errorf("serverKey(%q) = %q, %v", server, key, err)
		}
	}
	for _, server := range []string{"", "example.com", "ftp://example.com", "https://", "https://:123", "http://example.com:", "https://example.com:0", "http://example.com:65536", "https://user@example.com", "https://example.com/#private"} {
		if key, err := serverKey(server); err == nil || key != "" {
			t.Errorf("invalid target returned a key: %q", key)
		}
	}
}

func TestUnreadableStoresSurviveSettingsChanges(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	for _, file := range []string{"config.json", "credentials.json"} {
		name := filepath.Join(dir, file)
		if err := os.WriteFile(name, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if SetDefaultServer(DefaultServer) == nil || SetSchoolPrograms([]string{"graduate"}) == nil || SaveCredentials(DefaultServer, &Credential{}) == nil {
		t.Fatal("a malformed store was silently replaced")
	}
	for _, file := range []string{"config.json", "credentials.json"} {
		if data, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(data) != "{" {
			t.Fatalf("unexpected change in %s", file)
		}
	}
}

func TestMissingSettingsAreCreatedOnlyOnWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "settings")
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	t.Setenv("LIFE_USTC_SERVER", "")
	if server, err := ResolveDefaultServer(); err != nil || server != DefaultServer {
		t.Fatalf("default server = %q, err = %v", server, err)
	}
	if cred, err := LoadCredentials(DefaultServer); err != nil || cred != nil {
		t.Fatalf("unexpected credential or error %v", err)
	}
	if removed, err := RemoveCredentials(DefaultServer); err != nil || removed {
		t.Fatalf("removed=%t err=%v", removed, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("read created settings directory: %v", err)
	}
	if err := SaveCredentials(DefaultServer, &Credential{AccessToken: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if cred, err := LoadCredentials(DefaultServer); err != nil || cred == nil || cred.AccessToken != "fixture" {
		t.Fatalf("first credential write failed: %v", err)
	}
}

func TestFailedConfigRenameLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LIFE_USTC_CONFIG_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "config.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := SaveConfig(&Config{Server: DefaultServer}); err == nil {
		t.Fatal("expected a failure replacing a directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "config.json" || !entries[0].IsDir() {
		t.Fatalf("unexpected entries after failed rename: %v, err=%v", entries, err)
	}
}

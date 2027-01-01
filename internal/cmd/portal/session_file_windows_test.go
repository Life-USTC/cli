package portal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsSessionSourcesOfferSupportedAlternatives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "grant.json")
	if err := os.WriteFile(path, []byte(fixtureGrant), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSession(path); err == nil || !strings.Contains(err.Error(), "USTC_PORTAL_TOKEN") {
		t.Fatalf("readSession returned %v", err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := readGrant(f); err == nil || !strings.Contains(err.Error(), "private pipe") {
		t.Fatalf("readGrant returned %v", err)
	}
}

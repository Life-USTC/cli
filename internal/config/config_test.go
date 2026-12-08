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

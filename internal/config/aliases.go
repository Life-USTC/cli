package config

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// An alias name also becomes a filename. Restrict names to a portable set
// that is safe to include in completion results.
var aliasName = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")

const maxAliasBytes = 64 << 10

func ValidAliasName(name string) bool {
	if !aliasName.MatchString(name) {
		return false
	}
	// Windows reserves these names even when they have an extension.
	if name == "con" || name == "prn" || name == "aux" || name == "nul" {
		return false
	}
	if len(name) == 4 && (strings.HasPrefix(name, "com") || strings.HasPrefix(name, "lpt")) {
		return name[3] < '1' || name[3] > '9'
	}
	return true
}

func aliasDir() string { return filepath.Join(configPath(), "aliases") }

func aliasPath(name string) (string, error) {
	if !ValidAliasName(name) {
		return "", errors.New("alias name must use up to 48 lowercase letters, digits or hyphens, starting with a letter")
	}
	return filepath.Join(aliasDir(), name+".json"), nil
}

// LoadAlias returns nil when the name has no definition.
func LoadAlias(name string) ([]string, error) {
	path, err := aliasPath(name)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxAliasBytes {
		return nil, errors.New("invalid alias file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxAliasBytes+1))
	if err != nil {
		return nil, err
	}
	var args []string
	if len(data) > maxAliasBytes || json.Unmarshal(data, &args) != nil || len(args) == 0 {
		return nil, errors.New("invalid alias command")
	}
	return args, nil
}

// AliasNames only reads the directory. It does not read definitions or create
// a configuration directory on demand. os.ReadDir sorts names lexically.
func AliasNames() ([]string, error) {
	entries, err := os.ReadDir(aliasDir())
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if ok && entry.Type().IsRegular() && ValidAliasName(name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// SaveAlias atomically replaces one private definition. Separate files let
// independent writers update different aliases without losing either change.
func SaveAlias(name string, args []string) error {
	path, err := aliasPath(name)
	if err != nil {
		return err
	}
	rendered, err := json.MarshalIndent(args, "", "  ")
	if err != nil {
		return err
	}
	if len(args) == 0 || len(rendered)+1 > maxAliasBytes {
		return errors.New("alias command is empty or exceeds 64 KiB")
	}
	if err := os.MkdirAll(aliasDir(), 0o700); err != nil {
		return err
	}
	return atomicWriteJSON(path, args, 0o600)
}

// DeleteAlias removes one definition without changing other aliases.
func DeleteAlias(name string) (bool, error) {
	path, err := aliasPath(name)
	if err != nil {
		return false, err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

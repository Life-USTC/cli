//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris || windows)

package config

import (
	"errors"
	"os"
)

func tryConfigFileLock(_ *os.File) (func(), error) {
	return nil, errors.New("credential locking is unavailable on this platform")
}

func readCredentialFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

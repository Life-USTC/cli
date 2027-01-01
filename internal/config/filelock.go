package config

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

func lockConfigFile(ctx context.Context, path string, create bool) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	// Keep a stable file name and inode. Removing the file can let a new opener
	// take a different lock while old processes still hold or wait on this one.
	acquired := false
	defer func() {
		if !acquired {
			_ = file.Close()
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		unlock, err := tryConfigFileLock(file)
		if err != nil {
			return nil, err
		}
		if unlock != nil {
			if err := ctx.Err(); err != nil {
				unlock()
				return nil, err
			}
			acquired = true
			return func() {
				unlock()
				_ = file.Close()
			}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

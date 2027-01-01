//go:build !linux

package portal

import (
	"context"
	"errors"
	"os"

	"github.com/zalando/go-keyring"
)

const (
	storageHint    = "Check that the system keyring is available and unlocked"
	keyringService = "ustc-portal"
	keyringAccount = "default"
)

type systemStore struct{}

func (systemStore) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err := keyring.Get(keyringService, keyringAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, os.ErrNotExist
	}
	return []byte(value), err
}

func (systemStore) Save(ctx context.Context, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := keyring.Set(keyringService, keyringAccount, string(data))
	if errors.Is(err, keyring.ErrSetDataTooBig) {
		return errCapacity
	}
	return err
}

func (systemStore) Delete(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := keyring.Delete(keyringService, keyringAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

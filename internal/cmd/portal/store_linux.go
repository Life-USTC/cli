package portal

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const (
	storageHint    = "Check private file permissions and systemd-creds --user support"
	linuxStoreName = "ustc-portal"
	linuxStoreFile = "credential.cred"
	linuxStoreMax  = 128 << 10
)

var (
	errLinuxStoreMode = errors.New("portal credential store requires a private directory and a private regular file")
	errLinuxStoreData = errors.New("portal credential has an invalid size")
	errLinuxStoreTool = errors.New("portal credential encryption or decryption failed using systemd-creds")
)

type systemStore struct{}

func (systemStore) Load(ctx context.Context) ([]byte, error) {
	dir, err := openLinuxStore(false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()

	file, err := openLinuxCredential(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	ciphertext, err := io.ReadAll(io.LimitReader(file, linuxStoreMax+1))
	if err != nil {
		return nil, err
	}
	return linuxCredentialCommand(ctx, "decrypt", ciphertext)
}

func (systemStore) Save(ctx context.Context, data []byte) error {
	ciphertext, err := linuxCredentialCommand(ctx, "encrypt", data)
	if err != nil {
		return err
	}
	dir, err := openLinuxStore(true)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()

	if err := checkLinuxCredential(dir); err != nil {
		return err
	}

	dirfd := int(dir.Fd())
	name := ".credential-" + rand.Text()
	fd, err := syscall.Openat(dirfd, name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Unlinkat(dirfd, name) }()
	tmp := os.NewFile(uintptr(fd), name)
	if _, err := tmp.Write(ciphertext); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := syscall.Renameat(dirfd, name, dirfd, linuxStoreFile); err != nil {
		return err
	}
	return dir.Sync()
}

func (systemStore) Delete(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := openLinuxStore(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()

	if err := checkLinuxCredential(dir); err != nil {
		return err
	}
	err = syscall.Unlinkat(int(dir.Fd()), linuxStoreFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return dir.Sync()
}

func openLinuxStore(create bool) (*os.File, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(config, linuxStoreName)
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return checkedLinuxFile(fd, linuxStoreName, syscall.S_IFDIR|0700)
}

func openLinuxCredential(dir *os.File) (*os.File, error) {
	fd, err := syscall.Openat(int(dir.Fd()), linuxStoreFile, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return checkedLinuxFile(fd, linuxStoreFile, syscall.S_IFREG|0600)
}

func checkedLinuxFile(fd int, name string, mode uint32) (*os.File, error) {
	file := os.NewFile(uintptr(fd), name)
	var info syscall.Stat_t
	if err := syscall.Fstat(fd, &info); err != nil {
		_ = file.Close()
		return nil, err
	}
	if uint32(info.Mode) != mode || info.Uid != uint32(os.Geteuid()) ||
		(mode&syscall.S_IFMT == syscall.S_IFREG && info.Nlink != 1) {
		_ = file.Close()
		return nil, errLinuxStoreMode
	}
	return file, nil
}

func checkLinuxCredential(dir *os.File) error {
	file, err := openLinuxCredential(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func linuxCredentialCommand(ctx context.Context, operation string, data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > linuxStoreMax {
		return nil, errLinuxStoreData
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-creds", operation, "--user",
		"--name="+linuxStoreName, "--no-ask-password", "--newline=no", "-", "-")
	// The only input is the record on the pipe. Do not pass authentication
	// environment variables or a caller's systemd configuration to the child.
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errLinuxStoreTool
	}
	if len(out) == 0 || len(out) > linuxStoreMax {
		return nil, errLinuxStoreData
	}
	return out, nil
}

package cmdutil

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/spf13/cobra"
)

// DownloadOptions keeps binary stdout separate from saved-file metadata.
type DownloadOptions struct {
	path string
}

// DownloadOutput reports the saved file path and byte count.
type DownloadOutput struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func (opts *DownloadOptions) AddFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&opts.path, "output", "o", "", "Save to a file instead of stdout (use --json for path and byte count)")
	_ = cmd.MarkFlagFilename("output")
}

func (opts DownloadOptions) Validate(cmd *cobra.Command) error {
	if cmd.Flags().Changed("output") && strings.TrimSpace(opts.path) == "" {
		return fmt.Errorf("--output requires a file path")
	}
	if opts.path == "" && output.IsJSON() {
		return fmt.Errorf("use --output FILE with --json or --jq to read download metadata")
	}
	return nil
}

// Save owns the response body. Buffer stdout and validated payloads so a short
// read cannot emit an incomplete result. Other file downloads stream to disk.
func (opts DownloadOptions) Save(resp *http.Response, validate func([]byte) error) error {
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed (HTTP %d %s)", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	var data io.Reader = resp.Body
	if opts.path == "" || validate != nil {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("download failed: %w", err)
		}
		if validate != nil {
			if err := validate(body); err != nil {
				return err
			}
		}
		if opts.path == "" {
			_, err := os.Stdout.Write(body)
			return err
		}
		data = bytes.NewReader(body)
	}
	size, err := WriteFileAtomic(opts.path, data, 0o600)
	if err != nil {
		return fmt.Errorf("could not save %s: %w", opts.path, err)
	}
	if output.IsJSON() {
		if err := output.JSON(DownloadOutput{Path: opts.path, Bytes: size}); err != nil {
			return fmt.Errorf("saved %s, but could not print metadata: %w", opts.path, err)
		}
		return nil
	}
	output.Success("Saved to " + opts.path)
	return nil
}

// WriteFileAtomic replaces a writable regular file only after a complete write.
// It preserves existing permissions and refuses to replace a symlink.
func WriteFileAtomic(path string, data io.Reader, mode os.FileMode) (int64, error) {
	info, err := os.Lstat(path)
	switch {
	case err != nil && !os.IsNotExist(err):
		return 0, err
	case err == nil && !info.Mode().IsRegular():
		return 0, fmt.Errorf("destination must be a regular file")
	case err == nil && info.Mode().Perm()&0o222 == 0:
		return 0, fmt.Errorf("destination is read-only: %w", os.ErrPermission)
	}

	if info != nil {
		mode = info.Mode().Perm()
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".life-ustc-*")
	if err != nil {
		return 0, err
	}
	name := file.Name()
	defer func() { _ = os.Remove(name) }()
	size, err := io.Copy(file, data)
	if err == nil {
		err = file.Chmod(mode)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	return size, os.Rename(name, path)
}

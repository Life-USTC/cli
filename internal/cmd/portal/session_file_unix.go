//go:build unix

package portal

import (
	"os"
	"syscall"
)

func openSessionFile(path string) (*os.File, error) {
	// Open without waiting for a writer so that even a path naming a FIFO
	// can be rejected by the regular-file check on the opened descriptor.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errSessionFile
	}
	return file, nil
}

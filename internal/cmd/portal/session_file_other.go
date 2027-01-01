//go:build !unix

package portal

import (
	"errors"
	"os"
)

func openSessionFile(_ string) (*os.File, error) {
	return nil, errors.New("USTC_PORTAL_SESSION_FILE requires Unix file permissions. Unset it and use a saved portal login, or use USTC_PORTAL_TOKEN and USTC_IDENTITY")
}

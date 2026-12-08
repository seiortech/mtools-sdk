//go:build darwin || linux

package bindiscover

import (
	"os"
	"os/user"
	"path/filepath"
)

func realUserHome() string {
	// user.Current reads /etc/passwd (or getpwuid) by UID, bypassing overridden $HOME in sidecars.
	if u, err := user.Current(); err == nil && u != nil && filepath.IsAbs(u.HomeDir) {
		return filepath.Clean(u.HomeDir)
	}
	if h, err := os.UserHomeDir(); err == nil && filepath.IsAbs(h) {
		return filepath.Clean(h)
	}
	return ""
}

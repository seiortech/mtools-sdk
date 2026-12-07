//go:build !windows && !darwin && !linux

package bindiscover

import (
	"os"
	"path/filepath"
	"strings"
)

func platformSearchLocations(_ []string) []searchLocation {
	var locs []searchLocation
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		entry = strings.TrimSpace(entry)
		if entry == "" || !filepath.IsAbs(entry) {
			continue
		}
		locs = append(locs, searchLocation{
			dir:    filepath.Clean(entry),
			source: SourcePath,
		})
	}
	return locs
}

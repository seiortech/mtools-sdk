//go:build darwin

package bindiscover

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

func platformSearchLocations(names []string) []searchLocation {
	locs := make([]searchLocation, 0, 16)

	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		entry = strings.TrimSpace(entry)
		if entry == "" || !filepath.IsAbs(entry) {
			continue
		}
		clean := filepath.Clean(entry)
		locs = append(locs, searchLocation{
			dir:    clean,
			source: classifyDarwinDirSource(clean, SourcePath),
		})
	}

	locs = append(locs,
		searchLocation{dir: "/opt/homebrew/bin", source: SourceHomebrew},
		searchLocation{dir: "/usr/local/bin", source: SourceSystem},
		searchLocation{dir: "/opt/local/bin", source: SourceMacPorts},
		searchLocation{dir: "/usr/bin", source: SourceSystem},
		searchLocation{dir: "/bin", source: SourceSystem},
	)

	if home := realUserHome(); home != "" {
		locs = append(locs,
			searchLocation{dir: filepath.Join(home, ".local", "bin"), source: SourceCustom},
			searchLocation{dir: filepath.Join(home, "bin"), source: SourceCustom},
		)
		if hasAnyName(names, "soffice", "libreoffice") {
			locs = append(locs, searchLocation{
				dir:    filepath.Join(home, "Applications", "LibreOffice.app", "Contents", "MacOS"),
				source: SourceSystem,
			})
		}
	}

	if hasAnyName(names, "soffice", "libreoffice") {
		locs = append(locs, searchLocation{
			dir:    "/Applications/LibreOffice.app/Contents/MacOS",
			source: SourceSystem,
		})
	}

	return locs
}

func classifyDarwinDirSource(dir string, fallback Source) Source {
	switch {
	case dir == "/opt/homebrew/bin" || strings.HasPrefix(dir, "/opt/homebrew/"):
		return SourceHomebrew
	case dir == "/opt/local/bin" || strings.HasPrefix(dir, "/opt/local/"):
		return SourceMacPorts
	case dir == "/usr/bin" || dir == "/bin":
		return SourceSystem
	default:
		return fallback
	}
}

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

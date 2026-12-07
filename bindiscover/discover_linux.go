//go:build linux

package bindiscover

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

func platformSearchLocations(names []string) []searchLocation {
	_ = names
	locs := make([]searchLocation, 0, 16)

	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		entry = strings.TrimSpace(entry)
		if entry == "" || !filepath.IsAbs(entry) {
			continue
		}
		clean := filepath.Clean(entry)
		locs = append(locs, searchLocation{
			dir:    clean,
			source: classifyLinuxDirSource(clean, SourcePath),
		})
	}

	locs = append(locs,
		searchLocation{dir: "/usr/local/bin", source: SourceSystem},
		searchLocation{dir: "/usr/bin", source: SourceSystem},
		searchLocation{dir: "/bin", source: SourceSystem},
		searchLocation{dir: "/snap/bin", source: SourceSnap},
		searchLocation{dir: "/var/lib/flatpak/exports/bin", source: SourceFlatpak},
		searchLocation{dir: "/home/linuxbrew/.linuxbrew/bin", source: SourceLinuxbrew},
	)

	if home := realUserHome(); home != "" {
		locs = append(locs,
			searchLocation{dir: filepath.Join(home, ".local", "bin"), source: SourceCustom},
			searchLocation{dir: filepath.Join(home, "bin"), source: SourceCustom},
			searchLocation{dir: filepath.Join(home, ".local", "share", "flatpak", "exports", "bin"), source: SourceFlatpak},
		)
	}

	return locs
}

func classifyLinuxDirSource(dir string, fallback Source) Source {
	switch {
	case dir == "/snap/bin" || strings.HasPrefix(dir, "/snap/"):
		return SourceSnap
	case strings.Contains(dir, "/flatpak/exports/bin"):
		return SourceFlatpak
	case strings.HasPrefix(dir, "/home/linuxbrew/"):
		return SourceLinuxbrew
	case dir == "/usr/bin" || dir == "/bin":
		return SourceSystem
	default:
		return fallback
	}
}

func realUserHome() string {
	if u, err := user.Current(); err == nil && u != nil && filepath.IsAbs(u.HomeDir) {
		return filepath.Clean(u.HomeDir)
	}
	if h, err := os.UserHomeDir(); err == nil && filepath.IsAbs(h) {
		return filepath.Clean(h)
	}
	return ""
}

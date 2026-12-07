package bindiscover

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

// Source identifies where an external executable was discovered.
type Source string

const (
	SourceConfigured  Source = "configured"
	SourceSharedTools Source = "shared_tools"
	SourcePluginData  Source = "plugin_data"
	SourcePath        Source = "path"
	SourceWinGet      Source = "winget"
	SourceScoop       Source = "scoop"
	SourceChocolatey  Source = "chocolatey"
	SourceHomebrew    Source = "homebrew"
	SourceMacPorts    Source = "macports"
	SourceSnap        Source = "snap"
	SourceFlatpak     Source = "flatpak"
	SourceLinuxbrew   Source = "linuxbrew"
	SourceSystem      Source = "system"
	SourceCustom      Source = "custom"
)

// Label returns a human-readable display label for s.
func (s Source) Label() string {
	switch s {
	case SourceConfigured:
		return "Configured"
	case SourceSharedTools:
		return "Shared Tools"
	case SourcePluginData:
		return "Plugin Data"
	case SourcePath:
		return "PATH"
	case SourceWinGet:
		return "WinGet"
	case SourceScoop:
		return "Scoop"
	case SourceChocolatey:
		return "Chocolatey"
	case SourceHomebrew:
		return "Homebrew"
	case SourceMacPorts:
		return "MacPorts"
	case SourceSnap:
		return "Snap"
	case SourceFlatpak:
		return "Flatpak"
	case SourceLinuxbrew:
		return "Linuxbrew"
	case SourceSystem:
		return "System"
	case SourceCustom:
		return "Custom"
	default:
		if s == "" {
			return "Unknown"
		}
		return string(s)
	}
}

// Candidate represents a validated, deduplicated executable discovered on disk.
type Candidate struct {
	Path          string
	CanonicalPath string
	Source        Source
	Version       string
	VersionRaw    string
}

// Spec configures what binary names and locations to scan.
type Spec struct {
	// Names lists executable base names to search for (e.g. ["ffmpeg"] or ["soffice", "libreoffice"]).
	Names []string

	// ConfiguredPath is an optional currently configured absolute path (checked first).
	ConfiguredPath string

	// SharedToolsDir is the host's shared managed tools directory (root and bin/ are checked).
	SharedToolsDir string

	// PluginDataDir is the plugin's private data directory (root and bin/ are checked).
	PluginDataDir string

	// ExtraDirs lists optional additional absolute directories to search (labeled SourceCustom).
	ExtraDirs []string

	// VersionArgs overrides the CLI flags used when ProbeVersion is true.
	// When empty, defaults to ["-version"] for ffmpeg/ffprobe and ["--version"] otherwise.
	VersionArgs []string

	// ProbeVersion runs a bounded parallel version probe for each unique candidate.
	ProbeVersion bool
}

// Discoverer locates installed external binaries across managed dirs, PATH, and OS package managers.
type Discoverer interface {
	Discover(ctx context.Context, spec Spec) []Candidate
}

type defaultDiscoverer struct{}

// Default returns the standard OS-aware Discoverer.
func Default() Discoverer {
	return defaultDiscoverer{}
}

// Discover scans for installed executables matching spec using the default Discoverer.
func Discover(ctx context.Context, spec Spec) []Candidate {
	return Default().Discover(ctx, spec)
}

type searchLocation struct {
	dir           string
	source        Source
	maxDepth      int
	scoopAppsRoot bool // fast-path for <scoop>/apps/<pkg>/current[/bin]
}

const maxWalkEntriesPerRoot = 2048

func (defaultDiscoverer) Discover(ctx context.Context, spec Spec) []Candidate {
	return discoverWithLocations(ctx, spec, platformSearchLocations)
}

func discoverWithLocations(
	ctx context.Context,
	spec Spec,
	platformLocs func(names []string) []searchLocation,
) []Candidate {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil
	}

	names := sanitizeNames(spec.Names)
	if len(names) == 0 && strings.TrimSpace(spec.ConfiguredPath) == "" {
		return nil
	}

	col := newCandidateCollector()

	// 1. Explicitly configured path
	if cfg := strings.TrimSpace(spec.ConfiguredPath); cfg != "" && filepath.IsAbs(cfg) {
		col.tryAdd(filepath.Clean(cfg), SourceConfigured)
	}

	if len(names) > 0 {
		// 2. Shared tools directory (root and bin/)
		if sd := cleanAbsDir(spec.SharedToolsDir); sd != "" {
			scanDirDirect(ctx, col, sd, SourceSharedTools, names)
			scanDirDirect(ctx, col, filepath.Join(sd, "bin"), SourceSharedTools, names)
		}

		// 3. Plugin data directory (root and bin/)
		if pd := cleanAbsDir(spec.PluginDataDir); pd != "" {
			scanDirDirect(ctx, col, pd, SourcePluginData, names)
			scanDirDirect(ctx, col, filepath.Join(pd, "bin"), SourcePluginData, names)
		}

		// 4. Caller-supplied extra directories
		for _, extra := range spec.ExtraDirs {
			if ctx.Err() != nil {
				break
			}
			if d := cleanAbsDir(extra); d != "" {
				scanDirDirect(ctx, col, d, SourceCustom, names)
			}
		}

		// 5. OS PATH, package managers, and standard system directories
		if platformLocs != nil {
			visitedDirs := make(map[string]bool)
			for _, loc := range platformLocs(names) {
				if ctx.Err() != nil {
					break
				}
				d := cleanAbsDir(loc.dir)
				if d == "" {
					continue
				}
				dirKey := dedupDirKey(d, loc.maxDepth, loc.scoopAppsRoot)
				if visitedDirs[dirKey] {
					continue
				}
				visitedDirs[dirKey] = true

				switch {
				case loc.scoopAppsRoot:
					scanScoopAppsRoot(ctx, col, d, loc.source, names)
				case loc.maxDepth > 0:
					scanDirBounded(ctx, col, d, loc.source, names, loc.maxDepth)
				default:
					scanDirDirect(ctx, col, d, loc.source, names)
				}
			}
		}
	}

	results := col.candidates
	if spec.ProbeVersion && len(results) > 0 && ctx.Err() == nil {
		probeVersions(ctx, results, spec.VersionArgs)
	}
	return results
}

type candidateCollector struct {
	candidates []Candidate
	seenCanon  map[string]bool
	seenInfos  []os.FileInfo
}

func newCandidateCollector() *candidateCollector {
	return &candidateCollector{
		seenCanon: make(map[string]bool),
	}
}

func (c *candidateCollector) tryAdd(path string, source Source) bool {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return false
	}
	info, ok := isValidExecutable(clean)
	if !ok {
		return false
	}
	canon := canonicalPath(clean)
	key := canonicalKey(canon)
	if c.seenCanon[key] {
		return false
	}
	for _, existing := range c.seenInfos {
		if os.SameFile(info, existing) {
			c.seenCanon[key] = true
			return false
		}
	}
	c.seenCanon[key] = true
	c.seenInfos = append(c.seenInfos, info)
	c.candidates = append(c.candidates, Candidate{
		Path:          clean,
		CanonicalPath: canon,
		Source:        source,
	})
	return true
}

func scanDirDirect(ctx context.Context, col *candidateCollector, dir string, source Source, names []string) {
	if ctx.Err() != nil {
		return
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return
		}
		variants := executableFileVariants(name)
		for _, v := range variants {
			cand := filepath.Join(dir, v)
			if col.tryAdd(cand, source) {
				// Prefer the highest-priority variant (e.g. .exe over .cmd/.bat) in the same directory.
				break
			}
			// Even if already seen via symlink dedup, stop trying lower-priority shims if this file exists.
			if _, ok := isValidExecutable(cand); ok {
				break
			}
		}
	}
}

// scanScoopAppsRoot checks <appsRoot>/<app>/current and <appsRoot>/<app>/current/bin
// without recursively walking old archived Scoop versions.
func scanScoopAppsRoot(ctx context.Context, col *candidateCollector, appsRoot string, source Source, names []string) {
	entries, err := os.ReadDir(appsRoot)
	if err != nil {
		return
	}
	count := 0
	for _, e := range entries {
		if ctx.Err() != nil || count >= maxWalkEntriesPerRoot {
			return
		}
		count++
		if !e.IsDir() && e.Type()&os.ModeSymlink == 0 {
			continue
		}
		cur := filepath.Join(appsRoot, e.Name(), "current")
		scanDirDirect(ctx, col, filepath.Join(cur, "bin"), source, names)
		scanDirDirect(ctx, col, cur, source, names)
	}
}

// scanDirBounded walks dir up to maxDepth subdirectories deep looking for matching executables.
func scanDirBounded(ctx context.Context, col *candidateCollector, root string, source Source, names []string, maxDepth int) {
	type frame struct {
		dir   string
		depth int
	}
	queue := []frame{{dir: root, depth: 0}}
	visitedEntries := 0

	for len(queue) > 0 {
		if ctx.Err() != nil || visitedEntries >= maxWalkEntriesPerRoot {
			return
		}
		cur := queue[0]
		queue = queue[1:]

		scanDirDirect(ctx, col, cur.dir, source, names)
		if cur.depth >= maxDepth {
			continue
		}
		entries, err := os.ReadDir(cur.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if ctx.Err() != nil || visitedEntries >= maxWalkEntriesPerRoot {
				return
			}
			visitedEntries++
			if !e.IsDir() {
				continue
			}
			queue = append(queue, frame{
				dir:   filepath.Join(cur.dir, e.Name()),
				depth: cur.depth + 1,
			})
		}
	}
}

func executableFileVariants(name string) []string {
	if runtime.GOOS != "windows" {
		return []string{name}
	}
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		return []string{name}
	}
	return []string{name + ".exe", name + ".cmd", name + ".bat"}
}

func isValidExecutable(path string) (os.FileInfo, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, false
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return nil, false
	}
	return info, true
}

func canonicalPath(path string) string {
	clean := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return clean
}

func canonicalKey(canon string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(canon)
	}
	return canon
}

func dedupDirKey(dir string, maxDepth int, scoopApps bool) string {
	k := dir
	if runtime.GOOS == "windows" {
		k = strings.ToLower(k)
	}
	if scoopApps {
		return k + "|scoop"
	}
	if maxDepth > 0 {
		return k + "|walk"
	}
	return k
}

func cleanAbsDir(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" || !filepath.IsAbs(p) {
		return ""
	}
	return filepath.Clean(p)
}

func sanitizeNames(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, n := range raw {
		s := strings.TrimSpace(n)
		if s == "" || s == "." || s == ".." {
			continue
		}
		if strings.ContainsAny(s, `/\:`) || strings.ContainsRune(s, 0) || strings.ContainsFunc(s, unicode.IsControl) {
			continue
		}
		key := s
		if runtime.GOOS == "windows" {
			key = strings.ToLower(s)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func hasAnyName(names []string, targets ...string) bool {
	for _, n := range names {
		ln := strings.ToLower(strings.TrimSuffix(n, ".exe"))
		for _, t := range targets {
			if ln == strings.ToLower(t) {
				return true
			}
		}
	}
	return false
}

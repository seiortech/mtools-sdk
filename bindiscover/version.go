package bindiscover

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultProbeTimeout = 5 * time.Second
	maxProbeWorkers     = 4
	maxProbeOutputBytes = 8192
	maxVersionRawBytes  = 256
)

var (
	reFFmpegVersion      = regexp.MustCompile(`(?i)\b(?:ffmpeg|ffprobe)\s+version\s+(\S+)`)
	reLeadingSemver      = regexp.MustCompile(`^[nvNV]?(\d+(?:\.\d+){1,3})`)
	reLibreOfficeVersion = regexp.MustCompile(`(?i)\bLibreOffice\s+(\d+(?:\.\d+){1,3})`)
	rePdftoppmVersion    = regexp.MustCompile(`(?i)\bpdftoppm\s+version\s+(\d+(?:\.\d+){1,3})`)
	reDateVersion        = regexp.MustCompile(`\b(\d{4}\.\d{2}\.\d{2}(?:\.\d+)?)\b`)
	reGenericSemver      = regexp.MustCompile(`(?i)\bv?(\d+\.\d+(?:\.\d+){0,2})\b`)
)

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := l.max - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = l.buf.Write(p[:rem])
		} else {
			_, _ = l.buf.Write(p)
		}
	}
	// Report full write so the child process does not block on broken pipe before exit.
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func probeVersions(ctx context.Context, candidates []Candidate, versionArgs []string) {
	if len(candidates) == 0 || ctx.Err() != nil {
		return
	}
	workers := maxProbeWorkers
	if len(candidates) < workers {
		workers = len(candidates)
	}
	jobs := make(chan int, len(candidates))
	for i := range candidates {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				raw, ver := probeSingleBinaryVersion(ctx, candidates[idx].Path, versionArgs)
				candidates[idx].VersionRaw = raw
				candidates[idx].Version = ver
			}
		}()
	}
	wg.Wait()
}

func defaultVersionArgsFor(binPath string) []string {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(binPath), filepath.Ext(binPath)))
	switch base {
	case "ffmpeg", "ffprobe":
		return []string{"-version"}
	default:
		return []string{"--version"}
	}
}

func probeSingleBinaryVersion(ctx context.Context, binPath string, versionArgs []string) (rawLine, parsed string) {
	args := versionArgs
	if len(args) == 0 {
		args = defaultVersionArgsFor(binPath)
	}
	pctx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(pctx, binPath, args...)
	prepareProbeCommand(cmd)

	out := &limitedBuffer{max: maxProbeOutputBytes}
	cmd.Stdout = out
	cmd.Stderr = out
	_ = cmd.Run()

	text := out.String()
	rawLine = firstNonEmptyLine(text)
	if len(rawLine) > maxVersionRawBytes {
		rawLine = rawLine[:maxVersionRawBytes]
	}
	parsed = ParseVersion(filepath.Base(binPath), text)
	return rawLine, parsed
}

func firstNonEmptyLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		clean := sanitizeSingleLine(line)
		if clean != "" {
			return clean
		}
	}
	return ""
}

func sanitizeSingleLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// ParseVersion extracts a clean version token from tool --version / -version output.
func ParseVersion(binName, output string) string {
	first := firstNonEmptyLine(output)
	if first == "" {
		return ""
	}
	stem := strings.ToLower(strings.TrimSuffix(filepath.Base(binName), filepath.Ext(binName)))

	switch stem {
	case "ffmpeg", "ffprobe":
		if m := reFFmpegVersion.FindStringSubmatch(first); len(m) == 2 {
			tok := strings.TrimSpace(m[1])
			upper := strings.ToUpper(tok)
			if strings.HasPrefix(upper, "N-") || strings.HasPrefix(upper, "GIT-") {
				if len(tok) > 32 {
					tok = tok[:32]
				}
				return tok
			}
			if sm := reLeadingSemver.FindStringSubmatch(tok); len(sm) == 2 {
				return sm[1]
			}
			if len(tok) > 32 {
				tok = tok[:32]
			}
			return tok
		}
	case "yt-dlp":
		if m := reDateVersion.FindStringSubmatch(first); len(m) == 2 {
			return m[1]
		}
	case "soffice", "libreoffice":
		if m := reLibreOfficeVersion.FindStringSubmatch(first); len(m) == 2 {
			return m[1]
		}
	case "pdftoppm":
		if m := rePdftoppmVersion.FindStringSubmatch(first); len(m) == 2 {
			return m[1]
		}
	}

	// Generic fallbacks (also handles sd-cli and unexpected output formats).
	if m := reFFmpegVersion.FindStringSubmatch(first); len(m) == 2 {
		if sm := reLeadingSemver.FindStringSubmatch(m[1]); len(sm) == 2 {
			return sm[1]
		}
	}
	if m := reLibreOfficeVersion.FindStringSubmatch(first); len(m) == 2 {
		return m[1]
	}
	if m := reDateVersion.FindStringSubmatch(first); len(m) == 2 {
		return m[1]
	}
	if m := reGenericSemver.FindStringSubmatch(first); len(m) == 2 {
		return m[1]
	}
	return ""
}

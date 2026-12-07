package shell

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// ErrInvalidPath indicates an empty, relative, malformed, or disallowed path/URL.
	ErrInvalidPath = errors.New("shell: invalid path")
	// ErrNotFound indicates the target path does not exist on disk.
	ErrNotFound = errors.New("shell: path not found")
	// ErrNotDirectory indicates a non-directory path was passed to OpenFolder.
	ErrNotDirectory = errors.New("shell: path is not a directory")
	// ErrExecutable indicates OpenFile or OpenFolder refused to launch an executable,
	// script, directory, or macOS application bundle.
	ErrExecutable = errors.New("shell: refusing to execute binary or bundle")
	// ErrUnsupported indicates the current platform or desktop environment lacks
	// file-manager / URL launcher support.
	ErrUnsupported = errors.New("shell: unsupported on this platform")
	// ErrLaunchFailed indicates the OS file manager or launcher returned an error.
	ErrLaunchFailed = errors.New("shell: file manager launch failed")
)

// Opener abstracts OS file-manager reveal and launcher operations for testability.
type Opener interface {
	Reveal(ctx context.Context, path string) error
	OpenFolder(ctx context.Context, dir string) error
	OpenFile(ctx context.Context, path string) error
	OpenURL(ctx context.Context, rawURL string) error
}

type defaultOpener struct{}

// Default returns the platform Opener implementation.
func Default() Opener { return defaultOpener{} }

// Reveal highlights path inside its parent folder in the OS file manager.
// If path is a filesystem root directory, it opens the root directory instead.
func Reveal(ctx context.Context, path string) error {
	return Default().Reveal(ctx, path)
}

// OpenFolder opens an existing non-bundle directory in the OS file manager.
func OpenFolder(ctx context.Context, dir string) error {
	return Default().OpenFolder(ctx, dir)
}

// OpenFile opens an existing regular, non-executable file with its default OS handler.
func OpenFile(ctx context.Context, path string) error {
	return Default().OpenFile(ctx, path)
}

// OpenURL opens an http or https URL in the user's default web browser.
func OpenURL(ctx context.Context, rawURL string) error {
	return Default().OpenURL(ctx, rawURL)
}

func (o defaultOpener) Reveal(ctx context.Context, path string) error {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := CleanAbsPath(path)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return fmt.Errorf("%w: stat: %w", ErrLaunchFailed, err)
	}
	if filepath.Dir(clean) == clean && fi.IsDir() {
		return o.OpenFolder(ctx, clean)
	}
	return platformReveal(ctx, clean)
}

func (o defaultOpener) OpenFolder(ctx context.Context, dir string) error {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := CleanAbsPath(dir)
	if err != nil {
		return err
	}
	fi, err := os.Stat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return fmt.Errorf("%w: stat: %w", ErrLaunchFailed, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("%w: %s", ErrNotDirectory, filepath.Base(clean))
	}
	if IsBundleDir(clean) {
		return fmt.Errorf("%w: bundle directory", ErrExecutable)
	}
	if resolved, rerr := filepath.EvalSymlinks(clean); rerr == nil && IsBundleDir(resolved) {
		return fmt.Errorf("%w: bundle directory", ErrExecutable)
	}
	return platformOpenFolder(ctx, clean)
}

func (o defaultOpener) OpenFile(ctx context.Context, path string) error {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := CleanAbsPath(path)
	if err != nil {
		return err
	}
	if IsBundleDir(clean) || IsExecutableExt(clean) {
		return fmt.Errorf("%w: disallowed file type", ErrExecutable)
	}
	lfi, err := os.Lstat(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return fmt.Errorf("%w: stat: %w", ErrLaunchFailed, err)
	}
	target := clean
	if lfi.Mode()&os.ModeSymlink != 0 {
		resolved, rerr := filepath.EvalSymlinks(clean)
		if rerr != nil {
			if errors.Is(rerr, os.ErrNotExist) {
				return fmt.Errorf("%w: %w", ErrNotFound, rerr)
			}
			return fmt.Errorf("%w: resolve symlink: %w", ErrLaunchFailed, rerr)
		}
		target = filepath.Clean(resolved)
		if IsBundleDir(target) || IsExecutableExt(target) {
			return fmt.Errorf("%w: symlink target is disallowed", ErrExecutable)
		}
	}
	fi, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return fmt.Errorf("%w: stat: %w", ErrLaunchFailed, err)
	}
	if fi.IsDir() {
		return fmt.Errorf("%w: target is a directory", ErrExecutable)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%w: target is not a regular file", ErrInvalidPath)
	}
	// On Unix, reject extensionless binaries with executable bits set.
	if runtime.GOOS != "windows" && filepath.Ext(target) == "" && fi.Mode().Perm()&0o111 != 0 {
		return fmt.Errorf("%w: extensionless executable file", ErrExecutable)
	}
	return platformOpenFile(ctx, clean)
}

func (o defaultOpener) OpenURL(ctx context.Context, rawURL string) error {
	ctx = nonNilContext(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	safeURL, err := validateURL(rawURL)
	if err != nil {
		return err
	}
	return platformOpenURL(ctx, safeURL)
}

// CleanAbsPath validates that path is a non-empty, valid UTF-8 absolute path
// free of control characters, and returns filepath.Clean(path).
func CleanAbsPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalidPath)
	}
	if !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", fmt.Errorf("%w: invalid characters in path", ErrInvalidPath)
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("%w: path must be absolute", ErrInvalidPath)
	}
	return clean, nil
}

var bundleDirExts = map[string]bool{
	".app":       true,
	".pkg":       true,
	".mpkg":      true,
	".bundle":    true,
	".framework": true,
	".plugin":    true,
	".prefpane":  true,
	".kext":      true,
	".workflow":  true,
	".action":    true,
	".saver":     true,
	".appex":     true,
	".xpc":       true,
	".wdgt":      true,
	".osax":      true,
}

// IsBundleDir reports whether path looks like a macOS application or package bundle
// directory (either by extension or by containing Contents/Info.plist).
func IsBundleDir(path string) bool {
	if path == "" {
		return false
	}
	if bundleDirExts[strings.ToLower(filepath.Ext(path))] {
		return true
	}
	if _, err := os.Lstat(filepath.Join(path, "Contents", "Info.plist")); err == nil {
		return true
	}
	return false
}

var executableExts = map[string]bool{
	// Windows executables, scripts, installers, shortcuts
	".exe": true,
	".bat": true,
	".cmd": true,
	".com": true,
	".msi": true,
	".msp": true,
	".msu": true,
	".ps1": true,
	".psm1": true,
	".psd1": true,
	".vbs": true,
	".vbe": true,
	".js":  true,
	".jse": true,
	".wsf": true,
	".wsh": true,
	".scr": true,
	".pif": true,
	".lnk": true,
	".url": true,
	".reg": true,
	".hta": true,
	".msc": true,
	".cpl": true,
	".inf": true,
	// Cross-platform Java / shell / AppleScript / Linux launchers
	".jar":         true,
	".jnlp":        true,
	".sh":          true,
	".bash":        true,
	".zsh":         true,
	".csh":         true,
	".ksh":         true,
	".fish":        true,
	".command":     true,
	".tool":        true,
	".pkg":         true,
	".mpkg":        true,
	".dmg":         true,
	".app":         true,
	".action":      true,
	".workflow":    true,
	".scpt":        true,
	".applescript": true,
	".desktop":     true,
	".appimage":    true,
	".run":         true,
	".bin":         true,
	".deb":         true,
	".rpm":         true,
	".flatpakref":  true,
}

// IsExecutableExt reports whether path has an executable, script, installer,
// bundle, or OS shortcut extension.
func IsExecutableExt(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext != "" && executableExts[ext]
}

func validateURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || !utf8.ValidString(trimmed) || strings.ContainsFunc(trimmed, unicode.IsControl) {
		return "", fmt.Errorf("%w: invalid URL", ErrInvalidPath)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidPath, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%w: URL must use http or https with a host", ErrInvalidPath)
	}
	return u.String(), nil
}

// fileURI encodes an absolute filesystem path into an RFC 8089 file:// URI.
// Single quotes are also percent-encoded so the URI is safe inside GVariant literals.
func fileURI(absPath string) string {
	slash := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := (&url.URL{Scheme: "file", Path: slash}).String()
	// Percent-encode single quotes for GVariant string safety.
	u = strings.ReplaceAll(u, "'", "%27")
	return u
}

// dbusSendFileURI encodes absPath as a file:// URI with commas percent-encoded
// as %2C so dbus-send's array:string: comma delimiter never splits the path.
func dbusSendFileURI(absPath string) string {
	return strings.ReplaceAll(fileURI(absPath), ",", "%2C")
}

func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

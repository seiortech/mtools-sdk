//go:build linux

package shell

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const linuxDBusTimeout = 3 * time.Second

// Test hooks; replaced only in package tests.
var (
	linuxLookPath = exec.LookPath
	linuxRunCmd   = runLinuxCommand
	linuxHasGUI   = hasLinuxDisplay
)

func hasLinuxDisplay() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

func platformReveal(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !linuxHasGUI() {
		return fmt.Errorf("%w: no DISPLAY or WAYLAND_DISPLAY", ErrUnsupported)
	}

	// 1. Prefer org.freedesktop.FileManager1.ShowItems to highlight the exact item.
	dbusCtx, cancel := context.WithTimeout(ctx, linuxDBusTimeout)
	defer cancel()
	if err := revealViaFileManager1(dbusCtx, clean); err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// 2. Fallback to opening the parent directory via xdg-open or gio open.
	parent := filepath.Dir(clean)
	return linuxLaunch(ctx, parent)
}

func platformOpenFolder(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !linuxHasGUI() {
		return fmt.Errorf("%w: no DISPLAY or WAYLAND_DISPLAY", ErrUnsupported)
	}
	return linuxLaunch(ctx, clean)
}

func platformOpenFile(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !linuxHasGUI() {
		return fmt.Errorf("%w: no DISPLAY or WAYLAND_DISPLAY", ErrUnsupported)
	}
	return linuxLaunch(ctx, clean)
}

func platformOpenURL(ctx context.Context, rawURL string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !linuxHasGUI() {
		return fmt.Errorf("%w: no DISPLAY or WAYLAND_DISPLAY", ErrUnsupported)
	}
	return linuxLaunch(ctx, rawURL)
}

func revealViaFileManager1(ctx context.Context, clean string) error {
	if bin, err := linuxLookPath("gdbus"); err == nil {
		uri := fileURI(clean)
		args := []string{
			"call", "--session",
			"--dest", "org.freedesktop.FileManager1",
			"--object-path", "/org/freedesktop/FileManager1",
			"--method", "org.freedesktop.FileManager1.ShowItems",
			"['" + uri + "']",
			"",
		}
		if err := linuxRunCmd(ctx, bin, args, true); err == nil {
			return nil
		}
	}
	if bin, err := linuxLookPath("dbus-send"); err == nil {
		uri := dbusSendFileURI(clean)
		args := []string{
			"--session",
			"--dest=org.freedesktop.FileManager1",
			"--type=method_call",
			"--print-reply",
			"/org/freedesktop/FileManager1",
			"org.freedesktop.FileManager1.ShowItems",
			"array:string:" + uri,
			"string:",
		}
		if err := linuxRunCmd(ctx, bin, args, true); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%w: org.freedesktop.FileManager1 unavailable", ErrLaunchFailed)
}

func linuxLaunch(ctx context.Context, target string) error {
	if bin, err := linuxLookPath("xdg-open"); err == nil {
		if err := linuxRunCmd(ctx, bin, []string{target}, false); err == nil {
			return nil
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if bin, err := linuxLookPath("gio"); err == nil {
		if err := linuxRunCmd(ctx, bin, []string{"open", target}, false); err == nil {
			return nil
		} else if ctx.Err() != nil {
			return ctx.Err()
		} else {
			return fmt.Errorf("%w: gio open: %w", ErrLaunchFailed, err)
		}
	}
	if _, err := linuxLookPath("xdg-open"); err == nil {
		return fmt.Errorf("%w: xdg-open failed", ErrLaunchFailed)
	}
	return fmt.Errorf("%w: neither xdg-open nor gio found", ErrUnsupported)
}

func runLinuxCommand(ctx context.Context, bin string, args []string, captureOutput bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if captureOutput {
		out, err := cmd.CombinedOutput()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(out) > 0 {
				return fmt.Errorf("%w: %s: %w (%s)", ErrLaunchFailed, filepath.Base(bin), err, string(out))
			}
			return fmt.Errorf("%w: %s: %w", ErrLaunchFailed, filepath.Base(bin), err)
		}
		return nil
	}
	// Do not attach stdout/stderr pipes to xdg-open/gio because spawned GUI
	// descendants can inherit those FDs and block Wait() indefinitely.
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w: %s: %w", ErrLaunchFailed, filepath.Base(bin), err)
	}
	return nil
}

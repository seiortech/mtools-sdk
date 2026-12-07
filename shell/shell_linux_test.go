//go:build linux

package shell

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLinuxRevealDBusAndFallback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "clip, 'test' #1.mp4")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	origLook := linuxLookPath
	origRun := linuxRunCmd
	origGUI := linuxHasGUI
	t.Cleanup(func() {
		linuxLookPath = origLook
		linuxRunCmd = origRun
		linuxHasGUI = origGUI
	})

	// 1. Headless session -> ErrUnsupported.
	linuxHasGUI = func() bool { return false }
	if err := Reveal(context.Background(), target); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("expected ErrUnsupported without DISPLAY/WAYLAND_DISPLAY, got %v", err)
	}
	linuxHasGUI = func() bool { return true }

	// 2. dbus-send path percent-encodes commas and single quotes.
	linuxLookPath = func(file string) (string, error) {
		if file == "dbus-send" {
			return "/usr/bin/dbus-send", nil
		}
		return "", errors.New("not found")
	}
	var gotBin string
	var gotArgs []string
	linuxRunCmd = func(_ context.Context, bin string, args []string, _ bool) error {
		gotBin = bin
		gotArgs = slices.Clone(args)
		return nil
	}
	if err := Reveal(context.Background(), target); err != nil {
		t.Fatalf("Reveal via dbus-send failed: %v", err)
	}
	if gotBin != "/usr/bin/dbus-send" {
		t.Fatalf("expected dbus-send, got %q", gotBin)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "array:string:file://") || strings.Contains(joined, "clip,") || !strings.Contains(joined, "%2C") {
		t.Fatalf("expected comma-encoded file URI in dbus-send args, got %#v", gotArgs)
	}

	// 3. D-Bus failure falls back to xdg-open on parent directory.
	linuxLookPath = func(file string) (string, error) {
		switch file {
		case "gdbus", "xdg-open":
			return "/usr/bin/" + file, nil
		default:
			return "", errors.New("not found")
		}
	}
	var calls []string
	linuxRunCmd = func(_ context.Context, bin string, args []string, _ bool) error {
		calls = append(calls, filepath.Base(bin)+":"+strings.Join(args, " "))
		if filepath.Base(bin) == "gdbus" {
			return errors.New("no FileManager1 service")
		}
		return nil
	}
	if err := Reveal(context.Background(), target); err != nil {
		t.Fatalf("Reveal fallback to xdg-open failed: %v", err)
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "gdbus:") || calls[1] != "xdg-open:"+dir {
		t.Fatalf("unexpected fallback call sequence: %#v", calls)
	}
}

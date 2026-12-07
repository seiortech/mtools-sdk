//go:build windows

package shell

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeWindowsShellPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`C:/Users/Alice/My Docs/file, 1.mp4`, `C:\Users\Alice\My Docs\file, 1.mp4`},
		{`\\?\C:\Users\Alice\long\path.pdf`, `C:\Users\Alice\long\path.pdf`},
		{`\\?\UNC\server\share\dir\clip.mp4`, `\\server\share\dir\clip.mp4`},
		{`\\server\share\folder\a b.png`, `\\server\share\folder\a b.png`},
	}
	for _, tc := range cases {
		if got := normalizeWindowsShellPath(tc.in); got != tc.want {
			t.Errorf("normalizeWindowsShellPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildExplorerSelectCmdLine(t *testing.T) {
	got, err := buildExplorerSelectCmdLine(`C:\Users\Alice\clip, (1) & test.mp4`)
	want := `explorer.exe /select,"C:\Users\Alice\clip, (1) & test.mp4"`
	if err != nil || got != want {
		t.Fatalf("buildExplorerSelectCmdLine = (%q, %v), want (%q, nil)", got, err, want)
	}
	if _, err := buildExplorerSelectCmdLine(`C:\bad"quote.txt`); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("expected ErrInvalidPath for embedded quote, got %v", err)
	}
}

func TestWindowsRevealNativeAndFallbackHooks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "video, final (1) & 日本語.mp4")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	origNative := winRevealNative
	origFallback := winRevealFallback
	origOpen := winShellExecuteOpen
	t.Cleanup(func() {
		winRevealNative = origNative
		winRevealFallback = origFallback
		winShellExecuteOpen = origOpen
	})

	// 1. Native SHOpenFolderAndSelectItems succeeds -> fallback not called.
	var nativeGot, fallbackGot string
	winRevealNative = func(p string) error {
		nativeGot = p
		return nil
	}
	winRevealFallback = func(_ context.Context, p string) error {
		fallbackGot = p
		return nil
	}
	if err := Reveal(context.Background(), target); err != nil {
		t.Fatalf("Reveal native failed: %v", err)
	}
	if nativeGot != target || fallbackGot != "" {
		t.Fatalf("got native=%q fallback=%q, want native=%q fallback=\"\"", nativeGot, fallbackGot, target)
	}

	// 2. Native fails -> explorer fallback succeeds.
	winRevealNative = func(string) error { return errors.New("com error") }
	winRevealFallback = func(_ context.Context, p string) error {
		fallbackGot = p
		return nil
	}
	if err := Reveal(context.Background(), target); err != nil {
		t.Fatalf("Reveal fallback failed: %v", err)
	}
	if fallbackGot != target {
		t.Fatalf("fallback got %q, want %q", fallbackGot, target)
	}

	// 3. Both fail -> ErrLaunchFailed.
	winRevealFallback = func(context.Context, string) error { return errors.New("explorer failed") }
	if err := Reveal(context.Background(), target); !errors.Is(err, ErrLaunchFailed) {
		t.Fatalf("expected ErrLaunchFailed when both fail, got %v", err)
	}

	// 4. OpenFolder, OpenFile, OpenURL dispatch through winShellExecuteOpen.
	var opened []string
	winShellExecuteOpen = func(p string) error {
		opened = append(opened, p)
		return nil
	}
	if err := OpenFolder(context.Background(), dir); err != nil {
		t.Fatalf("OpenFolder failed: %v", err)
	}
	if err := OpenFile(context.Background(), target); err != nil {
		t.Fatalf("OpenFile failed: %v", err)
	}
	if err := OpenURL(context.Background(), "https://example.com/path"); err != nil {
		t.Fatalf("OpenURL failed: %v", err)
	}
	if len(opened) != 3 || opened[0] != dir || opened[1] != target || opened[2] != "https://example.com/path" {
		t.Fatalf("unexpected opened calls: %#v", opened)
	}

	// 5. Reveal on filesystem root delegates to OpenFolder.
	opened = nil
	volRoot := filepath.VolumeName(dir) + `\`
	if err := Reveal(context.Background(), volRoot); err != nil {
		t.Fatalf("Reveal(root %q) failed: %v", volRoot, err)
	}
	if len(opened) != 1 || opened[0] != volRoot {
		t.Fatalf("expected Reveal(root) to delegate to OpenFolder, got opened=%#v", opened)
	}
}

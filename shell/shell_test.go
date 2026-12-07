package shell

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCleanAbsPath(t *testing.T) {
	dir := t.TempDir()
	unclean := dir + string(filepath.Separator) + "." + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".." + string(filepath.Separator) + "file.txt"
	want := filepath.Join(dir, "file.txt")
	got, err := CleanAbsPath(unclean)
	if err != nil || got != want {
		t.Fatalf("CleanAbsPath(%q) = (%q, %v), want (%q, nil)", unclean, got, err, want)
	}

	for _, bad := range []string{
		"",
		"   ",
		"relative/file.txt",
		".",
		filepath.Join(dir, "bad\x00name.txt"),
		filepath.Join(dir, "bad\nname.txt"),
		string([]byte{0xff, 0xfe}),
	} {
		if got, err := CleanAbsPath(bad); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("CleanAbsPath(%q) = (%q, %v), want ErrInvalidPath", bad, got, err)
		}
	}
}

func TestIsBundleDirAndExecutableExt(t *testing.T) {
	dir := t.TempDir()
	appDir := filepath.Join(dir, "Sample.app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !IsBundleDir(appDir) {
		t.Fatalf("expected %q to be detected as bundle dir", appDir)
	}

	infoBundle := filepath.Join(dir, "CustomBundle")
	if err := os.MkdirAll(filepath.Join(infoBundle, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(infoBundle, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsBundleDir(infoBundle) {
		t.Fatalf("expected %q with Contents/Info.plist to be detected as bundle dir", infoBundle)
	}

	plainDir := filepath.Join(dir, "plain")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if IsBundleDir(plainDir) {
		t.Fatalf("expected %q not to be detected as bundle dir", plainDir)
	}

	for _, execFile := range []string{"a.exe", "A.EXE", "run.bat", "script.ps1", "hack.cmd", "link.lnk", "run.sh", "app.desktop", "tool.AppImage", "install.msi", "evil.vbs"} {
		if !IsExecutableExt(execFile) {
			t.Fatalf("expected IsExecutableExt(%q) = true", execFile)
		}
	}
	for _, safeFile := range []string{"doc.pdf", "clip.mp4", "photo.png", "audio.mp3", "notes.txt", "archive.zip", "noext"} {
		if IsExecutableExt(safeFile) {
			t.Fatalf("expected IsExecutableExt(%q) = false", safeFile)
		}
	}
}

func TestValidateURL(t *testing.T) {
	for _, good := range []string{"https://example.com", "http://example.com/a?b=1#c", "HTTPS://mtools.dev/docs"} {
		if got, err := validateURL(good); err != nil || got == "" {
			t.Fatalf("validateURL(%q) = (%q, %v), want valid URL", good, got, err)
		}
	}
	for _, bad := range []string{
		"",
		"   ",
		"file:///etc/passwd",
		"javascript:alert(1)",
		"ftp://example.com/file",
		"https://",
		"https://example.com/\nfoo",
		"not-a-url",
	} {
		if got, err := validateURL(bad); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("validateURL(%q) = (%q, %v), want ErrInvalidPath", bad, got, err)
		}
	}
}

func TestFileURIEncoding(t *testing.T) {
	p := "/tmp/my videos/clip #1, 'final' 100%?.mp4"
	got := fileURI(p)
	if !strings.HasPrefix(got, "file:///tmp/my%20videos/") {
		t.Fatalf("unexpected fileURI prefix: %q", got)
	}
	if strings.Contains(got, "'") || strings.Contains(got, "#") || strings.Contains(got, "?") || strings.Contains(got, " ") {
		t.Fatalf("fileURI left unsafe unencoded characters: %q", got)
	}
	dbus := dbusSendFileURI(p)
	if strings.Contains(dbus, ",") {
		t.Fatalf("dbusSendFileURI must percent-encode commas, got: %q", dbus)
	}
	if !strings.Contains(dbus, "%2C") {
		t.Fatalf("dbusSendFileURI missing %%2C for comma, got: %q", dbus)
	}
}

func TestValidationRejectionsBeforePlatformLaunch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Missing file / dir -> ErrNotFound
	missing := filepath.Join(dir, "does-not-exist.pdf")
	if err := Reveal(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Reveal(missing) = %v, want ErrNotFound", err)
	}
	if err := OpenFolder(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("OpenFolder(missing) = %v, want ErrNotFound", err)
	}
	if err := OpenFile(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("OpenFile(missing) = %v, want ErrNotFound", err)
	}

	// Relative path -> ErrInvalidPath
	if err := Reveal(ctx, "rel/file.txt"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("Reveal(relative) = %v, want ErrInvalidPath", err)
	}

	// OpenFolder on regular file -> ErrNotDirectory
	pdfFile := filepath.Join(dir, "report.pdf")
	if err := os.WriteFile(pdfFile, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := OpenFolder(ctx, pdfFile); !errors.Is(err, ErrNotDirectory) {
		t.Fatalf("OpenFolder(file) = %v, want ErrNotDirectory", err)
	}

	// OpenFolder on .app bundle -> ErrExecutable
	bundle := filepath.Join(dir, "Evil.app")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := OpenFolder(ctx, bundle); !errors.Is(err, ErrExecutable) {
		t.Fatalf("OpenFolder(bundle) = %v, want ErrExecutable", err)
	}

	// OpenFile on directory -> ErrExecutable
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := OpenFile(ctx, subDir); !errors.Is(err, ErrExecutable) {
		t.Fatalf("OpenFile(dir) = %v, want ErrExecutable", err)
	}

	// OpenFile on executable extension -> ErrExecutable
	exeFile := filepath.Join(dir, "bad.exe")
	if err := os.WriteFile(exeFile, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := OpenFile(ctx, exeFile); !errors.Is(err, ErrExecutable) {
		t.Fatalf("OpenFile(exe) = %v, want ErrExecutable", err)
	}

	// OpenFile on extensionless Unix executable -> ErrExecutable
	if runtime.GOOS != "windows" {
		binFile := filepath.Join(dir, "mybin")
		if err := os.WriteFile(binFile, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := OpenFile(ctx, binFile); !errors.Is(err, ErrExecutable) {
			t.Fatalf("OpenFile(unix exec) = %v, want ErrExecutable", err)
		}
	}

	// OpenURL rejects non-http(s)
	if err := OpenURL(ctx, "file:///etc/passwd"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("OpenURL(file://) = %v, want ErrInvalidPath", err)
	}

	// Canceled context short-circuits before OS invocation
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := Reveal(cctx, pdfFile); !errors.Is(err, context.Canceled) {
		t.Fatalf("Reveal(canceled) = %v, want context.Canceled", err)
	}
	if err := OpenFolder(cctx, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenFolder(canceled) = %v, want context.Canceled", err)
	}
	if err := OpenFile(cctx, pdfFile); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenFile(canceled) = %v, want context.Canceled", err)
	}
	if err := OpenURL(cctx, "https://example.com"); !errors.Is(err, context.Canceled) {
		t.Fatalf("OpenURL(canceled) = %v, want context.Canceled", err)
	}
}

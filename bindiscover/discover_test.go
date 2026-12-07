package bindiscover

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func createFakeExec(t *testing.T, path string, body []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if len(body) == 0 {
		body = []byte("fake-binary-content")
	}
	if err := os.WriteFile(path, body, 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func TestSourceLabel(t *testing.T) {
	cases := map[Source]string{
		SourceConfigured:  "Configured",
		SourceSharedTools: "Shared Tools",
		SourcePluginData:  "Plugin Data",
		SourcePath:        "PATH",
		SourceWinGet:      "WinGet",
		SourceScoop:       "Scoop",
		SourceChocolatey:  "Chocolatey",
		SourceHomebrew:    "Homebrew",
		SourceMacPorts:    "MacPorts",
		SourceSnap:        "Snap",
		SourceFlatpak:     "Flatpak",
		SourceLinuxbrew:   "Linuxbrew",
		SourceSystem:      "System",
		SourceCustom:      "Custom",
		Source(""):        "Unknown",
	}
	for src, want := range cases {
		if got := src.Label(); got != want {
			t.Errorf("Source(%q).Label() = %q, want %q", src, got, want)
		}
	}
}

func TestDiscoverPriorityAndCanonicalDedup(t *testing.T) {
	tmp := t.TempDir()
	sharedDir := filepath.Join(tmp, "shared")
	pluginDir := filepath.Join(tmp, "plugin")
	extraDir := filepath.Join(tmp, "extra")
	pkgDir := filepath.Join(tmp, "pkg")
	linkDir := filepath.Join(tmp, "links")

	sharedBin := createFakeExec(t, filepath.Join(sharedDir, exeName("ffmpeg")), nil)
	pluginBin := createFakeExec(t, filepath.Join(pluginDir, "bin", exeName("ffmpeg")), nil)
	extraBin := createFakeExec(t, filepath.Join(extraDir, exeName("ffmpeg")), nil)
	pkgBin := createFakeExec(t, filepath.Join(pkgDir, exeName("ffmpeg")), nil)

	// Create a symlink (best-effort on Windows without symlink privileges, fall back to hardlink).
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dupLink := filepath.Join(linkDir, exeName("ffmpeg"))
	linkCreated := false
	if err := os.Symlink(pkgBin, dupLink); err == nil {
		linkCreated = true
	} else if err := os.Link(pkgBin, dupLink); err == nil {
		linkCreated = true
	}

	got := discoverWithLocations(context.Background(), Spec{
		Names:          []string{"ffmpeg"},
		ConfiguredPath: sharedBin, // same file as sharedBin -> should appear once as SourceConfigured
		SharedToolsDir: sharedDir,
		PluginDataDir:  pluginDir,
		ExtraDirs:      []string{extraDir},
	}, func(_ []string) []searchLocation {
		locs := []searchLocation{
			{dir: pkgDir, source: SourceHomebrew},
		}
		if linkCreated {
			locs = append(locs, searchLocation{dir: linkDir, source: SourcePath})
		}
		return locs
	})

	if len(got) != 4 {
		t.Fatalf("expected 4 unique candidates, got %d: %+v", len(got), got)
	}
	wantOrder := []struct {
		path   string
		source Source
	}{
		{sharedBin, SourceConfigured},
		{pluginBin, SourcePluginData},
		{extraBin, SourceCustom},
		{pkgBin, SourceHomebrew},
	}
	for i, w := range wantOrder {
		if got[i].Path != w.path || got[i].Source != w.source {
			t.Errorf("candidate[%d] = (%q, %q), want (%q, %q)", i, got[i].Path, got[i].Source, w.path, w.source)
		}
		if got[i].CanonicalPath == "" {
			t.Errorf("candidate[%d].CanonicalPath is empty", i)
		}
	}
}

func TestDiscoverBoundedWalkAndScoopApps(t *testing.T) {
	tmp := t.TempDir()
	wingetPkgs := filepath.Join(tmp, "WinGet", "Packages")
	// Depth 3: Packages / Gyan.FFmpeg / ffmpeg-7.1 / bin / ffmpeg(.exe)
	deepOK := createFakeExec(t, filepath.Join(wingetPkgs, "Gyan.FFmpeg", "ffmpeg-7.1", "bin", exeName("ffmpeg")), nil)
	// Depth 4: should NOT be scanned with maxDepth=3
	tooDeep := createFakeExec(t, filepath.Join(wingetPkgs, "a", "b", "c", "d", exeName("ffmpeg")), nil)

	scoopApps := filepath.Join(tmp, "scoop", "apps")
	scoopCur := createFakeExec(t, filepath.Join(scoopApps, "ffmpeg", "current", "bin", exeName("ffmpeg")), nil)
	// Old version directory should NOT be scanned by scoopAppsRoot
	scoopOld := createFakeExec(t, filepath.Join(scoopApps, "ffmpeg", "6.0", "bin", exeName("ffmpeg")), nil)

	got := discoverWithLocations(context.Background(), Spec{
		Names: []string{"ffmpeg"},
	}, func(_ []string) []searchLocation {
		return []searchLocation{
			{dir: wingetPkgs, source: SourceWinGet, maxDepth: 3},
			{dir: scoopApps, source: SourceScoop, scoopAppsRoot: true},
		}
	})

	foundPaths := make(map[string]Source, len(got))
	for _, c := range got {
		foundPaths[c.Path] = c.Source
	}
	if foundPaths[deepOK] != SourceWinGet {
		t.Errorf("expected depth-3 WinGet binary %q, got %+v", deepOK, foundPaths)
	}
	if _, exists := foundPaths[tooDeep]; exists {
		t.Errorf("depth-4 binary %q should not be scanned when maxDepth=3", tooDeep)
	}
	if foundPaths[scoopCur] != SourceScoop {
		t.Errorf("expected Scoop current binary %q, got %+v", scoopCur, foundPaths)
	}
	if _, exists := foundPaths[scoopOld]; exists {
		t.Errorf("old Scoop version %q should not be scanned", scoopOld)
	}
}

func TestDiscoverPrefersExeOverCmdOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only .exe vs .cmd priority test")
	}
	tmp := t.TempDir()
	exePath := createFakeExec(t, filepath.Join(tmp, "ffmpeg.exe"), nil)
	_ = createFakeExec(t, filepath.Join(tmp, "ffmpeg.cmd"), nil)
	_ = createFakeExec(t, filepath.Join(tmp, "ffmpeg.bat"), nil)

	got := discoverWithLocations(context.Background(), Spec{
		Names:     []string{"ffmpeg"},
		ExtraDirs: []string{tmp},
	}, nil)

	if len(got) != 1 || got[0].Path != exePath {
		t.Fatalf("expected only %q, got %+v", exePath, got)
	}
}

func TestDiscoverRejectsInvalidNamesAndZeroByteFiles(t *testing.T) {
	tmp := t.TempDir()
	emptyPath := filepath.Join(tmp, exeName("ffmpeg"))
	if err := os.WriteFile(emptyPath, nil, 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverWithLocations(context.Background(), Spec{
		Names:     []string{"../ffmpeg", "a/b", "", "ffmpeg"},
		ExtraDirs: []string{tmp},
	}, nil)

	if len(got) != 0 {
		t.Fatalf("expected 0 candidates for invalid names / empty file, got %+v", got)
	}
}

func TestDiscoverRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tmp := t.TempDir()
	createFakeExec(t, filepath.Join(tmp, exeName("ffmpeg")), nil)

	got := discoverWithLocations(ctx, Spec{
		Names:     []string{"ffmpeg"},
		ExtraDirs: []string{tmp},
	}, nil)

	if len(got) != 0 {
		t.Fatalf("expected nil/empty result for canceled context, got %+v", got)
	}
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		bin  string
		out  string
		want string
	}{
		{
			bin:  "ffmpeg.exe",
			out:  "ffmpeg version 7.1.1-full_build-www.gyan.dev Copyright (c) 2000-2024 the FFmpeg developers\nbuilt with gcc 14.2.0",
			want: "7.1.1",
		},
		{
			bin:  "ffmpeg",
			out:  "ffmpeg version n6.1.1 Copyright (c) 2000-2023",
			want: "6.1.1",
		},
		{
			bin:  "ffmpeg",
			out:  "ffmpeg version N-117480-g9c210e5 Copyright (c) 2000-2024",
			want: "N-117480-g9c210e5",
		},
		{
			bin:  "ffprobe",
			out:  "ffprobe version 7.0.2 Copyright (c) 2007-2024",
			want: "7.0.2",
		},
		{
			bin:  "yt-dlp.exe",
			out:  "2025.02.19\n",
			want: "2025.02.19",
		},
		{
			bin:  "soffice",
			out:  "LibreOffice 24.8.3.2 48a6bac9e78268aeb42cc4ab1109b8c1\n",
			want: "24.8.3.2",
		},
		{
			bin:  "pdftoppm",
			out:  "pdftoppm version 24.08.0\nCopyright 2005-2024",
			want: "24.08.0",
		},
		{
			bin:  "sd-cli",
			out:  "sd-cli v1.4.2 (cuda)\n",
			want: "1.4.2",
		},
		{
			bin:  "unknown",
			out:  "",
			want: "",
		},
	}

	for _, tc := range cases {
		if got := ParseVersion(tc.bin, tc.out); got != tc.want {
			t.Errorf("ParseVersion(%q, %q) = %q, want %q", tc.bin, tc.out, got, tc.want)
		}
	}
}

func TestProbeVersionWithCommand(t *testing.T) {
	tmp := t.TempDir()
	var scriptPath string
	if runtime.GOOS == "windows" {
		scriptPath = createFakeExec(t, filepath.Join(tmp, "ffmpeg.cmd"), []byte("@echo off\r\necho ffmpeg version 7.1.1-full_build-www.gyan.dev Copyright\r\n"))
	} else {
		scriptPath = createFakeExec(t, filepath.Join(tmp, "ffmpeg"), []byte("#!/bin/sh\necho 'ffmpeg version 7.1.1 Copyright'\n"))
	}

	got := discoverWithLocations(context.Background(), Spec{
		Names:        []string{"ffmpeg"},
		ExtraDirs:    []string{tmp},
		ProbeVersion: true,
	}, nil)

	if len(got) != 1 {
		t.Fatalf("expected 1 candidate, got %+v", got)
	}
	if got[0].Path != scriptPath {
		t.Fatalf("path = %q, want %q", got[0].Path, scriptPath)
	}
	if got[0].Version != "7.1.1" {
		t.Errorf("Version = %q, want 7.1.1 (raw=%q)", got[0].Version, got[0].VersionRaw)
	}
	if got[0].VersionRaw == "" {
		t.Errorf("expected non-empty VersionRaw")
	}
}

func TestDefaultDiscoverNonExistentSmoke(t *testing.T) {
	got := Discover(context.Background(), Spec{
		Names: []string{"mtools_definitely_nonexistent_binary_9f8a7b6c"},
	})
	if len(got) != 0 {
		t.Fatalf("expected 0 candidates for nonexistent binary, got %+v", got)
	}
}

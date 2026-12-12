package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/seiortech/mtools-sdk/bundle"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func TestMtoolsPluginCLI(t *testing.T) {
	tmp := t.TempDir()

	// 1. Keygen
	if err := runKeygen([]string{"-out", tmp}); err != nil {
		t.Fatalf("keygen: %v", err)
	}

	keyPriv := filepath.Join(tmp, "key.priv")
	keyPub := filepath.Join(tmp, "key.pub")
	if _, err := os.Stat(keyPriv); err != nil {
		t.Fatal("missing key.priv")
	}
	if _, err := os.Stat(keyPub); err != nil {
		t.Fatal("missing key.pub")
	}

	// 2. Prepare fixture directory with binary & surfaces
	pluginDir := filepath.Join(tmp, "echo-plugin")
	binDir := filepath.Join(pluginDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}

	binPath := filepath.Join(binDir, "echo")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	manifest := pluginapi.Manifest{
		Schema:       1,
		ID:           "com.example.test",
		Name:         "Test Plugin",
		Version:      "1.0.0",
		Platform:     runtime.GOOS + "-" + runtime.GOARCH,
		Publisher:    pluginapi.Publisher{Name: "Tester"},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry:        pluginapi.Entry{Kind: "sidecar", Path: "bin/echo", Protocol: pluginapi.Protocol},
		Tools:        []pluginapi.Tool{{ID: "echo", Name: "Echo", Category: "Examples"}},
		Files: map[string]pluginapi.FileInfo{
			"bin/echo": {Executable: true},
		},
	}
	mBytes, _ := json.Marshal(manifest)
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mBytes, 0644); err != nil {
		t.Fatal(err)
	}

	surfaces := pluginapi.SurfaceDocument{
		Schema: 1,
		Tools: []pluginapi.ToolSurface{
			{
				ID: "echo",
				Fields: []pluginapi.SurfaceField{
					{ID: "text", Kind: "text", Label: "Input", Required: true},
				},
				Actions: []pluginapi.SurfaceAction{
					{ID: "echo", Label: "Echo", Inputs: []string{"text"}},
				},
			},
		},
	}
	sBytes, _ := json.Marshal(surfaces)
	surfacesPath := filepath.Join(pluginDir, "surfaces.json")
	if err := os.WriteFile(surfacesPath, sBytes, 0644); err != nil {
		t.Fatal(err)
	}

	// 3. Pack
	bundleZip := filepath.Join(tmp, "bundle.zip")
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-surfaces", surfacesPath,
		"-out", bundleZip,
	}); err != nil {
		t.Fatalf("pack: %v", err)
	}

	if _, err := os.Stat(bundleZip); err != nil {
		t.Fatal("missing bundle.zip")
	}

	// 4. Verify
	if err := runVerify([]string{"-bundle", bundleZip}); err != nil {
		t.Fatalf("verify: %v", err)
	}

	// 5. Test -bin and -platform override
	binExternal := filepath.Join(tmp, "external-bin")
	if err := os.WriteFile(binExternal, []byte("#!/bin/sh\necho external\n"), 0755); err != nil {
		t.Fatal(err)
	}
	bundleOverrideZip := filepath.Join(tmp, "override.zip")
	manifestNoFiles := pluginapi.Manifest{
		Schema:       1,
		ID:           "com.example.override",
		Name:         "Override Plugin",
		Version:      "1.0.0",
		Publisher:    pluginapi.Publisher{Name: "Tester"},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry:        pluginapi.Entry{Kind: "sidecar", Path: "bin/tool", Protocol: pluginapi.Protocol},
		Tools:        []pluginapi.Tool{{ID: "override", Name: "Override", Category: "Examples"}},
	}
	mNoFilesBytes, _ := json.Marshal(manifestNoFiles)
	manifestNoFilesPath := filepath.Join(tmp, "manifest-nofiles.json")
	if err := os.WriteFile(manifestNoFilesPath, mNoFilesBytes, 0644); err != nil {
		t.Fatal(err)
	}

	if err := runPack([]string{
		"-manifest", manifestNoFilesPath,
		"-key", keyPriv,
		"-bin", binExternal,
		"-platform", runtime.GOOS + "-" + runtime.GOARCH,
		"-out", bundleOverrideZip,
	}); err != nil {
		t.Fatalf("pack with -bin: %v", err)
	}

	if err := runVerify([]string{"-bundle", bundleOverrideZip}); err != nil {
		t.Fatalf("verify override: %v", err)
	}
}

func TestRunPackDeterministicMultiExecSurfacesAndTraversal(t *testing.T) {
	tmp := t.TempDir()
	keyDir := filepath.Join(tmp, "nested", "keys")
	if err := runKeygen([]string{"-out", keyDir}); err != nil {
		t.Fatalf("keygen nested out: %v", err)
	}
	keyPriv := filepath.Join(keyDir, "key.priv")

	pluginDir := filepath.Join(tmp, "plugin")
	if err := os.MkdirAll(filepath.Join(pluginDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pluginDir, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "bin", "main"), []byte("main"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "bin", "helper"), []byte("helper"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "assets", "note.txt"), []byte("note"), 0644); err != nil {
		t.Fatal(err)
	}

	m := pluginapi.Manifest{
		Schema:       1,
		ID:           "com.example.multi",
		Name:         "Multi Exec",
		Version:      "1.0.0",
		Platform:     runtime.GOOS + "-" + runtime.GOARCH,
		Publisher:    pluginapi.Publisher{Name: "Tester"},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry:        pluginapi.Entry{Kind: "sidecar", Path: "bin/main", Protocol: pluginapi.Protocol},
		Tools:        []pluginapi.Tool{{ID: "multi", Name: "Multi", Category: "Examples"}},
		Files: map[string]pluginapi.FileInfo{
			"bin/main":        {Executable: true},
			"bin/helper":      {Executable: true},
			"assets/note.txt": {Executable: false},
		},
	}
	mBytes, _ := json.Marshal(m)
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mBytes, 0644); err != nil {
		t.Fatal(err)
	}

	outZip := filepath.Join(tmp, "multi.zip")
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-out", outZip,
	}); err != nil {
		t.Fatalf("pack multi: %v", err)
	}

	zr, err := zip.OpenReader(outZip)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	var names []string
	modes := make(map[string]os.FileMode)
	for _, f := range zr.File {
		names = append(names, f.Name)
		modes[f.Name] = f.Mode().Perm()
	}
	wantOrder := []string{"SIGNATURE", "assets/note.txt", "bin/helper", "bin/main", "manifest.json"}
	if !slices.Equal(names, wantOrder) {
		t.Fatalf("zip entry order = %v, want %v", names, wantOrder)
	}
	if modes["bin/main"] != 0755 || modes["bin/helper"] != 0755 {
		t.Fatalf("expected 0755 for executables, got main=%o helper=%o", modes["bin/main"], modes["bin/helper"])
	}
	if modes["assets/note.txt"] != 0644 || modes["manifest.json"] != 0644 || modes["SIGNATURE"] != 0644 {
		t.Fatalf("expected 0644 for non-executables, got %+v", modes)
	}
	if err := runVerify([]string{"-bundle", outZip}); err != nil {
		t.Fatalf("verify multi: %v", err)
	}

	outZip2 := filepath.Join(tmp, "multi-2.zip")
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-out", outZip2,
	}); err != nil {
		t.Fatalf("pack multi second run: %v", err)
	}
	zip1, err := os.ReadFile(outZip)
	if err != nil {
		t.Fatal(err)
	}
	zip2, err := os.ReadFile(outZip2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(zip1, zip2) {
		t.Fatalf("expected byte-for-byte identical ZIP output across two runPack invocations")
	}

	// Explicit missing -surfaces must fail.
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-surfaces", filepath.Join(tmp, "missing-surfaces.json"),
		"-out", filepath.Join(tmp, "should-fail.zip"),
	}); err == nil {
		t.Fatalf("expected error for missing explicit -surfaces")
	}

	// Path traversal in manifest.Files must fail before ReadFile.
	badManifest := m
	badManifest.Files = map[string]pluginapi.FileInfo{
		"bin/main":       {Executable: true},
		"../secret.txt":  {Executable: false},
	}
	badBytes, _ := json.Marshal(badManifest)
	badPath := filepath.Join(pluginDir, "bad-manifest.json")
	if err := os.WriteFile(badPath, badBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := runPack([]string{
		"-manifest", badPath,
		"-key", keyPriv,
		"-out", filepath.Join(tmp, "bad.zip"),
	}); err == nil {
		t.Fatalf("expected error for path traversal in manifest.Files")
	}

	// Reserved metadata path (case-insensitive) in manifest.Files must fail.
	reservedManifest := m
	reservedManifest.Files = map[string]pluginapi.FileInfo{
		"bin/main":  {Executable: true},
		"signature": {Executable: false},
	}
	resBytes, _ := json.Marshal(reservedManifest)
	resPath := filepath.Join(pluginDir, "reserved-manifest.json")
	if err := os.WriteFile(resPath, resBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := runPack([]string{
		"-manifest", resPath,
		"-key", keyPriv,
		"-out", filepath.Join(tmp, "reserved.zip"),
	}); err == nil {
		t.Fatalf("expected error for reserved metadata path in manifest.Files")
	}
}

func TestRunPackIconAutoAndExplicit(t *testing.T) {
	tmp := t.TempDir()
	if err := runKeygen([]string{"-out", tmp}); err != nil {
		t.Fatalf("keygen: %v", err)
	}
	keyPriv := filepath.Join(tmp, "key.priv")

	pluginDir := filepath.Join(tmp, "plugin")
	if err := os.MkdirAll(filepath.Join(pluginDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "bin", "tool"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	autoIcon := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><circle cx="128" cy="128" r="40"/></svg>`)
	if err := os.WriteFile(filepath.Join(pluginDir, pluginapi.IconFile), autoIcon, 0644); err != nil {
		t.Fatal(err)
	}

	m := pluginapi.Manifest{
		Schema:       1,
		ID:           "com.example.icon",
		Name:         "Icon Plugin",
		Version:      "1.0.0",
		Platform:     runtime.GOOS + "-" + runtime.GOARCH,
		Publisher:    pluginapi.Publisher{Name: "Tester"},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry:        pluginapi.Entry{Kind: "sidecar", Path: "bin/tool", Protocol: pluginapi.Protocol},
		Tools:        []pluginapi.Tool{{ID: "icon", Name: "Icon", Category: "Examples"}},
		Files: map[string]pluginapi.FileInfo{
			"bin/tool": {Executable: true},
		},
	}
	mBytes, _ := json.Marshal(m)
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mBytes, 0644); err != nil {
		t.Fatal(err)
	}

	autoZip := filepath.Join(tmp, "auto.zip")
	if err := runPack([]string{"-manifest", manifestPath, "-key", keyPriv, "-out", autoZip}); err != nil {
		t.Fatalf("pack auto icon: %v", err)
	}
	if err := runVerify([]string{"-bundle", autoZip}); err != nil {
		t.Fatalf("verify auto icon: %v", err)
	}

	zr, err := zip.OpenReader(autoZip)
	if err != nil {
		t.Fatal(err)
	}
	var foundIcon bool
	for _, f := range zr.File {
		if f.Name == pluginapi.IconFile {
			foundIcon = true
			if f.Mode().Perm() != 0644 {
				t.Fatalf("icon mode = %o, want 0644", f.Mode().Perm())
			}
		}
	}
	_ = zr.Close()
	if !foundIcon {
		t.Fatalf("expected %s in bundle", pluginapi.IconFile)
	}

	// Explicit -icon override
	customIconPath := filepath.Join(tmp, "custom.svg")
	if err := os.WriteFile(customIconPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64"/></svg>`), 0644); err != nil {
		t.Fatal(err)
	}
	overrideZip := filepath.Join(tmp, "override.zip")
	if err := runPack([]string{"-manifest", manifestPath, "-key", keyPriv, "-icon", customIconPath, "-out", overrideZip}); err != nil {
		t.Fatalf("pack explicit icon: %v", err)
	}
	if err := runVerify([]string{"-bundle", overrideZip}); err != nil {
		t.Fatalf("verify explicit icon: %v", err)
	}

	// Missing explicit -icon must fail
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-icon", filepath.Join(tmp, "missing.svg"),
		"-out", filepath.Join(tmp, "missing-icon.zip"),
	}); err == nil {
		t.Fatalf("expected error for missing explicit -icon")
	}

	// Invalid icon.svg must fail
	if err := os.WriteFile(filepath.Join(pluginDir, pluginapi.IconFile), []byte(`<svg><script>alert(1)</script></svg>`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-out", filepath.Join(tmp, "invalid-icon.zip"),
	}); err == nil {
		t.Fatalf("expected error for invalid icon.svg")
	}
}

func TestRunPackVersionOverride(t *testing.T) {
	tmp := t.TempDir()
	if err := runKeygen([]string{"-out", tmp}); err != nil {
		t.Fatalf("keygen: %v", err)
	}
	keyPriv := filepath.Join(tmp, "key.priv")

	pluginDir := filepath.Join(tmp, "plugin")
	if err := os.MkdirAll(filepath.Join(pluginDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "bin", "tool"), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	m := pluginapi.Manifest{
		Schema:       1,
		ID:           "com.example.versioned",
		Name:         "Versioned Plugin",
		Version:      "1.0.0",
		Platform:     runtime.GOOS + "-" + runtime.GOARCH,
		Publisher:    pluginapi.Publisher{Name: "Tester"},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry:        pluginapi.Entry{Kind: "sidecar", Path: "bin/tool", Protocol: pluginapi.Protocol},
		Tools:        []pluginapi.Tool{{ID: "ver", Name: "Ver", Category: "Examples"}},
		Files: map[string]pluginapi.FileInfo{
			"bin/tool": {Executable: true},
		},
	}
	mBytes, _ := json.Marshal(m)
	manifestPath := filepath.Join(pluginDir, "manifest.json")
	if err := os.WriteFile(manifestPath, mBytes, 0644); err != nil {
		t.Fatal(err)
	}

	outZip := filepath.Join(tmp, "versioned.zip")
	if err := runPack([]string{"-manifest", manifestPath, "-key", keyPriv, "-version", "v0.2.1", "-out", outZip}); err != nil {
		t.Fatalf("pack -version: %v", err)
	}
	f, err := os.Open(outZip)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	inspected, err := bundle.InspectBundle(context.Background(), f, runtime.GOOS+"-"+runtime.GOARCH)
	if err != nil {
		t.Fatalf("inspect packed bundle: %v", err)
	}
	if got := inspected.Manifest().Version; got != "0.2.1" {
		t.Fatalf("packed manifest version = %q, want 0.2.1", got)
	}

	if err := runPack([]string{
		"-manifest", manifestPath,
		"-key", keyPriv,
		"-version", "invalid",
		"-out", filepath.Join(tmp, "bad-version.zip"),
	}); err == nil {
		t.Fatalf("expected error for invalid -version")
	}
}

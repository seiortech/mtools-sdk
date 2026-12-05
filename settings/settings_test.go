package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestJSONSettingsStore(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "mtools-settings-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	settingsFile := filepath.Join(tempDir, "settings.json")
	fields := []SettingField{
		{
			Key:     "path",
			Type:    SettingFile,
			Default: "/usr/local/bin/yt-dlp",
		},
		{
			Key:     "quality",
			Type:    SettingDropdown,
			Default: "1080",
		},
		{
			Key:     "embed_subtitles",
			Type:    SettingToggle,
			Default: true,
		},
		{
			Key:     "count",
			Type:    SettingNumber,
			Default: 5,
		},
	}

	// 1. Initial store with defaults
	store, err := NewJSONSettingsStore(settingsFile, fields)
	if err != nil {
		t.Fatalf("unexpected error creating store: %v", err)
	}

	if got := store.GetString("path"); got != "/usr/local/bin/yt-dlp" {
		t.Errorf("expected default path, got %q", got)
	}
	if got := store.GetString("quality"); got != "1080" {
		t.Errorf("expected default quality, got %q", got)
	}
	if got := store.GetBool("embed_subtitles"); !got {
		t.Errorf("expected default bool true, got %v", got)
	}
	if got := store.GetInt("count"); got != 5 {
		t.Errorf("expected default count 5, got %v", got)
	}

	// 2. Mutate and Save
	store.Set("path", "/opt/homebrew/bin/yt-dlp")
	store.Set("embed_subtitles", false)
	store.Set("count", 10)

	if err := store.Save(); err != nil {
		t.Fatalf("failed to save settings: %v", err)
	}

	// 3. Reload from file
	reloaded, err := NewJSONSettingsStore(settingsFile, fields)
	if err != nil {
		t.Fatalf("failed to reload store: %v", err)
	}

	if got := reloaded.GetString("path"); got != "/opt/homebrew/bin/yt-dlp" {
		t.Errorf("expected saved path, got %q", got)
	}
	if got := reloaded.GetBool("embed_subtitles"); got {
		t.Errorf("expected saved bool false, got %v", got)
	}
	if got := reloaded.GetInt("count"); got != 10 {
		t.Errorf("expected saved count 10, got %v", got)
	}
	// Untouched key still returns default
	if got := reloaded.GetString("quality"); got != "1080" {
		t.Errorf("expected default quality 1080, got %q", got)
	}
}

func TestJSONSettingsStoreNullIntVariantsAndErrors(t *testing.T) {
	t.Run("json null initializes non-nil map", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(p, []byte("null"), 0600); err != nil {
			t.Fatal(err)
		}
		store, err := NewJSONSettingsStore(p, nil)
		if err != nil {
			t.Fatalf("NewJSONSettingsStore(null): %v", err)
		}
		store.Set("k", "v")
		if err := store.Save(); err != nil {
			t.Fatalf("Save after null: %v", err)
		}
		if got := store.GetString("k"); got != "v" {
			t.Fatalf("expected v, got %q", got)
		}
	})

	t.Run("GetInt handles int64 int32 float64 json.Number", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "settings.json")
		store, err := NewJSONSettingsStore(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		store.Set("i64", int64(42))
		store.Set("i32", int32(32))
		store.Set("f64", float64(7.9))
		store.Set("jnum", json.Number("99"))
		if got := store.GetInt("i64"); got != 42 {
			t.Fatalf("i64: got %d, want 42", got)
		}
		if got := store.GetInt("i32"); got != 32 {
			t.Fatalf("i32: got %d, want 32", got)
		}
		if got := store.GetInt("f64"); got != 7 {
			t.Fatalf("f64: got %d, want 7", got)
		}
		if got := store.GetInt("jnum"); got != 99 {
			t.Fatalf("jnum: got %d, want 99", got)
		}
	})

	t.Run("preserves json syntax and type errors", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "syntax.json")
		if err := os.WriteFile(p, []byte("{bad"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := NewJSONSettingsStore(p, nil)
		var synErr *json.SyntaxError
		if !errors.As(err, &synErr) {
			t.Fatalf("expected *json.SyntaxError, got %v", err)
		}

		p2 := filepath.Join(t.TempDir(), "type.json")
		if err := os.WriteFile(p2, []byte("[]"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err = NewJSONSettingsStore(p2, nil)
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			t.Fatalf("expected *json.UnmarshalTypeError, got %v", err)
		}
	})

	t.Run("rejects oversized file", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "big.json")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxSettingsFileBytes + 1024); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()
		if _, err := NewJSONSettingsStore(p, nil); err == nil {
			t.Fatalf("expected error for oversized settings file")
		}
	})
}

func TestJSONSettingsStoreConcurrentSave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "settings.json")
	store, err := NewJSONSettingsStore(p, nil)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				store.Set(fmt.Sprintf("k_%d", id), i)
				if err := store.Save(); err != nil {
					t.Errorf("concurrent Save failed: %v", err)
				}
				_ = store.GetInt(fmt.Sprintf("k_%d", id))
			}
		}(g)
	}
	wg.Wait()

	reloaded, err := NewJSONSettingsStore(p, nil)
	if err != nil {
		t.Fatalf("reload after concurrent Save: %v", err)
	}
	for g := 0; g < 8; g++ {
		if got := reloaded.GetInt(fmt.Sprintf("k_%d", g)); got != 14 {
			t.Fatalf("key k_%d = %d, want 14", g, got)
		}
	}
}

func TestJSONSettingsStorePermissionsAndTempDecoy(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "settings.json")
	decoy := filepath.Join(dir, "settings.json.tmp")
	const decoyContent = "decoy-untouched"
	if err := os.WriteFile(decoy, []byte(decoyContent), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := NewJSONSettingsStore(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	store.Set("theme", "sage")
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("settings.json perm = %o, want 0600", perm)
		}
	}

	gotDecoy, err := os.ReadFile(decoy)
	if err != nil {
		t.Fatalf("ReadFile decoy: %v", err)
	}
	if string(gotDecoy) != decoyContent {
		t.Fatalf("decoy file modified: got %q, want %q", string(gotDecoy), decoyContent)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".settings-") {
			t.Fatalf("unexpected leftover temp file: %s", e.Name())
		}
	}
}

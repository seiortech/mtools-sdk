package job

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type testHistoryItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (t testHistoryItem) GetID() string {
	return t.ID
}

func TestHistoryStoreBasicOperations(t *testing.T) {
	tmpDir := t.TempDir()
	storePath := filepath.Join(tmpDir, "history.json")

	store := NewHistoryStoreWithLimit[testHistoryItem](storePath, 3)

	if store.Count() != 0 {
		t.Fatalf("expected 0 items, got %d", store.Count())
	}

	_ = store.Add(testHistoryItem{ID: "1", Title: "One"})
	_ = store.Add(testHistoryItem{ID: "2", Title: "Two"})

	if store.Count() != 2 {
		t.Fatalf("expected 2 items, got %d", store.Count())
	}

	items := store.All()
	if items[0].ID != "2" || items[1].ID != "1" {
		t.Fatalf("expected newest item first, got %+v", items)
	}

	// Add more to test bounding limit
	_ = store.Add(testHistoryItem{ID: "3", Title: "Three"})
	_ = store.Add(testHistoryItem{ID: "4", Title: "Four"})

	if store.Count() != 3 {
		t.Fatalf("expected capped at 3 items, got %d", store.Count())
	}
	items = store.All()
	if items[0].ID != "4" || items[2].ID != "2" {
		t.Fatalf("expected oldest dropped, got %+v", items)
	}

	// Delete item
	_ = store.Delete("3")
	if store.Count() != 2 {
		t.Fatalf("expected 2 items after delete, got %d", store.Count())
	}

	// Reload from disk to verify persistence
	reloaded := NewHistoryStoreWithLimit[testHistoryItem](storePath, 3)
	if reloaded.Count() != 2 {
		t.Fatalf("expected reloaded store to have 2 items, got %d", reloaded.Count())
	}

	// Clear all
	_ = store.ClearAll()
	if store.Count() != 0 {
		t.Fatalf("expected 0 items after ClearAll, got %d", store.Count())
	}
}

func TestHistoryStoreLoadGuardsAndAtomicSave(t *testing.T) {
	t.Run("json null", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		if err := os.WriteFile(p, []byte("null"), 0600); err != nil {
			t.Fatal(err)
		}
		store := NewHistoryStoreWithLimit[testHistoryItem](p, 5)
		if store.Count() != 0 {
			t.Fatalf("expected 0 items for json null, got %d", store.Count())
		}
		if items := store.All(); items == nil || len(items) != 0 {
			t.Fatalf("expected non-nil empty slice, got %#v", items)
		}
	})

	t.Run("caps loaded items to limit", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		raw, err := json.Marshal([]testHistoryItem{
			{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "5"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		store := NewHistoryStoreWithLimit[testHistoryItem](p, 3)
		if store.Count() != 3 {
			t.Fatalf("expected 3 items, got %d", store.Count())
		}
		items := store.All()
		if items[0].ID != "1" || items[2].ID != "3" {
			t.Fatalf("unexpected capped items: %+v", items)
		}
	})

	t.Run("ignores oversized file", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxHistoryFileBytes + 1024); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()

		store := NewHistoryStoreWithLimit[testHistoryItem](p, 5)
		if store.Count() != 0 {
			t.Fatalf("expected 0 items for oversized file, got %d", store.Count())
		}
	})

	t.Run("atomic save leaves no temp files and returns mkdir error", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "sub", "history.json")
		store := NewHistoryStoreWithLimit[testHistoryItem](p, 5)
		if err := store.Add(testHistoryItem{ID: "a", Title: "A"}); err != nil {
			t.Fatalf("Add: %v", err)
		}
		entries, err := os.ReadDir(filepath.Dir(p))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".history-") {
				t.Fatalf("unexpected leftover temp file: %s", e.Name())
			}
		}

		// Parent path is a regular file -> MkdirAll must fail and return error.
		blocker := filepath.Join(tmpDir, "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		badStore := NewHistoryStoreWithLimit[testHistoryItem](filepath.Join(blocker, "history.json"), 5)
		if err := badStore.Add(testHistoryItem{ID: "b"}); err == nil {
			t.Fatalf("expected error when parent directory cannot be created")
		}
	})
}

func TestHistoryStorePermissionsAndConcurrency(t *testing.T) {
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "history.json")
	store := NewHistoryStoreWithLimit[testHistoryItem](p, 50)
	if err := store.Add(testHistoryItem{ID: "init", Title: "Init"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("history.json perm = %o, want 0600", perm)
		}
	}

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 15; i++ {
				itemID := fmt.Sprintf("g%d-%d", id, i)
				_ = store.Add(testHistoryItem{ID: itemID, Title: itemID})
				_ = store.All()
				_ = store.Count()
				if i%3 == 0 {
					_ = store.Delete(itemID)
				}
				if i%10 == 9 && id == 0 {
					_ = store.ClearAll()
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestHistoryEntryJSONAndRepositoryInterface(t *testing.T) {
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "history.json")

	var repo HistoryRepository[HistoryEntry] = NewHistoryStoreWithLimit[HistoryEntry](p, 3)

	ts := time.Date(2026, 12, 7, 15, 30, 0, 0, time.UTC)
	entry := HistoryEntry{
		ID:          "ff-1",
		Operation:   "convert",
		Title:       "clip.mp4",
		Summary:     "Converted to H.264 MP4",
		OutputFile:  filepath.Join(tmpDir, "clip.mp4"),
		OutputDir:   tmpDir,
		Outputs:     []string{filepath.Join(tmpDir, "clip.mp4")},
		FileCount:   1,
		Status:      "succeeded",
		CompletedAt: ts,
		Meta:        map[string]string{"codec": "libx264"},
	}
	if entry.GetID() != "ff-1" {
		t.Fatalf("GetID() = %q, want ff-1", entry.GetID())
	}
	if err := repo.Add(entry); err != nil {
		t.Fatalf("repo.Add: %v", err)
	}
	if err := repo.Reload(); err != nil {
		t.Fatalf("repo.Reload: %v", err)
	}
	got := repo.All()
	if len(got) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(got))
	}
	g := got[0]
	if g.ID != entry.ID || g.Operation != entry.Operation || g.Title != entry.Title ||
		g.Summary != entry.Summary || g.OutputFile != entry.OutputFile || g.OutputDir != entry.OutputDir ||
		len(g.Outputs) != 1 || g.Outputs[0] != entry.Outputs[0] || g.FileCount != 1 ||
		g.Status != "succeeded" || !g.CompletedAt.Equal(ts) || g.Meta["codec"] != "libx264" {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", g, entry)
	}

	// Verify exact JSON keys match host Global History expectations.
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Unmarshal raw: %v", err)
	}
	for _, key := range []string{"id", "operation", "title", "summary", "output_file", "output_dir", "outputs", "file_count", "status", "completed_at", "meta"} {
		if _, ok := decoded[0][key]; !ok {
			t.Fatalf("expected JSON key %q in persisted HistoryEntry", key)
		}
	}
}

func TestHistoryStoreCrossProcessSync(t *testing.T) {
	t.Run("external clear is observed and next Add does not resurrect", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		store := NewHistoryStore[HistoryEntry](p)

		if err := store.Add(HistoryEntry{ID: "1", Operation: "convert", Summary: "One"}); err != nil {
			t.Fatal(err)
		}
		if err := store.Add(HistoryEntry{ID: "2", Operation: "trim", Summary: "Two"}); err != nil {
			t.Fatal(err)
		}

		// Simulate host ClearGlobalHistory overwriting history.json with "[]".
		if err := os.WriteFile(p, []byte("[]"), 0600); err != nil {
			t.Fatal(err)
		}

		if got := store.Count(); got != 0 {
			t.Fatalf("Count after external clear = %d, want 0", got)
		}
		if items := store.All(); len(items) != 0 {
			t.Fatalf("All after external clear = %+v, want empty", items)
		}

		// Adding a new entry must NOT resurrect IDs "1" or "2".
		if err := store.Add(HistoryEntry{ID: "3", Operation: "gif", Summary: "Three"}); err != nil {
			t.Fatal(err)
		}
		items := store.All()
		if len(items) != 1 || items[0].ID != "3" {
			t.Fatalf("expected only ID 3 after external clear + Add, got %+v", items)
		}
	})

	t.Run("external single delete is preserved across Add and Delete", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		store := NewHistoryStore[HistoryEntry](p)

		for _, id := range []string{"a", "b", "c"} {
			if err := store.Add(HistoryEntry{ID: id, Operation: "convert", Summary: "item " + id}); err != nil {
				t.Fatal(err)
			}
		}

		// Simulate host DeleteGlobalHistory removing "b" on disk.
		remaining := []HistoryEntry{
			{ID: "c", Operation: "convert", Summary: "item c"},
			{ID: "a", Operation: "convert", Summary: "item a"},
		}
		raw, err := json.Marshal(remaining)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}

		items := store.All()
		if len(items) != 2 || items[0].ID != "c" || items[1].ID != "a" {
			t.Fatalf("All after external delete = %+v, want [c, a]", items)
		}

		if err := store.Add(HistoryEntry{ID: "d", Operation: "trim", Summary: "item d"}); err != nil {
			t.Fatal(err)
		}
		items = store.All()
		if len(items) != 3 || items[0].ID != "d" || items[1].ID != "c" || items[2].ID != "a" {
			t.Fatalf("Add resurrected deleted item: got %+v, want [d, c, a]", items)
		}
	})

	t.Run("external file removal resets items and Reload succeeds", func(t *testing.T) {
		tmpDir := t.TempDir()
		p := filepath.Join(tmpDir, "history.json")
		store := NewHistoryStore[HistoryEntry](p)

		if err := store.Add(HistoryEntry{ID: "x", Operation: "convert", Summary: "X"}); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}

		if got := store.Count(); got != 0 {
			t.Fatalf("Count after file removal = %d, want 0", got)
		}
		if err := store.Reload(); err != nil {
			t.Fatalf("Reload on missing file returned error: %v", err)
		}
		if err := store.Add(HistoryEntry{ID: "y", Operation: "convert", Summary: "Y"}); err != nil {
			t.Fatalf("Add after file removal: %v", err)
		}
		items := store.All()
		if len(items) != 1 || items[0].ID != "y" {
			t.Fatalf("expected only ID y after removal + Add, got %+v", items)
		}
	})
}

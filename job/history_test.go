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

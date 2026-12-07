package job

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

const maxHistoryFileBytes = 16 << 20 // 16 MiB

// HistoryRecord defines the minimal contract for an item stored in HistoryStore.
type HistoryRecord interface {
	GetID() string
}

// HistoryRepository defines the persistence contract implemented by HistoryStore.
// Plugins can accept HistoryRepository to inject fakes or temp-dir stores in tests.
type HistoryRepository[T HistoryRecord] interface {
	All() []T
	Add(item T) error
	Delete(id string) error
	ClearAll() error
	Count() int
	Reload() error
}

// HistoryEntry is the canonical cross-plugin history record stored in
// <plugin_data_dir>/history.json and aggregated by the host Global History view.
type HistoryEntry struct {
	ID          string            `json:"id"`
	Operation   string            `json:"operation"`
	Title       string            `json:"title,omitempty"`
	Summary     string            `json:"summary"`
	OutputFile  string            `json:"output_file,omitempty"`
	OutputDir   string            `json:"output_dir,omitempty"`
	Outputs     []string          `json:"outputs,omitempty"`
	FileCount   int               `json:"file_count,omitempty"`
	Status      string            `json:"status,omitempty"`
	CompletedAt time.Time         `json:"completed_at"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// GetID implements HistoryRecord.
func (e HistoryEntry) GetID() string {
	return e.ID
}

var _ HistoryRepository[HistoryEntry] = (*HistoryStore[HistoryEntry])(nil)

// HistoryStore persists a bounded collection of items to JSON, newest first,
// synchronizing automatically when the backing file is modified externally.
type HistoryStore[T HistoryRecord] struct {
	mu          sync.Mutex
	filePath    string
	items       []T
	limit       int
	lastModTime time.Time
	lastSize    int64
	lastExists  bool
}

// NewHistoryStore creates a HistoryStore with the default cap of 100 entries.
func NewHistoryStore[T HistoryRecord](filePath string) *HistoryStore[T] {
	return NewHistoryStoreWithLimit[T](filePath, 100)
}

// NewHistoryStoreWithLimit creates a HistoryStore with a custom capacity limit.
func NewHistoryStoreWithLimit[T HistoryRecord](filePath string, limit int) *HistoryStore[T] {
	if limit <= 0 {
		limit = 100
	}
	s := &HistoryStore[T]{
		filePath: filePath,
		items:    make([]T, 0),
		limit:    limit,
	}
	s.load()
	return s
}

func (s *HistoryStore[T]) load() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadLocked(true)
}

// Reload unconditionally refreshes the store from disk, resetting items to empty
// if the backing file no longer exists.
func (s *HistoryStore[T]) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked(true)
}

func (s *HistoryStore[T]) syncFromDiskLocked() error {
	return s.reloadLocked(false)
}

func (s *HistoryStore[T]) reloadLocked(force bool) error {
	if s.filePath == "" {
		return nil
	}
	info, err := os.Stat(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if force || s.lastExists {
				s.items = make([]T, 0)
			}
			s.lastExists = false
			s.lastModTime = time.Time{}
			s.lastSize = 0
			return nil
		}
		return err
	}

	if !force && s.lastExists && info.ModTime().Equal(s.lastModTime) && info.Size() == s.lastSize {
		return nil
	}

	f, err := os.Open(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if force || s.lastExists {
				s.items = make([]T, 0)
			}
			s.lastExists = false
			s.lastModTime = time.Time{}
			s.lastSize = 0
			return nil
		}
		return err
	}
	defer f.Close()

	if stat, serr := f.Stat(); serr == nil {
		info = stat
	}

	data, err := io.ReadAll(io.LimitReader(f, maxHistoryFileBytes+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > maxHistoryFileBytes {
		s.lastExists = true
		s.lastModTime = info.ModTime()
		s.lastSize = info.Size()
		return fmt.Errorf("history file exceeds %d bytes", maxHistoryFileBytes)
	}

	var loaded []T
	if err := json.Unmarshal(data, &loaded); err != nil {
		s.lastExists = true
		s.lastModTime = info.ModTime()
		s.lastSize = info.Size()
		return err
	}
	if loaded == nil {
		loaded = make([]T, 0)
	}
	if len(loaded) > s.limit {
		loaded = loaded[:s.limit]
	}
	s.items = loaded
	s.lastExists = true
	s.lastModTime = info.ModTime()
	s.lastSize = info.Size()
	return nil
}

func (s *HistoryStore[T]) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".history-*.tmp")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := f.Chmod(0600); err != nil && runtime.GOOS != "windows" {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := renameAtomic(tmpName, s.filePath); err != nil {
		return err
	}
	cleanup = false

	if info, err := os.Stat(s.filePath); err == nil {
		s.lastExists = true
		s.lastModTime = info.ModTime()
		s.lastSize = info.Size()
	}
	return nil
}

func renameAtomic(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil || runtime.GOOS != "windows" {
		return err
	}
	for range 3 {
		time.Sleep(5 * time.Millisecond)
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
	}
	return err
}

// All returns a copy of history items, newest first, refreshing from disk if
// another process modified the backing file.
func (s *HistoryStore[T]) All() []T {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.syncFromDiskLocked()
	cp := make([]T, len(s.items))
	copy(cp, s.items)
	return cp
}

// Add prepends a new completed item to the top of history and bounds size to limit,
// syncing external disk changes first so deleted entries are never resurrected.
func (s *HistoryStore[T]) Add(item T) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.syncFromDiskLocked()
	s.items = append([]T{item}, s.items...)
	if len(s.items) > s.limit {
		s.items = s.items[:s.limit]
	}
	return s.saveLocked()
}

// Delete removes an item matching the specified ID after syncing external disk changes.
func (s *HistoryStore[T]) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.syncFromDiskLocked()
	filtered := make([]T, 0, len(s.items))
	for _, it := range s.items {
		if it.GetID() != id {
			filtered = append(filtered, it)
		}
	}
	s.items = filtered
	return s.saveLocked()
}

// ClearAll removes all history entries.
func (s *HistoryStore[T]) ClearAll() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.items = make([]T, 0)
	return s.saveLocked()
}

// Clear is an alias for ClearAll.
func (s *HistoryStore[T]) Clear() error {
	return s.ClearAll()
}

// Count returns the number of items currently in history after syncing external disk changes.
func (s *HistoryStore[T]) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.syncFromDiskLocked()
	return len(s.items)
}

//go:build darwin

package shell

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDarwinRevealAndOpenHooks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sample file, #1.pdf")
	if err := os.WriteFile(target, []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}

	origRun := darwinRunCmd
	t.Cleanup(func() { darwinRunCmd = origRun })

	var calls [][]string
	darwinRunCmd = func(_ context.Context, args ...string) error {
		calls = append(calls, slices.Clone(args))
		return nil
	}

	if err := Reveal(context.Background(), target); err != nil {
		t.Fatalf("Reveal failed: %v", err)
	}
	if err := OpenFolder(context.Background(), dir); err != nil {
		t.Fatalf("OpenFolder failed: %v", err)
	}
	if err := OpenFile(context.Background(), target); err != nil {
		t.Fatalf("OpenFile failed: %v", err)
	}
	if err := OpenURL(context.Background(), "https://example.com"); err != nil {
		t.Fatalf("OpenURL failed: %v", err)
	}

	want := [][]string{
		{"-R", target},
		{dir},
		{target},
		{"https://example.com"},
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %#v, want %#v", calls, want)
	}
	for i := range want {
		if !slices.Equal(calls[i], want[i]) {
			t.Fatalf("calls[%d] = %#v, want %#v", i, calls[i], want[i])
		}
	}
}

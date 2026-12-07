package pluginapi

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func countNodes(n UINode) int {
	total := 1
	for _, ch := range n.Children {
		total += countNodes(ch)
	}
	return total
}

func wrapHistoryAndValidate(t *testing.T, sec UINode) UITree {
	t.Helper()
	tree := UITree{
		Rev: 1,
		Root: UINode{
			ID:       "root",
			Kind:     UINodeColumn,
			Children: []UINode{sec},
		},
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("UITree.Validate() failed: %v", err)
	}
	return tree
}

func TestBuildHistorySectionEmptyState(t *testing.T) {
	sec := BuildHistorySection(UIHistorySectionProps{
		Title:      "Export History",
		EmptyTitle: "No exports yet",
		EmptyBody:  "Completed exports will appear here.",
	})
	tree := wrapHistoryAndValidate(t, sec)

	if _, ok := findNode(tree.Root, "hist_empty"); !ok {
		t.Fatalf("expected hist_empty node in empty state")
	}
	if _, ok := findNode(tree.Root, "hist_clear"); ok {
		t.Fatalf("expected no hist_clear button when list is empty")
	}
	titleNode, ok := findNode(tree.Root, "hist_title")
	if !ok {
		t.Fatalf("expected hist_title node")
	}
	tp, err := DecodeProps[UITextProps](titleNode)
	if err != nil || tp.Text != "Export History (0)" {
		t.Fatalf("unexpected header title: %+v err=%v", tp, err)
	}
}

func TestBuildHistorySectionPopulatedAndSafeShellPaths(t *testing.T) {
	validPath := filepath.Join(t.TempDir(), "movie_converted.mp4")
	uncleanPath := validPath + string(filepath.Separator) + "."
	tooLongPath := filepath.Join(t.TempDir(), strings.Repeat("x", 1100)+".mp4")

	sec := BuildHistorySection(UIHistorySectionProps{
		IDPrefix: "ffhist",
		Title:    "History",
		Items: []UIHistoryItem{
			{
				ID:         "job-1",
				Title:      "movie_converted.mp4",
				Subtitle:   "Convert · MP4 (H.264)",
				Timestamp:  "14:22",
				RevealPath: validPath,
				CanDelete:  true,
			},
			{
				ID:         "job-2",
				Title:      "unclean.mp4",
				Subtitle:   "Trim · 2 clips",
				Timestamp:  "14:20",
				RevealPath: uncleanPath,
				CanDelete:  true,
			},
			{
				ID:         "job-rel",
				Title:      "relative.mp4",
				Subtitle:   "Relative path must omit Show button",
				Timestamp:  "14:18",
				RevealPath: "relative/path.mp4",
				CanDelete:  false,
			},
			{
				ID:         "job-long",
				Title:      "toolong.mp4",
				Subtitle:   ">1024B path must omit Show button",
				Timestamp:  "14:15",
				RevealPath: tooLongPath,
				CanDelete:  true,
			},
		},
	})
	tree := wrapHistoryAndValidate(t, sec)

	if _, ok := findNode(tree.Root, "ffhist_clear"); !ok {
		t.Fatalf("expected ffhist_clear button when items > 0")
	}

	// Valid path emits Show button with ShellActionReveal.
	rev1, ok := findNode(tree.Root, "ffhist_reveal_job-1")
	if !ok {
		t.Fatalf("expected ffhist_reveal_job-1")
	}
	bp1, err := DecodeProps[UIButtonProps](rev1)
	if err != nil || bp1.ShellAction != ShellActionReveal || bp1.ShellPath != validPath {
		t.Fatalf("unexpected rev1 props: %+v err=%v", bp1, err)
	}

	// Unclean absolute path normalizes via SafeShellPath.
	rev2, ok := findNode(tree.Root, "ffhist_reveal_job-2")
	if !ok {
		t.Fatalf("expected ffhist_reveal_job-2")
	}
	bp2, err := DecodeProps[UIButtonProps](rev2)
	if err != nil || bp2.ShellPath != validPath {
		t.Fatalf("expected cleaned path %q, got %+v err=%v", validPath, bp2, err)
	}

	// Relative and >1024B paths omit Show button cleanly.
	if _, ok := findNode(tree.Root, "ffhist_reveal_job-rel"); ok {
		t.Errorf("relative RevealPath must not emit Show button")
	}
	if _, ok := findNode(tree.Root, "ffhist_del_job-rel"); ok {
		t.Errorf("CanDelete=false must not emit delete button")
	}
	if _, ok := findNode(tree.Root, "ffhist_reveal_job-long"); ok {
		t.Errorf(">1024B RevealPath must not emit Show button")
	}
	if _, ok := findNode(tree.Root, "ffhist_del_job-long"); !ok {
		t.Errorf("expected delete button for job-long")
	}

	// Verify layout props prevent vertical timestamp wrapping & row crush inside card.
	acts1, ok := findNode(tree.Root, "ffhist_acts_job-1")
	if !ok {
		t.Fatalf("expected ffhist_acts_job-1")
	}
	if cp, err := DecodeProps[UIContainerProps](acts1); err != nil || !cp.NoFillWidth {
		t.Fatalf("expected ffhist_acts_job-1 NoFillWidth=true, got %+v err=%v", cp, err)
	}
	ts1, ok := findNode(tree.Root, "ffhist_ts_job-1")
	if !ok {
		t.Fatalf("expected ffhist_ts_job-1")
	}
	if tp, err := DecodeProps[UITextProps](ts1); err != nil || !tp.SingleLine {
		t.Fatalf("expected ffhist_ts_job-1 SingleLine=true, got %+v err=%v", tp, err)
	}
	sub1, ok := findNode(tree.Root, "ffhist_s_job-1")
	if !ok {
		t.Fatalf("expected ffhist_s_job-1")
	}
	if tp, err := DecodeProps[UITextProps](sub1); err != nil || !tp.SingleLine {
		t.Fatalf("expected ffhist_s_job-1 SingleLine=true, got %+v err=%v", tp, err)
	}
}

func TestBuildHistorySectionAdversarialIDsUTF8AndCap(t *testing.T) {
	validPath := filepath.Join(t.TempDir(), "clip.mp4")
	longUTF8 := strings.Repeat("日本語エクスポートファイル名🎬", 12) + "\x00\n\t"

	// Build 80 items with colliding, empty, special-char, and overlong IDs.
	items := make([]UIHistoryItem, 0, 80)
	items = append(items,
		UIHistoryItem{ID: "DUP ID!!", Title: longUTF8, Subtitle: longUTF8, Timestamp: "2026-12-07\x07", RevealPath: validPath, CanDelete: true},
		UIHistoryItem{ID: "DUP ID!!", Title: "Second duplicate", Subtitle: "Sub\x00line", Timestamp: "12:00", RevealPath: validPath, CanDelete: true},
		UIHistoryItem{ID: "!!!", Title: "All invalid chars ID", CanDelete: true},
		UIHistoryItem{ID: strings.Repeat("a", 80), Title: "Very long ID", CanDelete: true},
		UIHistoryItem{ID: strings.Repeat("a", 80), Title: "Very long ID collision", CanDelete: true},
	)
	for i := len(items); i < 80; i++ {
		items = append(items, UIHistoryItem{
			ID:         fmt.Sprintf("item-%d", i),
			Title:      fmt.Sprintf("Export #%d", i),
			Subtitle:   "Converted to MP4",
			Timestamp:  "10:00",
			RevealPath: validPath,
			CanDelete:  true,
		})
	}

	sec := BuildHistorySection(UIHistorySectionProps{
		IDPrefix: "BAD PREFIX!!",
		Title:    "History\x00\n",
		Items:    items,
	})
	tree := wrapHistoryAndValidate(t, sec)

	totalNodes := countNodes(tree.Root)
	if totalNodes >= MaxUINodes/2 {
		t.Fatalf("expected node count well below MaxUINodes (%d), got %d", MaxUINodes, totalNodes)
	}
	if _, ok := findNode(tree.Root, "bad_prefix_more"); !ok {
		t.Fatalf("expected truncation footer node when >50 items")
	}

	// Verify multi-byte UTF-8 title stayed valid UTF-8 and <=120 bytes.
	tNode, ok := findNode(tree.Root, "bad_prefix_t_dup_id")
	if !ok {
		t.Fatalf("expected sanitized card title node bad_prefix_t_dup_id")
	}
	tp, err := DecodeProps[UITextProps](tNode)
	if err != nil {
		t.Fatalf("decode title: %v", err)
	}
	if !utf8.ValidString(tp.Text) || len(tp.Text) > 120 {
		t.Errorf("invalid truncated UTF-8 title len=%d valid=%v: %q", len(tp.Text), utf8.ValidString(tp.Text), tp.Text)
	}
}

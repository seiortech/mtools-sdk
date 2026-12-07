package pluginapi

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func findNode(root UINode, id string) (UINode, bool) {
	if root.ID == id {
		return root, true
	}
	for _, ch := range root.Children {
		if found, ok := findNode(ch, id); ok {
			return found, true
		}
	}
	return UINode{}, false
}

func wrapAndValidateDialog(t *testing.T, dlg UINode) UITree {
	t.Helper()
	tree := UITree{
		Rev: 1,
		Root: UINode{
			ID:       "root",
			Kind:     UINodeColumn,
			Children: []UINode{dlg},
		},
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("UITree.Validate() failed: %v", err)
	}
	return tree
}

func TestBuildBinaryPickerDialogLongPathsAndDuplicateLabels(t *testing.T) {
	longWinGetPath := `C:\Users\Administrator\AppData\Local\Microsoft\WinGet\Packages\Gyan.FFmpeg_Microsoft.Winget.Source_8wekyb3d8bbwe\ffmpeg-7.1.1-full_build\bin\ffmpeg.exe`
	if len(longWinGetPath) <= 128 {
		t.Fatalf("test setup error: expected path > 128 bytes, got %d", len(longWinGetPath))
	}

	veryLongLabel := strings.Repeat("FFmpeg 7.1.1 — WinGet 日本語パッケージ ", 6) // >120 bytes, multi-byte UTF-8

	dlg := BuildBinaryPickerDialog(BinaryPickerDialogProps{
		Title:       "Select FFmpeg Binary",
		Subtitle:    "Found 3 installations. Choose which binary FFmpeg Studio should use.",
		Open:        true,
		SelectedIdx: 1,
		Options: []BinaryPickerOption{
			{
				Label:   veryLongLabel,
				Path:    longWinGetPath,
				Source:  "WinGet",
				Version: "7.1.1",
				Detail:  "Companion ffprobe found in same folder.",
			},
			{
				Label:   veryLongLabel, // exact duplicate of option 0 -> must be disambiguated & valid UTF-8 <= 120B
				Path:    `C:\Users\Administrator\scoop\apps\ffmpeg\current\bin\ffmpeg.exe`,
				Source:  "Scoop",
				Version: "7.1.1",
				Detail:  "Companion ffprobe found in same folder.",
			},
			{
				// Empty Label -> auto-generated from Version + Source + compact path
				Path:    `C:\ffmpeg\bin\ffmpeg.exe`,
				Source:  "System",
				Version: "6.1",
			},
		},
	})

	tree := wrapAndValidateDialog(t, dlg)

	// Verify Sage Garden dialog contract.
	dp, err := DecodeProps[UIDialogProps](dlg)
	if err != nil {
		t.Fatalf("decode UIDialogProps: %v", err)
	}
	if !dp.Open || dp.Blocking {
		t.Fatalf("expected Open=true Blocking=false, got %+v", dp)
	}
	if dp.BorderWidth != 4 || dp.Shadow != [2]int{8, 8} || dp.Padding != 24 {
		t.Fatalf("unexpected Sage Garden dialog tokens: %+v", dp)
	}

	// Verify dropdown uses compact index values ("0", "1", "2") and unique valid UTF-8 labels <= 120 bytes.
	selNode, ok := findNode(tree.Root, "detect_binary_select")
	if !ok {
		t.Fatalf("expected detect_binary_select node")
	}
	sp, err := DecodeProps[UISelectProps](selNode)
	if err != nil {
		t.Fatalf("decode UISelectProps: %v", err)
	}
	if sp.Style != "dropdown" || sp.Value != "1" {
		t.Fatalf("expected Style=dropdown Value=1, got Style=%q Value=%q", sp.Style, sp.Value)
	}
	if len(sp.Options) != 3 {
		t.Fatalf("expected 3 options, got %d", len(sp.Options))
	}
	seenLabels := map[string]bool{}
	for i, opt := range sp.Options {
		if len(opt.Label) > 120 || !utf8.ValidString(opt.Label) {
			t.Errorf("option[%d] invalid label len=%d validUTF8=%v: %q", i, len(opt.Label), utf8.ValidString(opt.Label), opt.Label)
		}
		if seenLabels[opt.Label] {
			t.Errorf("duplicate label %q", opt.Label)
		}
		seenLabels[opt.Label] = true
		if opt.Value != string(rune('0'+i)) {
			t.Errorf("option[%d].Value = %q, want index", i, opt.Value)
		}
	}

	// Verify full path is shown unwrapped in detail box for SelectedIdx=0 as well.
	dlg0 := BuildBinaryPickerDialog(BinaryPickerDialogProps{
		Open:        true,
		SelectedIdx: 0,
		Options: []BinaryPickerOption{
			{Path: longWinGetPath, Source: "WinGet", Version: "7.1.1"},
		},
	})
	wrapAndValidateDialog(t, dlg0)
	pathNode, ok := findNode(dlg0, "detect_binary_dialog_path_val")
	if !ok {
		t.Fatalf("expected detail path node")
	}
	tp, err := DecodeProps[UITextProps](pathNode)
	if err != nil {
		t.Fatalf("decode path text: %v", err)
	}
	if tp.Text != longWinGetPath {
		t.Errorf("full path text = %q, want %q", tp.Text, longWinGetPath)
	}
}

func TestBuildBinaryPickerDialogEdgeCases(t *testing.T) {
	t.Run("empty options omits select and disables apply", func(t *testing.T) {
		dlg := BuildBinaryPickerDialog(BinaryPickerDialogProps{
			Open:        true,
			SelectedIdx: 5,
			Options:     nil,
		})
		tree := wrapAndValidateDialog(t, dlg)
		if _, ok := findNode(tree.Root, "detect_binary_select"); ok {
			t.Fatalf("select node must not be emitted when Options is empty")
		}
		applyNode, ok := findNode(tree.Root, "btn_detect_apply")
		if !ok {
			t.Fatalf("expected apply button")
		}
		bp, err := DecodeProps[UIButtonProps](applyNode)
		if err != nil {
			t.Fatalf("decode apply button: %v", err)
		}
		if !bp.Disabled {
			t.Errorf("expected apply button to be disabled when no options exist")
		}
	})

	t.Run("out of range SelectedIdx clamps to 0", func(t *testing.T) {
		for _, badIdx := range []int{-3, 99} {
			dlg := BuildBinaryPickerDialog(BinaryPickerDialogProps{
				Open:        true,
				SelectedIdx: badIdx,
				Options: []BinaryPickerOption{
					{Path: "/usr/bin/ffmpeg", Source: "System", Version: "7.1"},
					{Path: "/opt/homebrew/bin/ffmpeg", Source: "Homebrew", Version: "7.1.1"},
				},
			})
			tree := wrapAndValidateDialog(t, dlg)
			selNode, ok := findNode(tree.Root, "detect_binary_select")
			if !ok {
				t.Fatalf("missing select node")
			}
			sp, err := DecodeProps[UISelectProps](selNode)
			if err != nil {
				t.Fatalf("decode select: %v", err)
			}
			if sp.Value != "0" {
				t.Errorf("badIdx=%d: select Value = %q, want \"0\"", badIdx, sp.Value)
			}
		}
	})

	t.Run("Open false validates cleanly", func(t *testing.T) {
		dlg := BuildBinaryPickerDialog(BinaryPickerDialogProps{
			DialogID: "custom_dlg",
			SelectID: "custom_sel",
			CancelID: "custom_cancel",
			ApplyID:  "custom_apply",
			Open:     false,
			Options: []BinaryPickerOption{
				{Path: "/usr/bin/ffmpeg", Source: "System"},
			},
		})
		tree := wrapAndValidateDialog(t, dlg)
		dp, err := DecodeProps[UIDialogProps](dlg)
		if err != nil || dp.Open {
			t.Fatalf("expected Open=false valid dialog, got dp=%+v err=%v", dp, err)
		}
		if _, ok := findNode(tree.Root, "custom_sel"); !ok {
			t.Errorf("expected custom_sel node")
		}
	})

	t.Run("control characters and invalid node IDs are sanitized", func(t *testing.T) {
		dlg := BuildBinaryPickerDialog(BinaryPickerDialogProps{
			DialogID: "INVALID ID!!",
			Title:    "Select\x00\nBinary\t",
			Subtitle: "Line1\r\nLine2",
			Open:     true,
			Options: []BinaryPickerOption{
				{Label: "Bad\x00Label\n", Path: "/usr/local/bin/ffmpeg\x07", Source: "PATH\t", Version: "7.1\n"},
			},
		})
		wrapAndValidateDialog(t, dlg)
		if dlg.ID != "detect_binary_dialog" {
			t.Errorf("expected fallback DialogID, got %q", dlg.ID)
		}
	})
}

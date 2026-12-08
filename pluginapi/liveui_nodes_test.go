package pluginapi

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestUITreeExtendedNodes(t *testing.T) {
	mustProps := func(v any) map[string]json.RawMessage {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]json.RawMessage
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	tree := UITree{
		Rev: 1,
		Root: UINode{
			ID:   "root",
			Kind: UINodeStack,
			Children: []UINode{
				{ID: "ic", Kind: UINodeIcon, Props: mustProps(UIIconProps{Name: "signature", Size: 20, Tone: "accent"})},
				{ID: "sl", Kind: UINodeSlider, Props: mustProps(UISliderProps{Label: "Threshold", Min: 0.2, Max: 0.98, Step: 0.02, Value: 0.6})},
				{ID: "fp", Kind: UINodeFilePicker, Props: mustProps(UIFilePickerProps{Label: "Add PDFs", Mode: "open", Extensions: []string{"pdf"}, Multiple: true})},
				{ID: "dr", Kind: UINodeDraggable, Props: mustProps(UIDraggableProps{X: 10, Y: 20, Width: 120, Height: 60, BoundW: 600, BoundH: 800, Resizable: true, AspectRatio: 2.0})},
				{ID: "dlg", Kind: UINodeDialog, Props: mustProps(UIDialogProps{Title: "Studio", Open: true, Width: 560, MaxWidth: 680}), Children: []UINode{
					{ID: "btn", Kind: UINodeButton, Props: mustProps(UIButtonProps{Label: "Save", Variant: "primary", Icon: "check"})},
				}},
			},
		},
	}
	if err := tree.Validate(); err != nil {
		t.Fatalf("expected valid extended tree, got %v", err)
	}
	if err := (UIEvent{Rev: 1, Node: "dlg", Kind: UIEventClose}).Validate(); err != nil {
		t.Fatalf("expected valid close event, got %v", err)
	}

	badSlider := UITree{
		Rev: 1,
		Root: UINode{ID: "s", Kind: UINodeSlider, Props: mustProps(UISliderProps{Min: 1, Max: 0, Value: 0.5})},
	}
	if err := badSlider.Validate(); err == nil {
		t.Fatal("expected error for inverted slider min/max")
	}

	leftVal := 12.0
	rich := UITree{
		Rev: 2,
		Root: UINode{
			ID:   "ws",
			Kind: UINodeColumn,
			Props: mustProps(UIContainerProps{
				Fill:        true,
				Shortcuts:   []string{"Escape", "L", "Cmd+L"},
				BorderSides: [4]int{0, 0, 4, 0},
				Shadow:      [2]int{6, 6},
			}),
			Children: []UINode{
				{
					ID:   "toolbar",
					Kind: UINodeRow,
					Props: mustProps(UIContainerProps{
						Absolute: true,
						Left:     &leftVal,
						Justify:  "between",
						Align:    "center",
						Surface:  "paper",
					}),
					Children: []UINode{
						{
							ID:   "swatch_blue",
							Kind: UINodeButton,
							Props: mustProps(UIButtonProps{
								Label:       "Blue Ink",
								Variant:     "swatch",
								SwatchToken: "blue_ink",
								Width:       24,
								Height:      24,
							}),
						},
						{
							ID:   "open_pdf",
							Kind: UINodeButton,
							Props: mustProps(UIButtonProps{
								Label:    "Open",
								PickFile: &UIFilePickerProps{Label: "Open PDF", Mode: "open", Extensions: []string{"pdf"}},
							}),
						},
					},
				},
			},
		},
	}
	if err := rich.Validate(); err != nil {
		t.Fatalf("expected valid rich tree, got %v", err)
	}
	for _, ev := range []UIEvent{
		{Rev: 2, Node: "p1", Kind: UIEventDrop, Value: "120.5,88.0|sig_1"},
		{Rev: 2, Node: "vp", Kind: UIEventScroll, Value: "320,800,600"},
		{Rev: 2, Node: "vp", Kind: UIEventZoom, Value: "1.25"},
		{Rev: 2, Node: "ws", Kind: UIEventShortcut, Value: "Cmd+L"},
	} {
		if err := ev.Validate(); err != nil {
			t.Fatalf("expected valid event %+v, got %v", ev, err)
		}
	}

	validHostBtns := []UIButtonProps{
		{Label: "Settings", HostAction: "open_app_settings"},
		{Label: "Download", HostAction: "run_app_setting_action", HostSettingKey: "pdfium_wasm_path"},
	}
	for _, bp := range validHostBtns {
		if !validButtonProps(bp) {
			t.Fatalf("expected valid button props: %+v", bp)
		}
	}
	invalidHostBtns := []UIButtonProps{
		{Label: "Bad", HostAction: "unknown_action"},
		{Label: "MissingKey", HostAction: "run_app_setting_action"},
		{Label: "ExtraKey", HostAction: "open_app_settings", HostSettingKey: "pdfium_wasm_path"},
		{Label: "OrphanKey", HostSettingKey: "pdfium_wasm_path"},
	}
	for _, bp := range invalidHostBtns {
		if validButtonProps(bp) {
			t.Fatalf("expected invalid button props: %+v", bp)
		}
	}
}

func TestVideoSelectStyleAndTextInputWidthValidation(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}
	vol := 0.8
	valid := UITree{
		Rev: 1,
		Root: UINode{
			ID:   "root",
			Kind: UINodeColumn,
			Children: []UINode{
				{
					ID:   "vid",
					Kind: UINodeVideo,
					Props: toProps(UIVideoProps{
						Src:        "file:" + filepath.Join(t.TempDir(), "demo.mp4"),
						Fit:        "contain",
						Surface:    "stage",
						Fill:       true,
						Borderless: true,
						Rate:       1.5,
						Volume:     &vol,
						Poster:     "asset:poster.jpg",
					}),
				},
				{
					ID:   "loading_modal",
					Kind: UINodeDialog,
					Props: toProps(UIDialogProps{
						Title:    "Loading media…",
						Open:     true,
						Blocking: true,
						Width:    420,
					}),
				},
				{
					ID:   "sel",
					Kind: UINodeSelect,
					Props: toProps(UISelectProps{
						Label:   "Container",
						Value:   "mp4",
						Style:   "dropdown",
						Options: []SurfaceOption{{Label: "MP4", Value: "mp4"}},
					}),
				},
				{
					ID:   "inp",
					Kind: UINodeTextInput,
					Props: toProps(UITextInputProps{
						Value: "00:10",
						Width: 78,
					}),
				},
				{
					ID:   "compact_tabs",
					Kind: UINodeTabs,
					Props: toProps(UITabsProps{
						Active:  "a",
						Compact: true,
						Tabs:    []SurfaceOption{{Label: "A", Value: "a"}, {Label: "B", Value: "b"}},
					}),
				},
			},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid video/select/input tree, got %v", err)
	}
	if err := (UIEvent{Rev: 1, Node: "vid", Kind: UIEventMedia, Value: "pos=1.200|dur=10.000|playing=1|ended=0|ready=1|err="}).Validate(); err != nil {
		t.Fatalf("expected valid UIEventMedia, got %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"video_http_src", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"https://example.com/a.mp4"}}}`},
		{"video_bad_rate", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4","rate":10}}}`},
		{"video_bad_volume", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4","volume":1.5}}}`},
		{"video_bad_surface", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4","surface":"ink"}}}`},
		{"video_children", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4"},"children":[{"id":"c","kind":"column"}]}}`},
		{"select_bad_style", `{"rev":1,"root":{"id":"s","kind":"select","props":{"style":"pills","options":[{"label":"A","value":"a"}]}}}`},
		{"input_bad_width", `{"rev":1,"root":{"id":"i","kind":"text_input","props":{"width":9999}}}`},
	}
	for _, tc := range invalidCases {
		if _, err := DecodeTree([]byte(tc.raw)); err == nil {
			t.Fatalf("case %s: expected ErrUITree, got nil", tc.name)
		}
	}
}

func TestLiveUIHardeningRegressions(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}

	// Canvas op: "line" keeps H, "text" keeps Width (font size), mismatched fields rejected.
	validCanvas := UITree{
		Rev: 1,
		Root: UINode{
			ID: "c", Kind: UINodeCanvas,
			Props: toProps(UICanvasProps{
				Width: 400, Height: 200,
				Ops: []UICanvasOp{
					{Kind: "line", Token: "ink", X: 0, Y: 10, W: 100, H: 10, Width: 2},
					{Kind: "text", Token: "ink", X: 5, Y: 5, Width: 14, Text: "hi"},
				},
			}),
		},
	}
	if err := validCanvas.Validate(); err != nil {
		t.Fatalf("expected valid line(H) and text(Width) canvas ops, got %v", err)
	}

	badOps := []UICanvasOp{
		{Kind: "rect", Token: "ink", W: 10, H: 10, Text: "nope"},
		{Kind: "stroke_path", Token: "ink", X: 1, Points: []float64{0, 0, 10, 10}},
		{Kind: "image", Src: "asset:a.png", Token: "ink"},
		{Kind: "text", Token: "ink", Text: "hi", W: 10},
		{Kind: "rect", Token: "ink", X: 100000, W: 10, H: 10},
	}
	for i, op := range badOps {
		tr := UITree{Rev: 1, Root: UINode{ID: "c", Kind: UINodeCanvas, Props: toProps(UICanvasProps{Width: 100, Height: 100, Ops: []UICanvasOp{op}})}}
		if err := tr.Validate(); !errors.Is(err, ErrUITree) {
			t.Fatalf("badOps[%d]: expected ErrUITree, got %v", i, err)
		}
	}

	// BindVideo pointing to mounted non-video node or self rejected; unmounted allowed.
	badBind := UITree{
		Rev: 1,
		Root: UINode{
			ID: "col", Kind: UINodeColumn,
			Children: []UINode{
				{ID: "lbl", Kind: UINodeText, Props: toProps(UITextProps{Text: "0:00", BindVideoTime: "col"})},
			},
		},
	}
	if err := badBind.Validate(); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for BindVideoTime pointing to mounted column, got %v", err)
	}
	selfBind := UITree{
		Rev: 1,
		Root: UINode{ID: "lbl", Kind: UINodeText, Props: toProps(UITextProps{Text: "0:00", BindVideoTime: "lbl"})},
	}
	if err := selfBind.Validate(); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for self-binding BindVideoTime, got %v", err)
	}

	// Button mutual exclusion, icon_only without label/tooltip, relative shell_path
	badButtons := []UIButtonProps{
		{Label: "Both", Action: "a", HostAction: "open_app_settings"},
		{Icon: "play", IconOnly: true},
		{Label: "Open", ShellAction: "open", ShellPath: "relative/file.txt"},
		{Label: "Open Folder", ShellAction: ShellActionOpenFolder, ShellPath: "relative/dir"},
		{Label: "Bad Action", ShellAction: "execute", ShellPath: "/abs/file.txt"},
		{Label: "Path Without Action", ShellPath: "/abs/file.txt"},
	}
	for i, bp := range badButtons {
		tr := UITree{Rev: 1, Root: UINode{ID: "b", Kind: UINodeButton, Props: toProps(bp)}}
		if err := tr.Validate(); !errors.Is(err, ErrUITree) {
			t.Fatalf("badButtons[%d]: expected ErrUITree, got %v", i, err)
		}
	}

	absSample := filepath.Join(t.TempDir(), "out.pdf")
	for _, act := range []string{ShellActionReveal, ShellActionOpen, ShellActionOpenFolder} {
		tr := UITree{
			Rev: 1,
			Root: UINode{
				ID:   "b",
				Kind: UINodeButton,
				Props: toProps(UIButtonProps{
					Label:       "Act",
					ShellAction: act,
					ShellPath:   absSample,
				}),
			},
		}
		if err := tr.Validate(); err != nil {
			t.Fatalf("expected valid button for ShellAction=%q, got %v", act, err)
		}
	}

	// SafeShellPath validation & normalization
	if got, ok := SafeShellPath(absSample + string(filepath.Separator) + "." + string(filepath.Separator)); !ok || got != absSample {
		t.Fatalf("SafeShellPath(unclean) = (%q, %v), want (%q, true)", got, ok, absSample)
	}
	for _, bad := range []string{
		"",
		"   ",
		"relative/file.txt",
		absSample + "\x00",
		absSample + "\n",
		absSample + "/" + strings.Repeat("a", 1025),
		string([]byte{0xff, 0xfe}),
	} {
		if got, ok := SafeShellPath(bad); ok {
			t.Fatalf("SafeShellPath(%q) = (%q, true), want (_, false)", bad, got)
		}
	}

	// Split collapsed allows Size < Min, non-collapsed rejects Size < Min
	collapsedSplit := UITree{
		Rev: 1,
		Root: UINode{
			ID: "s", Kind: UINodeSplit,
			Props: toProps(UISplitProps{Size: 0, Min: 100, Max: 400, Collapsed: true}),
			Children: []UINode{
				{ID: "a", Kind: UINodeColumn},
				{ID: "b", Kind: UINodeColumn},
			},
		},
	}
	if err := collapsedSplit.Validate(); err != nil {
		t.Fatalf("expected collapsed split with Size=0 < Min=100 to be valid, got %v", err)
	}
	expandedSplit := collapsedSplit
	expandedSplit.Root.Props = toProps(UISplitProps{Size: 50, Min: 100, Max: 400, Collapsed: false})
	if err := expandedSplit.Validate(); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected non-collapsed split with Size < Min to fail, got %v", err)
	}
}

func TestUISliderPropsBounds(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}

	badSliders := []struct {
		name  string
		props UISliderProps
	}{
		{"min_under_neg_1e9", UISliderProps{Min: -1e9 - 1, Max: 10, Value: 0}},
		{"max_over_1e9", UISliderProps{Min: 0, Max: 1e9 + 1, Value: 0}},
		{"value_over_1e9", UISliderProps{Min: 0, Max: 10, Value: 1e9 + 1}},
		{"step_over_1e9", UISliderProps{Min: 0, Max: 10, Value: 5, Step: 1e9 + 1}},
		{"value_scale_over_1e6", UISliderProps{Min: 0, Max: 10, Value: 5, ValueScale: 1e6 + 1}},
		{"min_eq_max", UISliderProps{Min: 5, Max: 5, Value: 5}},
		{"value_lt_min", UISliderProps{Min: 5, Max: 10, Value: 4}},
		{"value_gt_max", UISliderProps{Min: 5, Max: 10, Value: 11}},
		{"neg_step", UISliderProps{Min: 0, Max: 10, Value: 5, Step: -1}},
		{"neg_value_scale", UISliderProps{Min: 0, Max: 10, Value: 5, ValueScale: -1}},
		{"width_over_4096", UISliderProps{Min: 0, Max: 10, Value: 5, Width: 4097}},
	}
	for _, tc := range badSliders {
		tr := UITree{Rev: 1, Root: UINode{ID: "s", Kind: UINodeSlider, Props: toProps(tc.props)}}
		if err := tr.Validate(); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

func TestUITextInputMultilineAndPassword(t *testing.T) {
	valid := []string{
		`{"rev":1,"root":{"id":"r","kind":"column","props":{"border_token":"warning","border_size":2},"children":[{"id":"p","kind":"text_input","props":{"multiline":true,"lines":3,"max_lines":6,"placeholder":"Describe edit"}},{"id":"k","kind":"text_input","props":{"password":true,"placeholder":"API key"}},{"id":"w","kind":"text","props":{"text":"Caution","variant":"warning"}}]}}`,
		`{"rev":1,"root":{"id":"p","kind":"text_input","props":{"multiline":true,"lines":2}}}`,
	}
	for i, raw := range valid {
		if _, err := DecodeTree([]byte(raw)); err != nil {
			t.Fatalf("valid[%d]: expected valid tree, got %v", i, err)
		}
	}

	invalid := []struct {
		name string
		raw  string
	}{
		{"password_and_multiline", `{"rev":1,"root":{"id":"p","kind":"text_input","props":{"password":true,"multiline":true}}}`},
		{"lines_negative", `{"rev":1,"root":{"id":"p","kind":"text_input","props":{"multiline":true,"lines":-1}}}`},
		{"lines_over_12", `{"rev":1,"root":{"id":"p","kind":"text_input","props":{"multiline":true,"lines":13}}}`},
		{"max_lines_over_24", `{"rev":1,"root":{"id":"p","kind":"text_input","props":{"multiline":true,"max_lines":25}}}`},
		{"max_lines_lt_lines", `{"rev":1,"root":{"id":"p","kind":"text_input","props":{"multiline":true,"lines":6,"max_lines":4}}}`},
	}
	for _, tc := range invalid {
		if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

func TestUIFileDropPropsAndEventValidation(t *testing.T) {
	ev := UIEvent{Rev: 3, Node: "root", Kind: UIEventFileDrop, Value: "/tmp/a.mp4\n/tmp/b.mkv"}
	if err := ev.Validate(); err != nil {
		t.Fatalf("expected valid file_drop event, got %v", err)
	}

	valid := []string{
		`{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"extensions":["mp4","mkv"],"multiple":true,"hint":"Drop media"}},"children":[{"id":"sc","kind":"scroll","props":{"file_drop":{"allow_dirs":true}}}]}}`,
		`{"rev":1,"root":{"id":"emp","kind":"empty","props":{"title":"No media","file_drop":{"extensions":["mp4"],"multiple":false,"hint":"Drop video","disabled":false}}}}`,
	}
	for i, raw := range valid {
		if _, err := DecodeTree([]byte(raw)); err != nil {
			t.Fatalf("valid[%d]: expected valid tree, got %v", i, err)
		}
	}

	tooManyExts := make([]string, 33)
	for i := range tooManyExts {
		tooManyExts[i] = `"mp4"`
	}
	longHint := strings.Repeat("a", 121)

	invalid := []struct {
		name string
		raw  string
	}{
		{"ext_with_dot", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"extensions":[".mp4"]}}}}`},
		{"ext_uppercase", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"extensions":["MP4"]}}}}`},
		{"ext_spaces", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"extensions":["mp 4"]}}}}`},
		{"too_many_exts", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"extensions":[` + strings.Join(tooManyExts, ",") + `]}}}}`},
		{"hint_too_long", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"hint":"` + longHint + `"}}}}`},
		{"hint_control_char", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"hint":"drop\nhere"}}}}`},
		{"unknown_field", `{"rev":1,"root":{"id":"root","kind":"column","props":{"file_drop":{"unknown":true}}}}`},
		{"empty_invalid_ext", `{"rev":1,"root":{"id":"emp","kind":"empty","props":{"title":"Empty","file_drop":{"extensions":[".png"]}}}}`},
	}
	for _, tc := range invalid {
		if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

func TestValidateUITreeWebView(t *testing.T) {
	valid := []string{
		`{"rev":1,"root":{"id":"root","kind":"column","children":[{"id":"wv","kind":"webview","props":{"src":"http://127.0.0.1:54321/e/tok/1/embed.html","fill":true,"borderless":true,"surface":"stage"}}]}}`,
		`{"rev":1,"root":{"id":"root","kind":"column","children":[{"id":"wv","kind":"webview","props":{"src":"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ","width":640,"height":360,"surface":"paper"}}]}}`,
	}
	for i, raw := range valid {
		if _, err := DecodeTree([]byte(raw)); err != nil {
			t.Fatalf("valid[%d]: expected valid tree, got %v", i, err)
		}
	}

	invalid := []struct {
		name string
		raw  string
	}{
		{"plain_http", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"http://example.com/embed"}}}`},
		{"file_scheme", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"file:///etc/passwd"}}}`},
		{"js_scheme", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"javascript:alert(1)"}}}`},
		{"data_scheme", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"data:text/html,hi"}}}`},
		{"missing_src", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"fill":true}}}`},
		{"with_children", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"https://example.com"},"children":[{"id":"c","kind":"text","props":{"text":"x"}}]}}`},
		{"unknown_prop", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"https://example.com","extra":1}}}`},
		{"bad_surface", `{"rev":1,"root":{"id":"wv","kind":"webview","props":{"src":"https://example.com","surface":"ink"}}}`},
		{"exceeds_max_webviews", `{"rev":1,"root":{"id":"root","kind":"column","children":[{"id":"w1","kind":"webview","props":{"src":"https://example.com/1"}},{"id":"w2","kind":"webview","props":{"src":"https://example.com/2"}},{"id":"w3","kind":"webview","props":{"src":"https://example.com/3"}}]}}`},
	}
	for _, tc := range invalid {
		if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

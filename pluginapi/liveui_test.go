package pluginapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func TestSurfaceLiveRequiresCapability(t *testing.T) {
	manifest := Manifest{
		Schema:       1,
		ID:           "org.example.live",
		Name:         "Live",
		Version:      "1.0.0",
		Platform:     "darwin-arm64",
		Publisher:    Publisher{Name: "Example", PublicKey: strings.Repeat("A", 43) + "="},
		Capabilities: []Capability{Process},
		Entry:        Entry{Kind: "sidecar", Path: "bin/live", Protocol: Protocol},
		Tools:        []Tool{{ID: "live", Name: "Live", Description: "Live tool", Category: "General"}},
		Files:        map[string]FileInfo{"bin/live": {SHA256: strings.Repeat("a", 64), Size: 10, Executable: true}},
	}
	// Fix public key to valid 32-byte base64
	manifest.Publisher.PublicKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

	raw := []byte(`{
		"schema": 1,
		"tools": [{
			"id": "live",
			"live": {"initial_title": "Loading..."},
			"fields": [],
			"actions": []
		}]
	}`)

	if _, err := DecodeSurfaces(raw, manifest); !errors.Is(err, ErrSurface) {
		t.Fatalf("expected ErrSurface without ui.live capability, got %v", err)
	}

	manifest.Capabilities = append(manifest.Capabilities, UILive)
	doc, err := DecodeSurfaces(raw, manifest)
	if err != nil {
		t.Fatalf("expected valid live surface with ui.live, got %v", err)
	}
	if doc.Tools[0].Live == nil || doc.Tools[0].Live.InitialTitle != "Loading..." {
		t.Fatalf("unexpected Live config: %+v", doc.Tools[0].Live)
	}
}

func TestDecodeTreeValidAndLimits(t *testing.T) {
	valid := []byte(`{
		"rev": 1,
		"root": {
			"id": "root",
			"kind": "split",
			"props": {"axis": "h", "size": 280, "min": 200, "max": 420},
			"children": [
				{
					"id": "left",
					"kind": "scroll",
					"children": [{
						"id": "items",
						"kind": "list",
						"props": {"selected": "row1"},
						"children": [
							{"id": "row1", "kind": "text", "props": {"text": "Hello", "variant": "title"}}
						]
					}]
				},
				{
					"id": "right",
					"kind": "column",
					"props": {"gap": 12, "padding": 16, "surface": "paper", "border": true},
					"children": [
						{"id": "inp", "kind": "text_input", "props": {"value": "hi", "placeholder": "Type..."}},
						{"id": "btn", "kind": "button", "props": {"label": "Run", "variant": "primary", "action": "save"}},
						{"id": "img", "kind": "image", "props": {"src": "asset:card.png", "fit": "contain", "alt": "Card"}},
						{"id": "prog", "kind": "progress", "props": {"done": 1, "total": 2, "label": "Half"}},
						{"id": "emp", "kind": "empty", "props": {"title": "Empty", "subtitle": "Nothing yet"}},
						{"id": "sel", "kind": "select", "props": {"label": "Ink", "value": "orig", "options": [{"value": "orig", "label": "Original"}]}},
						{"id": "tog", "kind": "toggle", "props": {"label": "Remove BG", "checked": true, "style": "chip"}},
						{"id": "tabs", "kind": "tabs", "props": {"active": "vault", "tabs": [{"value": "vault", "label": "Vault"}, {"value": "draw", "label": "Draw"}]}},
						{"id": "fp", "kind": "file_picker", "props": {"label": "Open PDF", "mode": "open", "extensions": ["pdf"]}},
						{"id": "dp", "kind": "dir_picker", "props": {"label": "Output Folder", "value": "/tmp"}},
						{"id": "canv", "kind": "canvas", "props": {"width": 560, "height": 240, "src": "asset:page.png", "interactive": true, "ops": [{"kind": "stroke_path", "token": "ink", "width": 3, "points": [10, 10, 20, 20]}]}, "children": [
							{"id": "drag1", "kind": "draggable", "props": {"x": 50, "y": 60, "width": 150, "height": 60, "bound_w": 560, "bound_h": 240, "selected": true}, "children": [
								{"id": "sig_img", "kind": "image", "props": {"src": "asset:sig1.png", "width": 150, "height": 60}}
							]}
						]}
					]
				}
			]
		}
	}`)
	tree, err := DecodeTree(valid)
	if err != nil {
		t.Fatalf("expected valid tree, got %v", err)
	}
	if tree.Rev != 1 || tree.Root.ID != "root" {
		t.Fatalf("unexpected decoded tree: %+v", tree)
	}

	cases := []struct {
		name string
		raw  string
	}{
		{"zero_rev", `{"rev":0,"root":{"id":"r","kind":"column"}}`},
		{"dup_id", `{"rev":1,"root":{"id":"r","kind":"column","children":[{"id":"r","kind":"text","props":{"text":"a"}}]}}`},
		{"bad_id", `{"rev":1,"root":{"id":"Bad ID!","kind":"column"}}`},
		{"unknown_kind", `{"rev":1,"root":{"id":"r","kind":"webview"}}`},
		{"unknown_prop", `{"rev":1,"root":{"id":"r","kind":"text","props":{"text":"a","color":"#ff0000"}}}`},
		{"text_with_children", `{"rev":1,"root":{"id":"r","kind":"text","props":{"text":"a"},"children":[{"id":"c","kind":"column"}]}}`},
		{"split_one_child", `{"rev":1,"root":{"id":"r","kind":"split","children":[{"id":"a","kind":"column"}]}}`},
		{"image_escape", `{"rev":1,"root":{"id":"r","kind":"image","props":{"src":"asset:../secret.png"}}}`},
		{"image_http", `{"rev":1,"root":{"id":"r","kind":"image","props":{"src":"https://example.com/a.png"}}}`},
		{"progress_overflow", `{"rev":1,"root":{"id":"r","kind":"progress","props":{"done":5,"total":2}}}`},
		{"canvas_bad_token", `{"rev":1,"root":{"id":"r","kind":"canvas","props":{"width":100,"height":100,"ops":[{"kind":"rect","token":"#ff0000","w":10,"h":10}]}}}`},
		{"canvas_odd_stroke", `{"rev":1,"root":{"id":"r","kind":"canvas","props":{"width":100,"height":100,"ops":[{"kind":"stroke_path","points":[1,2,3]}]}}}`},
		{"select_empty_options", `{"rev":1,"root":{"id":"r","kind":"select","props":{"label":"L","options":[]}}}`},
		{"file_picker_bad_mode", `{"rev":1,"root":{"id":"r","kind":"file_picker","props":{"label":"Open","mode":"exec"}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
				t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
			}
		})
	}
}

func TestTreeDepthAndNodeCountLimits(t *testing.T) {
	// Depth 33 should fail
	deep := UINode{ID: "n0", Kind: UINodeColumn}
	cur := &deep
	for i := 1; i <= MaxUIDepth; i++ {
		cur.Children = []UINode{{ID: fmt.Sprintf("n%d", i), Kind: UINodeColumn}}
		cur = &cur.Children[0]
	}
	if err := (UITree{Rev: 1, Root: deep}).Validate(); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected depth limit error, got %v", err)
	}

	// Node count > 2048 should fail
	root := UINode{ID: "root", Kind: UINodeColumn}
	for i := 0; i < MaxUINodes; i++ {
		root.Children = append(root.Children, UINode{
			ID:    fmt.Sprintf("t%d", i),
			Kind:  UINodeText,
			Props: map[string]json.RawMessage{"text": json.RawMessage(`"x"`)},
		})
	}
	if err := (UITree{Rev: 1, Root: root}).Validate(); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected node count limit error, got %v", err)
	}
}

func FuzzDecodeTree(f *testing.F) {
	f.Add([]byte(`{"rev":1,"root":{"id":"root","kind":"column","children":[{"id":"t","kind":"text","props":{"text":"hi"}}]}}`))
	f.Add([]byte(`{"rev":0,"root":{"id":"x","kind":"unknown"}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if bytes.ContainsRune(data, 0) {
			return
		}
		_, _ = DecodeTree(data)
	})
}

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
						Src:        "file:/tmp/demo.mp4",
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

func TestLiveCanvasBindAndScrimValidation(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}

	valid := UITree{
		Rev: 1,
		Root: UINode{
			ID:   "root",
			Kind: UINodeColumn,
			Children: []UINode{
				{
					ID:   "time_lbl",
					Kind: UINodeText,
					Props: toProps(UITextProps{
						Text:          "00:00.0 / 02:00.0",
						BindVideoTime: "video_player",
						BindDuration:  120,
						TabularNums:   true,
					}),
				},
				{
					ID:   "trim_canvas",
					Kind: UINodeCanvas,
					Props: toProps(UICanvasProps{
						Width:         600,
						Height:        52,
						Clickable:     true,
						BindVideo:     "video_player",
						BindDuration:  120,
						BindPos:       12.5,
						PlayheadWidth: 4,
						Ops: []UICanvasOp{
							{Kind: "rect", Token: "scrim", X: 0, Y: 0, W: 80, H: 52},
						},
					}),
				},
			},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid scrim & video-bound HUD tree, got %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"bad_canvas_bind_video", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"bind_video":"Bad ID!"}}}`},
		{"bad_canvas_duration", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"bind_duration":-1}}}`},
		{"bad_canvas_playhead_w", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"playhead_width":30}}}`},
		{"bad_text_bind_video", `{"rev":1,"root":{"id":"t","kind":"text","props":{"text":"00:00","bind_video_time":"Bad ID!"}}}`},
		{"bad_text_duration", `{"rev":1,"root":{"id":"t","kind":"text","props":{"text":"00:00","bind_duration":-5}}}`},
	}
	for _, tc := range invalidCases {
		if _, err := DecodeTree([]byte(tc.raw)); err == nil {
			t.Fatalf("case %s: expected ErrUITree, got nil", tc.name)
		}
	}
}

func TestValidateLiveUITreeCanvasFitAndClamp(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}

	valid := UITree{
		Rev: 1,
		Root: UINode{
			ID:   "root",
			Kind: UINodeColumn,
			Children: []UINode{
				{
					ID:   "video_player",
					Kind: UINodeVideo,
					Props: toProps(UIVideoProps{
						Src:        "asset:proxy.mp4",
						ClampStart: 10,
						ClampEnd:   45,
					}),
				},
				{
					ID:   "trim_canvas",
					Kind: UINodeCanvas,
					Props: toProps(UICanvasProps{
						Width:        600,
						Height:       52,
						Clickable:    true,
						BindVideo:    "video_player",
						BindDuration: 120,
						BindPos:      15,
						BindMin:      10,
						BindMax:      45,
						Ops: []UICanvasOp{
							{Kind: "image", Src: "asset:strip.jpg", Fit: "fill", X: 0, Y: 0, W: 600, H: 52},
						},
					}),
				},
			},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid Fit + BindMin/Max + ClampStart/End tree, got %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"bad_op_fit", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"ops":[{"kind":"image","src":"asset:a.jpg","fit":"stretch","w":200,"h":50}]}}}`},
		{"fit_on_non_image", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"ops":[{"kind":"rect","token":"ink","fit":"fill","w":200,"h":50}]}}}`},
		{"bad_canvas_bind_min_neg", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"bind_min":-1}}}`},
		{"bad_canvas_bind_inverted", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":50,"bind_min":30,"bind_max":10}}}`},
		{"bad_video_clamp_neg", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4","clamp_start":-2}}}`},
		{"bad_video_clamp_inverted", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"asset:a.mp4","clamp_start":50,"clamp_end":20}}}`},
		{"bad_video_https", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"https://example.com/a.mp4"}}}`},
		{"bad_video_localhost", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://localhost:8080/a.mp4"}}}`},
		{"bad_video_lan", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://192.168.1.1:8080/a.mp4"}}}`},
		{"bad_video_no_port", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://127.0.0.1/a.mp4"}}}`},
		{"bad_video_port0", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://127.0.0.1:0/a.mp4"}}}`},
		{"bad_video_userinfo", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://user@127.0.0.1:8080/a.mp4"}}}`},
		{"bad_video_dotdot", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://127.0.0.1:8080/s/../a.mp4"}}}`},
		{"bad_video_query", `{"rev":1,"root":{"id":"v","kind":"video","props":{"src":"http://127.0.0.1:8080/s/a.mp4?tok=1"}}}`},
	}
	for _, tc := range invalidCases {
		if _, err := DecodeTree([]byte(tc.raw)); err == nil {
			t.Fatalf("case %s: expected ErrUITree, got nil", tc.name)
		}
	}
	if !ValidUIVideoSrc("http://127.0.0.1:54321/s/abc123/1/stream.mp4") {
		t.Fatalf("expected valid loopback video URL to pass ValidUIVideoSrc")
	}
}


func TestValidateLiveUICanvasEditorProps(t *testing.T) {
	toProps := func(v any) map[string]json.RawMessage {
		raw, _ := json.Marshal(v)
		var out map[string]json.RawMessage
		_ = json.Unmarshal(raw, &out)
		return out
	}

	for _, dm := range []string{"", "stroke", "rect", "ellipse", "line", "arrow"} {
		tree := UITree{
			Rev: 1,
			Root: UINode{
				ID:   "edit_canvas",
				Kind: UINodeCanvas,
				Props: toProps(UICanvasProps{
					Width:       640,
					Height:      480,
					Interactive: true,
					BrushColor:  "#C8282888",
					BrushWidth:  128,
					DragMode:    dm,
					Ops: []UICanvasOp{
						{Kind: "stroke_path", Color: "#D93829", Width: 6, Points: []float64{10, 10, 50, 50}},
						{Kind: "rect", Color: "#4A5D4540", X: 5, Y: 5, W: 20, H: 20},
						{Kind: "line", Color: "#1F2822", X: 0, Y: 0, W: 10, Width: 2},
						{Kind: "text", Color: "#FFFFFF", X: 10, Y: 10, Text: "Hi"},
					},
				}),
			},
		}
		if err := tree.Validate(); err != nil {
			t.Fatalf("drag_mode %q: expected valid tree, got %v", dm, err)
		}
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"brush_width_over_128", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"brush_width":129}}}`},
		{"bad_brush_color_short", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"brush_color":"#fff"}}}`},
		{"bad_brush_color_name", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"brush_color":"red"}}}`},
		{"bad_brush_color_hex", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"brush_color":"#GGGGGG"}}}`},
		{"bad_drag_mode", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"drag_mode":"polygon"}}}`},
		{"bad_op_color", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"ops":[{"kind":"rect","color":"rgb(0,0,0)","w":10,"h":10}]}}}`},
		{"color_on_image_op", `{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":200,"height":200,"ops":[{"kind":"image","src":"asset:a.png","color":"#112233","w":10,"h":10}]}}}`},
	}
	for _, tc := range invalidCases {
		if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("case %s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

func TestLiveUIDepth32WireRoundTripAndStrictShape(t *testing.T) {
	encodeProps := func(v any) map[string]json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]json.RawMessage
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	leaf := UINode{
		ID:   "canvas-leaf",
		Kind: UINodeCanvas,
		Props: encodeProps(UICanvasProps{
			Width:  100,
			Height: 100,
			Ops: []UICanvasOp{
				{Kind: "stroke_path", Color: "#D93829", Width: 2, Points: []float64{1, 2, 3, 4}},
			},
		}),
	}
	cur := leaf
	for d := MaxUIDepth - 1; d >= 1; d-- {
		cur = UINode{
			ID:   "n-" + string(rune('a'+(d%26))) + "-" + string(rune('0'+(d/26))) + "-" + string(rune('0'+(d%10))),
			Kind: UINodeColumn,
			Props: encodeProps(UIContainerProps{
				BorderSides: [4]int{1, 0, 1, 0},
				Shadow:      [2]int{2, 2},
			}),
			Children: []UINode{cur},
		}
	}
	tree := UITree{Rev: 1, Root: cur}
	if err := tree.Validate(); err != nil {
		t.Fatalf("depth-%d tree.Validate failed: %v", MaxUIDepth, err)
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteMessage(&buf, Message{JSONRPC: "2.0", Method: MethodUITree, Params: raw}); err != nil {
		t.Fatalf("WriteMessage depth-%d tree: %v", MaxUIDepth, err)
	}
	msg, err := ReadMessage(bufio.NewReader(&buf))
	if err != nil {
		t.Fatalf("ReadMessage depth-%d tree: %v", MaxUIDepth, err)
	}
	decoded, err := DecodeTree(msg.Params)
	if err != nil {
		t.Fatalf("DecodeTree depth-%d tree: %v", MaxUIDepth, err)
	}
	node := decoded.Root
	for d := 1; d < MaxUIDepth; d++ {
		if _, err := DecodeProps[UIContainerProps](node); err != nil {
			t.Fatalf("DecodeProps[UIContainerProps] depth %d: %v", d, err)
		}
		node = node.Children[0]
	}
	if _, err := DecodeProps[UICanvasProps](node); err != nil {
		t.Fatalf("DecodeProps[UICanvasProps]: %v", err)
	}

	// HIGH-02: DecodeTree and DecodeProps reject trailing JSON, nulls, dupes, and case aliases.
	badTrees := []string{
		`{"rev":1,"root":{"id":"r","kind":"column"}}{"extra":1}`,
		`{"rev":1,"root":{"id":"r","kind":"column","props":null}}`,
		`{"rev":1,"root":{"id":"r","kind":"column","props":{"gap":4,"GAP":8}}}`,
	}
	for _, rawTree := range badTrees {
		if _, err := DecodeTree([]byte(rawTree)); !errors.Is(err, ErrUITree) {
			t.Fatalf("expected ErrUITree for %s, got %v", rawTree, err)
		}
	}
	badNode := UINode{
		ID:   "t",
		Kind: UINodeText,
		Props: map[string]json.RawMessage{
			"text": json.RawMessage(`"ok"`),
			"TEXT": json.RawMessage(`"dup"`),
		},
	}
	if _, err := DecodeProps[UITextProps](badNode); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for case-aliased props, got %v", err)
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

func TestDecodePropsStrictness(t *testing.T) {
	// Valid nested props decode cleanly.
	validNode := UINode{
		ID:   "b1",
		Kind: UINodeButton,
		Props: map[string]json.RawMessage{
			"label":   json.RawMessage(`"Save"`),
			"variant": json.RawMessage(`"primary"`),
		},
	}
	bp, err := DecodeProps[UIButtonProps](validNode)
	if err != nil || bp.Label != "Save" || bp.Variant != "primary" {
		t.Fatalf("DecodeProps valid failed: %+v, err=%v", bp, err)
	}

	// Unknown field rejected.
	if _, err := DecodeProps[UIButtonProps](UINode{
		ID:   "b2",
		Kind: UINodeButton,
		Props: map[string]json.RawMessage{
			"unknown_field": json.RawMessage(`"x"`),
		},
	}); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for unknown prop, got %v", err)
	}

	// Null value rejected.
	if _, err := DecodeProps[UIButtonProps](UINode{
		ID:   "b3",
		Kind: UINodeButton,
		Props: map[string]json.RawMessage{
			"label": json.RawMessage(`null`),
		},
	}); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for null prop, got %v", err)
	}

	// Trailing JSON rejected.
	if _, err := DecodeProps[UIButtonProps](UINode{
		ID:   "b4",
		Kind: UINodeButton,
		Props: map[string]json.RawMessage{
			"label": json.RawMessage(`"ok" "extra"`),
		},
	}); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for trailing JSON, got %v", err)
	}

	// Exact duplicate key inside nested prop JSON rejected.
	if _, err := DecodeProps[UICanvasProps](UINode{
		ID:   "c1",
		Kind: UINodeCanvas,
		Props: map[string]json.RawMessage{
			"width":  json.RawMessage(`100`),
			"height": json.RawMessage(`100`),
			"ops":    json.RawMessage(`[{"kind":"rect","w":1,"w":2,"h":1}]`),
		},
	}); !errors.Is(err, ErrUITree) {
		t.Fatalf("expected ErrUITree for duplicate key in nested prop JSON, got %v", err)
	}
}

func TestDecodeTreeStrictnessExtra(t *testing.T) {
	badTrees := []struct {
		name string
		raw  string
	}{
		{"top_level_null", `null`},
		{"root_null", `{"rev":1,"root":null}`},
		{"unknown_top_level", `{"rev":1,"extra":1,"root":{"id":"r","kind":"column"}}`},
		{"unknown_node_field", `{"rev":1,"root":{"id":"r","kind":"column","extra":1}}`},
		{"exact_dup_top_level", `{"rev":1,"rev":2,"root":{"id":"r","kind":"column"}}`},
	}
	for _, tc := range badTrees {
		if _, err := DecodeTree([]byte(tc.raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}
}

func TestValidateUICanvasOpBounds(t *testing.T) {
	nonFinites := []float64{math.Inf(1), math.Inf(-1), math.NaN()}
	for _, nf := range nonFinites {
		ops := []UICanvasOp{
			{Kind: "rect", X: nf, W: 10, H: 10},
			{Kind: "rect", Y: nf, W: 10, H: 10},
			{Kind: "rect", W: nf, H: 10},
			{Kind: "rect", W: 10, H: nf},
			{Kind: "rect", W: 10, H: 10, Width: nf},
			{Kind: "stroke_path", Points: []float64{0, 0, nf, 10}},
		}
		for i, op := range ops {
			if err := validateUICanvasOp(op); !errors.Is(err, ErrUITree) {
				t.Fatalf("nonFinite %v op[%d]: expected ErrUITree, got %v", nf, i, err)
			}
		}
	}

	tooManyPoints := make([]float64, 2050)
	badOps := []struct {
		name string
		op   UICanvasOp
	}{
		{"neg_w", UICanvasOp{Kind: "rect", W: -1, H: 10}},
		{"neg_h", UICanvasOp{Kind: "rect", W: 10, H: -1}},
		{"neg_width", UICanvasOp{Kind: "rect", W: 10, H: 10, Width: -0.5}},
		{"width_over_256", UICanvasOp{Kind: "rect", W: 10, H: 10, Width: 256.1}},
		{"x_under_min", UICanvasOp{Kind: "rect", X: -65537, W: 10, H: 10}},
		{"y_under_min", UICanvasOp{Kind: "rect", Y: -65537, W: 10, H: 10}},
		{"points_under_min", UICanvasOp{Kind: "stroke_path", Points: []float64{-65537, 0, 10, 10}}},
		{"points_over_max", UICanvasOp{Kind: "stroke_path", Points: []float64{0, 0, 65537, 10}}},
		{"points_over_2048", UICanvasOp{Kind: "stroke_path", Points: tooManyPoints}},
	}
	for _, tc := range badOps {
		if err := validateUICanvasOp(tc.op); !errors.Is(err, ErrUITree) {
			t.Fatalf("%s: expected ErrUITree, got %v", tc.name, err)
		}
	}

	// JSON DecodeTree with 1e40 (float32 overflow) on canvas op coords and slider bounds.
	overflowTrees := []string{
		`{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":100,"height":100,"ops":[{"kind":"rect","x":1e40,"w":10,"h":10}]}}}`,
		`{"rev":1,"root":{"id":"c","kind":"canvas","props":{"width":100,"height":100,"ops":[{"kind":"rect","w":1e40,"h":10}]}}}`,
		`{"rev":1,"root":{"id":"s","kind":"slider","props":{"min":0,"max":1e40,"value":0}}}`,
	}
	for i, raw := range overflowTrees {
		if _, err := DecodeTree([]byte(raw)); !errors.Is(err, ErrUITree) {
			t.Fatalf("overflowTrees[%d]: expected ErrUITree, got %v", i, err)
		}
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

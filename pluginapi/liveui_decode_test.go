package pluginapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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


package pluginapi

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
)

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


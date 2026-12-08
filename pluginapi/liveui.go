package pluginapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)


const (
	MethodUIOpen  = "ui.open"
	MethodUITree  = "ui.tree"
	MethodUIEvent = "ui.event"
	MethodUIClose = "ui.close"

	MaxUINodes      = 2048
	MaxUIDepth      = 32
	MaxUITextBytes       = 8192
	MaxUIAssetBytes      = 32 << 20
	MaxUIVideoAssetBytes = 256 << 20
	MaxUICanvasOps       = 4096
	MaxUIWebViews        = 2
)

const (
	UINodeColumn     = "column"
	UINodeRow        = "row"
	UINodeScroll     = "scroll"
	UINodeText       = "text"
	UINodeButton     = "button"
	UINodeTextInput  = "text_input"
	UINodeImage      = "image"
	UINodeVideo      = "video"
	UINodeSplit      = "split"
	UINodeList       = "list"
	UINodeProgress   = "progress"
	UINodeEmpty      = "empty"
	UINodeSelect     = "select"
	UINodeToggle     = "toggle"
	UINodeTabs       = "tabs"
	UINodeFilePicker = "file_picker"
	UINodeDirPicker  = "dir_picker"
	UINodeDraggable  = "draggable"
	UINodeCanvas     = "canvas"
	UINodeStack      = "stack"
	UINodeSlider     = "slider"
	UINodeDialog     = "dialog"
	UINodeIcon       = "icon"
	UINodeWebView    = "webview"
)

const (
	UIEventClick       = "click"
	UIEventDoubleClick = "double_click"
	UIEventChange      = "change"
	UIEventSubmit      = "submit"
	UIEventSelect      = "select"
	UIEventToggle      = "toggle"
	UIEventResize      = "resize"
	UIEventDragEnd     = "drag_end"
	UIEventDrop        = "drop"
	UIEventFileDrop    = "file_drop"
	UIEventStroke      = "stroke"
	UIEventView        = "viewport"
	UIEventScroll      = "scroll"
	UIEventZoom        = "zoom"
	UIEventShortcut    = "shortcut"
	UIEventMedia       = "media"
	UIEventClose       = "close"
)

var ErrUITree = errors.New("invalid plugin live UI tree")

var uiNodeIDPattern = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

type UIViewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type UIOpenParams struct {
	Tool     ToolID            `json:"tool"`
	Viewport UIViewport        `json:"viewport"`
	Lang     string            `json:"lang,omitempty"`
	Theme    string            `json:"theme,omitempty"` // "light" or "dark"
	Settings map[string]string `json:"settings,omitempty"`
}

// SharedTools returns a SharedToolsProvider backed by p.Settings and
// $MTOOLS_SHARED_TOOLS_DIR.
func (p UIOpenParams) SharedTools() SharedToolsProvider {
	return NewSharedTools(p.Settings)
}

// SharedToolsDir returns the effective default shared tools directory.
func (p UIOpenParams) SharedToolsDir() string {
	return p.SharedTools().SharedToolsDir()
}

func (p UIOpenParams) Validate() error {
	if !localIDPattern.MatchString(string(p.Tool)) {
		return ErrProtocol
	}
	if p.Viewport.Width < 0 || p.Viewport.Height < 0 || p.Viewport.Width > 16384 || p.Viewport.Height > 16384 {
		return ErrProtocol
	}
	if p.Theme != "" && p.Theme != "light" && p.Theme != "dark" {
		return ErrProtocol
	}
	if !textOK(p.Lang, 32, false) || len(p.Settings) > 64 {
		return ErrProtocol
	}
	for k, v := range p.Settings {
		if !localIDPattern.MatchString(k) || !utf8.ValidString(v) || len(v) > MaxUITextBytes ||
			bytes.IndexByte([]byte(v), 0) >= 0 {
			return ErrProtocol
		}
	}
	raw, err := json.Marshal(p)
	if err != nil || len(raw)+128 > MaxMessageBytes {
		return ErrProtocol
	}
	return nil
}

type UIEvent struct {
	Rev   uint64 `json:"rev"`
	Node  string `json:"node"`
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
}

func (e UIEvent) Validate() error {
	if e.Node != "" && !uiNodeIDPattern.MatchString(e.Node) {
		return ErrProtocol
	}
	switch e.Kind {
	case UIEventClick, UIEventDoubleClick, UIEventChange, UIEventSubmit, UIEventSelect, UIEventToggle,
		UIEventResize, UIEventDragEnd, UIEventDrop, UIEventFileDrop, UIEventStroke, UIEventView, UIEventScroll, UIEventZoom,
		UIEventShortcut, UIEventMedia, UIEventClose:
	default:
		return ErrProtocol
	}
	if !utf8.ValidString(e.Value) || len(e.Value) > MaxUITextBytes || bytes.IndexByte([]byte(e.Value), 0) >= 0 {
		return ErrProtocol
	}
	return nil
}

type UICloseParams struct {
	Tool ToolID `json:"tool"`
}

func (p UICloseParams) Validate() error {
	if !localIDPattern.MatchString(string(p.Tool)) {
		return ErrProtocol
	}
	return nil
}

type UITree struct {
	Rev  uint64 `json:"rev"`
	Root UINode `json:"root"`
}

type UINode struct {
	ID       string                     `json:"id"`
	Kind     string                     `json:"kind"`
	Props    map[string]json.RawMessage `json:"props,omitempty"`
	Children []UINode                   `json:"children,omitempty"`
}

type UIScrollTarget struct {
	Y      float64 `json:"y"`
	Seq    uint64  `json:"seq"`
	Smooth bool    `json:"smooth,omitempty"`
}

type UIContainerProps struct {
	Gap           int             `json:"gap,omitempty"`
	Padding       int             `json:"padding,omitempty"`
	PaddingV      int             `json:"padding_v,omitempty"`
	PaddingH      int             `json:"padding_h,omitempty"`
	Width         int             `json:"width,omitempty"`
	Height        int             `json:"height,omitempty"`
	MinWidth      int             `json:"min_width,omitempty"`
	MinHeight     int             `json:"min_height,omitempty"`
	MaxWidth      int             `json:"max_width,omitempty"`
	MaxHeight     int             `json:"max_height,omitempty"`
	Wrap          bool            `json:"wrap,omitempty"`
	Grow          bool            `json:"grow,omitempty"`
	Fill          bool            `json:"fill,omitempty"`
	FillHeight    bool            `json:"fill_height,omitempty"`
	NoFillWidth   bool            `json:"no_fill_width,omitempty"`
	Absolute      bool            `json:"absolute,omitempty"`
	Left          *float64        `json:"left,omitempty"`
	Top           *float64        `json:"top,omitempty"`
	Right         *float64        `json:"right,omitempty"`
	Bottom        *float64        `json:"bottom,omitempty"`
	Justify       string          `json:"justify,omitempty"` // "", "start", "center", "end", "between"
	Align         string          `json:"align,omitempty"`   // "", "start", "center", "end", "stretch"
	Surface       string          `json:"surface,omitempty"` // "", "ground", "paper", "field_support", "accent", "danger", "success"
	Border        bool            `json:"border,omitempty"`
	BorderSize    int             `json:"border_size,omitempty"`
	BorderSides   [4]int          `json:"border_sides,omitempty"` // top, right, bottom, left
	BorderToken   string          `json:"border_token,omitempty"` // "", "ink", "quiet", "accent", "danger", "success"
	Shadow        [2]int          `json:"shadow,omitempty"`
	Circle        bool            `json:"circle,omitempty"`
	Radius        int             `json:"radius,omitempty"`
	ScrollBoth    bool            `json:"scroll_both,omitempty"`
	TrackScroll   bool            `json:"track_scroll,omitempty"`
	ScrollTarget  *UIScrollTarget `json:"scroll_target,omitempty"`
	DropTarget    bool             `json:"drop_target,omitempty"`
	DropHighlight bool             `json:"drop_highlight,omitempty"`
	FileDrop      *UIFileDropProps `json:"file_drop,omitempty"`
	Clickable     bool             `json:"clickable,omitempty"`
	Shortcuts     []string        `json:"shortcuts,omitempty"`
	Tooltip       string          `json:"tooltip,omitempty"`
}

type UITextProps struct {
	Text          string  `json:"text"`
	Variant       string  `json:"variant,omitempty"` // "", "title", "heading", "body", "muted", "accent", "danger", "success", "on_field"
	FontSize      int     `json:"font_size,omitempty"`
	FontWeight    int     `json:"font_weight,omitempty"`
	Align         string  `json:"align,omitempty"` // "", "left", "center", "right"
	SingleLine    bool    `json:"single_line,omitempty"`
	TabularNums   bool    `json:"tabular_nums,omitempty"`
	PaddingV      int     `json:"padding_v,omitempty"`
	PaddingH      int     `json:"padding_h,omitempty"`
	Tooltip       string  `json:"tooltip,omitempty"`
	Grow          bool    `json:"grow,omitempty"`
	BindVideoTime string  `json:"bind_video_time,omitempty"` // optional video node ID for 0-IPC live timecode
	BindDuration  float64 `json:"bind_duration,omitempty"`   // fallback duration in seconds for live timecode
}

const (
	// ShellActionReveal highlights the target file or folder in the OS file manager.
	ShellActionReveal = "reveal"
	// ShellActionOpen opens an authorized file (safe document/media) or folder.
	ShellActionOpen = "open"
	// ShellActionOpenFolder opens an authorized directory directly in the OS file manager.
	ShellActionOpenFolder = "open_folder"
)

// SafeShellPath normalizes and validates a filesystem path for UIButtonProps.ShellPath.
// It returns the cleaned absolute path and true only if the result satisfies all
// UITree button validation rules (non-empty, <= 1024 bytes, valid UTF-8 without
// control characters, absolute, and clean).
func SafeShellPath(path string) (string, bool) {
	if path == "" || !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", false
	}
	clean := filepath.Clean(path)
	if !textOK(clean, 1024, true) || !filepath.IsAbs(clean) || filepath.Clean(clean) != clean {
		return "", false
	}
	return clean, true
}

type UIButtonProps struct {
	Label       string             `json:"label"`
	Variant     string             `json:"variant,omitempty"` // "", "primary", "secondary", "danger", "ghost", "swatch", "success"
	Action      string             `json:"action,omitempty"`  // optional declared run action ID
	Icon        string             `json:"icon,omitempty"`    // optional registered icon name
	IconOnly    bool               `json:"icon_only,omitempty"`
	IconSize    int                `json:"icon_size,omitempty"`
	Width       int                `json:"width,omitempty"`
	Height      int                `json:"height,omitempty"`
	PaddingX    int                `json:"padding_x,omitempty"`
	PaddingY    int                `json:"padding_y,omitempty"`
	SwatchToken string             `json:"swatch_token,omitempty"` // "", "ink", "blue_ink", "danger", "accent", "paper"
	BorderToken string             `json:"border_token,omitempty"`
	BorderSize  int                `json:"border_size,omitempty"`
	Selected    bool               `json:"selected,omitempty"`
	FillWidth   bool               `json:"fill_width,omitempty"`
	FillHeight  bool               `json:"fill_height,omitempty"`
	Grow        bool               `json:"grow,omitempty"`
	Tooltip     string             `json:"tooltip,omitempty"`
	PickFile    *UIFilePickerProps `json:"pick_file,omitempty"`
	ShellAction    string             `json:"shell_action,omitempty"` // "", "reveal", "open", "open_folder"
	ShellPath      string             `json:"shell_path,omitempty"`
	HostAction     string             `json:"host_action,omitempty"`      // "", "open_app_settings", "run_app_setting_action"
	HostSettingKey string             `json:"host_setting_key,omitempty"` // e.g. "pdfium_wasm_path"
	DragPayload    string             `json:"drag_payload,omitempty"`
	DragImage   string             `json:"drag_image,omitempty"`
	DragW       int                `json:"drag_w,omitempty"`
	DragH       int                `json:"drag_h,omitempty"`
	Disabled    bool               `json:"disabled,omitempty"`
}

type UITextInputProps struct {
	Value       string `json:"value,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Width       int    `json:"width,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
	Grow        bool   `json:"grow,omitempty"`
	Multiline   bool   `json:"multiline,omitempty"`
	Lines       int    `json:"lines,omitempty"`
	MaxLines    int    `json:"max_lines,omitempty"`
	Password    bool   `json:"password,omitempty"`
}

type UIImageProps struct {
	Src       string `json:"src"`           // "asset:<relative-path>"
	Fit       string `json:"fit,omitempty"` // "", "contain", "cover"
	Alt       string `json:"alt,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	MaxWidth  int    `json:"max_width,omitempty"`
	MaxHeight int    `json:"max_height,omitempty"`
	Grow      bool   `json:"grow,omitempty"`
}

type UIVideoProps struct {
	Src        string   `json:"src"`                  // "file:<authorized-path>" or "asset:<name>"
	Fit        string   `json:"fit,omitempty"`        // "", "contain", "cover"
	Width      int      `json:"width,omitempty"`
	Height     int      `json:"height,omitempty"`
	MaxWidth   int      `json:"max_width,omitempty"`
	MaxHeight  int      `json:"max_height,omitempty"`
	Grow       bool     `json:"grow,omitempty"`
	Fill       bool     `json:"fill,omitempty"`
	Borderless bool     `json:"borderless,omitempty"`
	Playing    bool     `json:"playing,omitempty"`
	PlaySeq    uint64   `json:"play_seq,omitempty"`
	SeekSec    float64  `json:"seek_sec,omitempty"`
	SeekSeq    uint64   `json:"seek_seq,omitempty"`
	Rate       float64  `json:"rate,omitempty"`       // 0 (default 1.0) or 0.25..4.0
	Volume     *float64 `json:"volume,omitempty"`     // nil (default 1.0) or 0.0..1.0
	Muted      bool     `json:"muted,omitempty"`
	Loop       bool     `json:"loop,omitempty"`
	LoopStart  float64  `json:"loop_start,omitempty"`
	LoopEnd    float64  `json:"loop_end,omitempty"`
	ClampStart float64  `json:"clamp_start,omitempty"` // optional playback lower bound in seconds
	ClampEnd   float64  `json:"clamp_end,omitempty"`   // optional playback upper bound in seconds (active when ClampEnd > ClampStart)
	Poster     string   `json:"poster,omitempty"`      // optional "asset:<name>"
	Surface    string   `json:"surface,omitempty"`     // "", "stage", "ground", "paper"
}

// UIWebViewProps configures a strictly untrusted web media preview node.
type UIWebViewProps struct {
	Src        string `json:"src"`                  // strict "https://..." or loopback "http://127.0.0.1:<port>/<path>"
	Width      int    `json:"width,omitempty"`      // 0..4096
	Height     int    `json:"height,omitempty"`     // 0..4096
	Fill       bool   `json:"fill,omitempty"`
	Borderless bool   `json:"borderless,omitempty"`
	Surface    string `json:"surface,omitempty"` // "", "stage", "ground", "paper"
}

type UISplitProps struct {
	Axis               string  `json:"axis,omitempty"` // "", "h", "v"
	Size               float32 `json:"size,omitempty"`
	Min                float32 `json:"min,omitempty"`
	Max                float32 `json:"max,omitempty"`
	DefaultSize        float32 `json:"default_size,omitempty"`
	Collapsible        bool    `json:"collapsible,omitempty"`
	Collapsed          bool    `json:"collapsed,omitempty"`
	ResetOnDoubleClick bool    `json:"reset_on_double_click,omitempty"`
}

type UIListProps struct {
	Selected string `json:"selected,omitempty"`
	Height   int    `json:"height,omitempty"`
	Grow     bool   `json:"grow,omitempty"`
}

type UIProgressProps struct {
	Done  float64 `json:"done"`
	Total float64 `json:"total"`
	Label string  `json:"label,omitempty"`
}

type UIEmptyProps struct {
	Title       string             `json:"title"`
	Subtitle    string             `json:"subtitle,omitempty"`
	ActionLabel string             `json:"action_label,omitempty"`
	Icon        string             `json:"icon,omitempty"`
	IconSize    int                `json:"icon_size,omitempty"`
	Width       int                `json:"width,omitempty"`
	BorderWidth int                `json:"border_width,omitempty"`
	Shadow      [2]int             `json:"shadow,omitempty"`
	PickFile    *UIFilePickerProps `json:"pick_file,omitempty"`
	FileDrop    *UIFileDropProps   `json:"file_drop,omitempty"`
}

type UIFileDropProps struct {
	Extensions []string `json:"extensions,omitempty"`
	Multiple   bool     `json:"multiple,omitempty"`
	AllowDirs  bool     `json:"allow_dirs,omitempty"`
	Hint       string   `json:"hint,omitempty"`
	Disabled   bool     `json:"disabled,omitempty"`
}

type UISelectProps struct {
	Label    string          `json:"label,omitempty"`
	Value    string          `json:"value,omitempty"`
	Options  []SurfaceOption `json:"options"`
	Style    string          `json:"style,omitempty"` // "", "chips", "dropdown"
	Disabled bool            `json:"disabled,omitempty"`
}

type UIToggleProps struct {
	Label    string `json:"label"`
	Checked  bool   `json:"checked,omitempty"`
	Style    string `json:"style,omitempty"` // "", "chip"
	Disabled bool   `json:"disabled,omitempty"`
}

type UITabsProps struct {
	Active  string          `json:"active"`
	Tabs    []SurfaceOption `json:"tabs"`
	Compact bool            `json:"compact,omitempty"`
}

type UIFilePickerProps struct {
	Label      string   `json:"label"`
	Value      string   `json:"value,omitempty"`
	Mode       string   `json:"mode,omitempty"` // "", "open", "save"
	Extensions []string `json:"extensions,omitempty"`
	Multiple   bool     `json:"multiple,omitempty"`
	Disabled   bool     `json:"disabled,omitempty"`
}

type UIDirPickerProps struct {
	Label    string `json:"label"`
	Value    string `json:"value,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type UIDraggableProps struct {
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	BoundW        int     `json:"bound_w,omitempty"`
	BoundH        int     `json:"bound_h,omitempty"`
	Selected      bool    `json:"selected,omitempty"`
	Resizable     bool    `json:"resizable,omitempty"`
	Handles       string  `json:"handles,omitempty"` // "", "se", "all", "none"
	KeepAspect    bool    `json:"keep_aspect,omitempty"`
	AspectRatio   float64 `json:"aspect_ratio,omitempty"`
	ShowLockBadge bool    `json:"show_lock_badge,omitempty"`
	Disabled      bool    `json:"disabled,omitempty"`
}

type UISliderProps struct {
	Label       string  `json:"label,omitempty"`
	Min         float64 `json:"min"`
	Max         float64 `json:"max"`
	Step        float64 `json:"step,omitempty"`
	Value       float64 `json:"value"`
	Width       int     `json:"width,omitempty"`
	ValueScale  float64 `json:"value_scale,omitempty"`
	ValueSuffix string  `json:"value_suffix,omitempty"`
	Disabled    bool    `json:"disabled,omitempty"`
}

type UIDialogProps struct {
	Title       string `json:"title,omitempty"`
	Subtitle    string `json:"subtitle,omitempty"`
	Open        bool   `json:"open"`
	Blocking    bool   `json:"blocking,omitempty"`
	Width       int    `json:"width,omitempty"`
	MaxWidth    int    `json:"max_width,omitempty"`
	BorderWidth int    `json:"border_width,omitempty"`
	Shadow      [2]int `json:"shadow,omitempty"`
	Padding     int    `json:"padding,omitempty"`
}

type UIIconProps struct {
	Name string `json:"name"`
	Size int    `json:"size,omitempty"`
	Tone string `json:"tone,omitempty"` // "", "ink", "muted", "paper", "accent", "danger"
}

type UICanvasOp struct {
	Kind   string    `json:"kind"`            // "rect", "line", "stroke_path", "image", "text"
	Token  string    `json:"token,omitempty"` // "", "ink", "blue_ink", "muted", "paper", "ground", "accent", "field_support", "warning", "danger", "scrim"
	Color  string    `json:"color,omitempty"` // optional "#RRGGBB" or "#RRGGBBAA" artwork color (not for "image")
	X      float64   `json:"x,omitempty"`
	Y      float64   `json:"y,omitempty"`
	W      float64   `json:"w,omitempty"`
	H      float64   `json:"h,omitempty"`
	Width  float64   `json:"width,omitempty"`
	Points []float64 `json:"points,omitempty"`
	Src    string    `json:"src,omitempty"`
	Fit    string    `json:"fit,omitempty"` // for Kind=="image": "", "contain", "cover", "fill"
	Text   string    `json:"text,omitempty"`
}

type UICanvasProps struct {
	Width         int          `json:"width"`
	Height        int          `json:"height"`
	Src           string       `json:"src,omitempty"` // optional background "asset:<name>"
	Interactive   bool         `json:"interactive,omitempty"`
	BrushToken    string       `json:"brush_token,omitempty"` // "", "ink", "blue_ink", "danger", "accent", "paper"
	BrushColor    string       `json:"brush_color,omitempty"` // optional "#RRGGBB" or "#RRGGBBAA" live stroke/rubber-band color
	BrushWidth    float64      `json:"brush_width,omitempty"`
	DragMode      string       `json:"drag_mode,omitempty"` // "", "stroke", "rect", "ellipse", "line", "arrow"
	Eraser        bool         `json:"eraser,omitempty"`
	Surface       string       `json:"surface,omitempty"` // "", "paper", "ground"
	BorderWidth   int          `json:"border_width,omitempty"`
	BorderToken   string       `json:"border_token,omitempty"`
	Shadow        [2]int       `json:"shadow,omitempty"`
	DropTarget    bool         `json:"drop_target,omitempty"`
	DropHighlight bool         `json:"drop_highlight,omitempty"`
	Clickable     bool         `json:"clickable,omitempty"`
	BindVideo     string       `json:"bind_video,omitempty"`     // optional video node ID for 0-IPC live playhead & scrub
	BindDuration  float64      `json:"bind_duration,omitempty"`  // media duration in seconds for bound playhead
	BindPos       float64      `json:"bind_pos,omitempty"`       // fallback position in seconds
	BindMin       float64      `json:"bind_min,omitempty"`       // optional scrub/playhead lower bound in seconds
	BindMax       float64      `json:"bind_max,omitempty"`       // optional scrub/playhead upper bound in seconds (active when BindMax > BindMin)
	PlayheadWidth int          `json:"playhead_width,omitempty"` // optional live playhead shaft width (default 4 DIP)
	Ops           []UICanvasOp `json:"ops,omitempty"`
}

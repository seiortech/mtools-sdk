package pluginapi

import (
	"bytes"
	"math"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

type uiBindRef struct {
	source string
	target string
}

func (t UITree) Validate() error {
	if t.Rev == 0 {
		return ErrUITree
	}
	nodeKinds := make(map[string]string)
	var bindRefs []uiBindRef
	count := 0
	canvasOps := 0
	webViews := 0
	if err := validateUINode(t.Root, 1, &count, &canvasOps, &webViews, nodeKinds, &bindRefs); err != nil {
		return err
	}
	for _, ref := range bindRefs {
		if ref.target == ref.source {
			return ErrUITree
		}
		if kind, mounted := nodeKinds[ref.target]; mounted && kind != UINodeVideo {
			return ErrUITree
		}
	}
	return nil
}

func validateUINode(n UINode, depth int, count *int, canvasOps *int, webViews *int, nodeKinds map[string]string, bindRefs *[]uiBindRef) error {
	if depth > MaxUIDepth {
		return ErrUITree
	}
	*count++
	if *count > MaxUINodes {
		return ErrUITree
	}
	if !uiNodeIDPattern.MatchString(n.ID) {
		return ErrUITree
	}
	if _, exists := nodeKinds[n.ID]; exists {
		return ErrUITree
	}
	nodeKinds[n.ID] = n.Kind

	switch n.Kind {
	case UINodeColumn, UINodeRow, UINodeScroll, UINodeStack:
		p, err := DecodeProps[UIContainerProps](n)
		if err != nil || !validContainerProps(p) {
			return ErrUITree
		}
	case UINodeText:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UITextProps](n)
		if err != nil || !utf8.ValidString(p.Text) || len(p.Text) > MaxUITextBytes ||
			bytes.IndexByte([]byte(p.Text), 0) >= 0 ||
			p.FontSize < 0 || p.FontSize > 96 || p.FontWeight < 0 || p.FontWeight > 900 ||
			p.PaddingV < 0 || p.PaddingV > 128 || p.PaddingH < 0 || p.PaddingH > 128 ||
			!textOK(p.Tooltip, 256, false) ||
			(p.BindVideoTime != "" && !uiNodeIDPattern.MatchString(p.BindVideoTime)) ||
			!finite64(p.BindDuration) || p.BindDuration < 0 || p.BindDuration > 86400*7 {
			return ErrUITree
		}
		if p.BindVideoTime != "" {
			*bindRefs = append(*bindRefs, uiBindRef{source: n.ID, target: p.BindVideoTime})
		}
		switch p.Variant {
		case "", "title", "heading", "body", "muted", "accent", "warning", "danger", "success", "on_field":
		default:
			return ErrUITree
		}
		switch p.Align {
		case "", "left", "center", "right":
		default:
			return ErrUITree
		}
	case UINodeButton:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIButtonProps](n)
		if err != nil || !textOK(p.Label, 120, p.Icon == "" && p.Variant != "swatch") || !validButtonProps(p) {
			return ErrUITree
		}
	case UINodeTextInput:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UITextInputProps](n)
		if err != nil || !utf8.ValidString(p.Value) || len(p.Value) > MaxUITextBytes ||
			bytes.IndexByte([]byte(p.Value), 0) >= 0 || !textOK(p.Placeholder, 256, false) ||
			p.Width < 0 || p.Width > 4096 ||
			(p.Password && p.Multiline) ||
			p.Lines < 0 || p.Lines > 12 || p.MaxLines < 0 || p.MaxLines > 24 ||
			(p.MaxLines > 0 && p.Lines > 0 && p.MaxLines < p.Lines) {
			return ErrUITree
		}
	case UINodeImage:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIImageProps](n)
		if err != nil || !ValidUIAssetRef(p.Src) || !textOK(p.Alt, 256, false) ||
			p.Width < 0 || p.Width > 8192 || p.Height < 0 || p.Height > 8192 ||
			p.MaxWidth < 0 || p.MaxWidth > 8192 || p.MaxHeight < 0 || p.MaxHeight > 8192 {
			return ErrUITree
		}
		switch p.Fit {
		case "", "contain", "cover":
		default:
			return ErrUITree
		}
	case UINodeVideo:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIVideoProps](n)
		if err != nil || !ValidUIVideoSrc(p.Src) ||
			(p.Poster != "" && !ValidUIAssetRef(p.Poster)) ||
			p.Width < 0 || p.Width > 8192 || p.Height < 0 || p.Height > 8192 ||
			p.MaxWidth < 0 || p.MaxWidth > 8192 || p.MaxHeight < 0 || p.MaxHeight > 8192 ||
			!finite64(p.SeekSec) || p.SeekSec < 0 || p.SeekSec > 86400*7 ||
			!finite64(p.LoopStart) || p.LoopStart < 0 || p.LoopStart > 86400*7 ||
			!finite64(p.LoopEnd) || p.LoopEnd < 0 || p.LoopEnd > 86400*7 ||
			(p.LoopEnd > 0 && p.LoopEnd < p.LoopStart) ||
			!finite64(p.ClampStart) || p.ClampStart < 0 || p.ClampStart > 86400*7 ||
			!finite64(p.ClampEnd) || p.ClampEnd < 0 || p.ClampEnd > 86400*7 ||
			(p.ClampEnd > 0 && p.ClampEnd < p.ClampStart) ||
			!finite64(p.Rate) || (p.Rate != 0 && (p.Rate < 0.25 || p.Rate > 4.0)) {
			return ErrUITree
		}
		if p.Volume != nil && (!finite64(*p.Volume) || *p.Volume < 0 || *p.Volume > 1) {
			return ErrUITree
		}
		switch p.Fit {
		case "", "contain", "cover":
		default:
			return ErrUITree
		}
		switch p.Surface {
		case "", "stage", "ground", "paper":
		default:
			return ErrUITree
		}
	case UINodeWebView:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIWebViewProps](n)
		if err != nil || !ValidUIWebViewSrc(p.Src) ||
			p.Width < 0 || p.Width > 4096 || p.Height < 0 || p.Height > 4096 {
			return ErrUITree
		}
		switch p.Surface {
		case "", "stage", "ground", "paper":
		default:
			return ErrUITree
		}
		*webViews++
		if *webViews > MaxUIWebViews {
			return ErrUITree
		}
	case UINodeSplit:
		if len(n.Children) != 2 {
			return ErrUITree
		}
		p, err := DecodeProps[UISplitProps](n)
		if err != nil {
			return ErrUITree
		}
		switch p.Axis {
		case "", "h", "v":
		default:
			return ErrUITree
		}
		if !finiteNonNeg32(p.Size) || !finiteNonNeg32(p.Min) || !finiteNonNeg32(p.Max) || !finiteNonNeg32(p.DefaultSize) ||
			p.Size > 8192 || p.Min > 8192 || p.Max > 8192 || p.DefaultSize > 8192 || (p.Max > 0 && p.Min > p.Max) ||
			(p.DefaultSize > 0 && ((p.Min > 0 && p.DefaultSize < p.Min) || (p.Max > 0 && p.DefaultSize > p.Max))) ||
			(!p.Collapsed && p.Size > 0 && ((p.Min > 0 && p.Size < p.Min) || (p.Max > 0 && p.Size > p.Max))) {
			return ErrUITree
		}
	case UINodeList:
		p, err := DecodeProps[UIListProps](n)
		if err != nil || p.Height < 0 || p.Height > 8192 {
			return ErrUITree
		}
		if p.Selected != "" && !uiNodeIDPattern.MatchString(p.Selected) {
			return ErrUITree
		}
	case UINodeProgress:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIProgressProps](n)
		if err != nil || math.IsNaN(p.Done) || math.IsInf(p.Done, 0) ||
			math.IsNaN(p.Total) || math.IsInf(p.Total, 0) ||
			p.Done < 0 || p.Total < 0 || (p.Total > 0 && p.Done > p.Total) ||
			!textOK(p.Label, 256, false) {
			return ErrUITree
		}
	case UINodeEmpty:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIEmptyProps](n)
		if err != nil || !textOK(p.Title, 120, true) || !textOK(p.Subtitle, 512, false) ||
			!textOK(p.ActionLabel, 120, false) ||
			(p.Icon != "" && !localIDPattern.MatchString(p.Icon)) ||
			p.IconSize < 0 || p.IconSize > 256 || p.Width < 0 || p.Width > 4096 ||
			p.BorderWidth < 0 || p.BorderWidth > 16 ||
			p.Shadow[0] < 0 || p.Shadow[0] > 32 || p.Shadow[1] < 0 || p.Shadow[1] > 32 {
			return ErrUITree
		}
		if p.PickFile != nil && !validFilePickerProps(*p.PickFile) {
			return ErrUITree
		}
		if p.FileDrop != nil && !validFileDropProps(*p.FileDrop) {
			return ErrUITree
		}
	case UINodeSelect:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UISelectProps](n)
		if err != nil || !textOK(p.Label, 120, false) || !textOK(p.Value, 128, false) ||
			len(p.Options) == 0 || len(p.Options) > 128 {
			return ErrUITree
		}
		switch p.Style {
		case "", "chips", "dropdown":
		default:
			return ErrUITree
		}
		values := make(map[string]bool, len(p.Options))
		labels := make(map[string]bool, len(p.Options))
		for _, opt := range p.Options {
			if !textOK(opt.Value, 128, true) || !textOK(opt.Label, 120, true) || !textOK(opt.Meta, 120, false) ||
				values[opt.Value] || labels[opt.Label] {
				return ErrUITree
			}
			values[opt.Value] = true
			labels[opt.Label] = true
		}
	case UINodeToggle:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIToggleProps](n)
		if err != nil || !textOK(p.Label, 120, true) {
			return ErrUITree
		}
		switch p.Style {
		case "", "chip":
		default:
			return ErrUITree
		}
	case UINodeTabs:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UITabsProps](n)
		if err != nil || !textOK(p.Active, 128, false) || len(p.Tabs) == 0 || len(p.Tabs) > 32 {
			return ErrUITree
		}
		values := make(map[string]bool, len(p.Tabs))
		labels := make(map[string]bool, len(p.Tabs))
		for _, tab := range p.Tabs {
			if !textOK(tab.Value, 128, true) || !textOK(tab.Label, 120, true) || !textOK(tab.Meta, 120, false) ||
				values[tab.Value] || labels[tab.Label] {
				return ErrUITree
			}
			values[tab.Value] = true
			labels[tab.Label] = true
		}
	case UINodeFilePicker:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIFilePickerProps](n)
		if err != nil || !validFilePickerProps(p) {
			return ErrUITree
		}
	case UINodeDirPicker:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIDirPickerProps](n)
		if err != nil || !textOK(p.Label, 120, true) || !textOK(p.Value, 1024, false) {
			return ErrUITree
		}
	case UINodeDraggable:
		p, err := DecodeProps[UIDraggableProps](n)
		if err != nil || !finite64(p.X) || !finite64(p.Y) || p.X < -8192 || p.X > 8192 || p.Y < -8192 || p.Y > 8192 ||
			p.Width <= 0 || p.Width > 8192 || p.Height <= 0 || p.Height > 8192 ||
			p.BoundW < 0 || p.BoundW > 8192 || p.BoundH < 0 || p.BoundH > 8192 ||
			!finite64(p.AspectRatio) || p.AspectRatio < 0 || p.AspectRatio > 100 {
			return ErrUITree
		}
		switch p.Handles {
		case "", "se", "all", "none":
		default:
			return ErrUITree
		}
	case UINodeSlider:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UISliderProps](n)
		if err != nil || !textOK(p.Label, 120, false) || !textOK(p.ValueSuffix, 16, false) ||
			p.Width < 0 || p.Width > 4096 ||
			!finite64(p.Min) || !finite64(p.Max) || !finite64(p.Step) || !finite64(p.Value) || !finite64(p.ValueScale) ||
			p.Min < -1e9 || p.Min > 1e9 || p.Max < -1e9 || p.Max > 1e9 || p.Value < -1e9 || p.Value > 1e9 ||
			p.Max <= p.Min || p.Step < 0 || p.Step > 1e9 || p.ValueScale < 0 || p.ValueScale > 1e6 ||
			p.Value < p.Min || p.Value > p.Max {
			return ErrUITree
		}
	case UINodeDialog:
		p, err := DecodeProps[UIDialogProps](n)
		if err != nil || !textOK(p.Title, 120, false) || !textOK(p.Subtitle, 256, false) ||
			p.Width < 0 || p.Width > 4096 || p.MaxWidth < 0 || p.MaxWidth > 4096 ||
			(p.Width > 0 && p.MaxWidth > 0 && p.Width > p.MaxWidth) ||
			p.BorderWidth < 0 || p.BorderWidth > 16 || p.Padding < 0 || p.Padding > 128 ||
			p.Shadow[0] < 0 || p.Shadow[0] > 32 || p.Shadow[1] < 0 || p.Shadow[1] > 32 {
			return ErrUITree
		}
	case UINodeIcon:
		if len(n.Children) != 0 {
			return ErrUITree
		}
		p, err := DecodeProps[UIIconProps](n)
		if err != nil || !localIDPattern.MatchString(p.Name) || p.Size < 0 || p.Size > 256 {
			return ErrUITree
		}
		switch p.Tone {
		case "", "ink", "muted", "paper", "accent", "danger":
		default:
			return ErrUITree
		}
	case UINodeCanvas:
		p, err := DecodeProps[UICanvasProps](n)
		if err != nil || p.Width <= 0 || p.Width > 8192 || p.Height <= 0 || p.Height > 8192 ||
			!finite64(p.BrushWidth) || p.BrushWidth < 0 || p.BrushWidth > 128 ||
			!validCanvasHexColor(p.BrushColor) ||
			p.BorderWidth < 0 || p.BorderWidth > 16 ||
			p.Shadow[0] < 0 || p.Shadow[0] > 32 || p.Shadow[1] < 0 || p.Shadow[1] > 32 ||
			(p.BindVideo != "" && !uiNodeIDPattern.MatchString(p.BindVideo)) ||
			!finite64(p.BindDuration) || p.BindDuration < 0 || p.BindDuration > 86400*7 ||
			!finite64(p.BindPos) || p.BindPos < 0 || p.BindPos > 86400*7 ||
			!finite64(p.BindMin) || p.BindMin < 0 || p.BindMin > 86400*7 ||
			!finite64(p.BindMax) || p.BindMax < 0 || p.BindMax > 86400*7 ||
			(p.BindMax > 0 && p.BindMax < p.BindMin) ||
			p.PlayheadWidth < 0 || p.PlayheadWidth > 24 {
			return ErrUITree
		}
		switch p.DragMode {
		case "", "stroke", "rect", "ellipse", "line", "arrow":
		default:
			return ErrUITree
		}
		switch p.Surface {
		case "", "paper", "ground":
		default:
			return ErrUITree
		}
		if !validColorToken(p.BrushToken) || !validBorderToken(p.BorderToken) {
			return ErrUITree
		}
		if p.Src != "" && !ValidUIAssetRef(p.Src) {
			return ErrUITree
		}
		*canvasOps += len(p.Ops)
		if *canvasOps > MaxUICanvasOps {
			return ErrUITree
		}
		if p.BindVideo != "" {
			*bindRefs = append(*bindRefs, uiBindRef{source: n.ID, target: p.BindVideo})
		}
		for _, op := range p.Ops {
			if err := validateUICanvasOp(op); err != nil {
				return err
			}
		}
	default:
		return ErrUITree
	}

	for _, child := range n.Children {
		if err := validateUINode(child, depth+1, count, canvasOps, webViews, nodeKinds, bindRefs); err != nil {
			return err
		}
	}
	return nil
}

func validateUICanvasOp(op UICanvasOp) error {
	switch op.Token {
	case "", "ink", "blue_ink", "muted", "paper", "ground", "accent", "field_support", "warning", "danger", "scrim":
	default:
		return ErrUITree
	}
	if !validCanvasHexColor(op.Color) {
		return ErrUITree
	}
	if !finite64(op.X) || !finite64(op.Y) || !finite64(op.W) || !finite64(op.H) || !finite64(op.Width) ||
		op.X < -65536 || op.X > 65536 || op.Y < -65536 || op.Y > 65536 ||
		op.W < 0 || op.W > 65536 || op.H < 0 || op.H > 65536 || op.Width < 0 || op.Width > 256 {
		return ErrUITree
	}
	switch op.Kind {
	case "rect", "line":
		if len(op.Points) != 0 || op.Src != "" || op.Fit != "" || op.Text != "" {
			return ErrUITree
		}
	case "stroke_path":
		if op.X != 0 || op.Y != 0 || op.W != 0 || op.H != 0 || op.Src != "" || op.Fit != "" || op.Text != "" {
			return ErrUITree
		}
		if len(op.Points) < 4 || len(op.Points)%2 != 0 || len(op.Points) > 2048 {
			return ErrUITree
		}
		for _, pt := range op.Points {
			if !finite64(pt) || pt < -65536 || pt > 65536 {
				return ErrUITree
			}
		}
	case "image":
		if op.Token != "" || op.Color != "" || op.Width != 0 || len(op.Points) != 0 || op.Text != "" {
			return ErrUITree
		}
		if !ValidUIAssetRef(op.Src) {
			return ErrUITree
		}
		switch op.Fit {
		case "", "contain", "cover", "fill":
		default:
			return ErrUITree
		}
	case "text":
		if op.W != 0 || op.H != 0 || len(op.Points) != 0 || op.Src != "" || op.Fit != "" {
			return ErrUITree
		}
		if !textOK(op.Text, 256, true) {
			return ErrUITree
		}
	default:
		return ErrUITree
	}
	return nil
}

func validContainerProps(p UIContainerProps) bool {
	if p.Gap < 0 || p.Gap > 256 || p.Padding < 0 || p.Padding > 256 ||
		p.PaddingV < 0 || p.PaddingV > 256 || p.PaddingH < 0 || p.PaddingH > 256 ||
		p.Width < 0 || p.Width > 8192 || p.Height < 0 || p.Height > 8192 ||
		p.MinWidth < 0 || p.MinWidth > 8192 || p.MinHeight < 0 || p.MinHeight > 8192 ||
		p.MaxWidth < 0 || p.MaxWidth > 8192 || p.MaxHeight < 0 || p.MaxHeight > 8192 ||
		p.BorderSize < 0 || p.BorderSize > 16 || p.Radius < 0 || p.Radius > 999 ||
		p.Shadow[0] < 0 || p.Shadow[0] > 32 || p.Shadow[1] < 0 || p.Shadow[1] > 32 ||
		len(p.Shortcuts) > 16 || !textOK(p.Tooltip, 256, false) {
		return false
	}
	if p.MaxWidth > 0 && p.MinWidth > p.MaxWidth {
		return false
	}
	if p.MaxHeight > 0 && p.MinHeight > p.MaxHeight {
		return false
	}
	if p.Width > 0 && ((p.MinWidth > 0 && p.Width < p.MinWidth) || (p.MaxWidth > 0 && p.Width > p.MaxWidth)) {
		return false
	}
	if p.Height > 0 && ((p.MinHeight > 0 && p.Height < p.MinHeight) || (p.MaxHeight > 0 && p.Height > p.MaxHeight)) {
		return false
	}
	for _, s := range p.BorderSides {
		if s < 0 || s > 16 {
			return false
		}
	}
	for _, sc := range p.Shortcuts {
		if !textOK(sc, 32, true) {
			return false
		}
	}
	if !validCoordPtr(p.Left) || !validCoordPtr(p.Top) || !validCoordPtr(p.Right) || !validCoordPtr(p.Bottom) {
		return false
	}
	if p.ScrollTarget != nil && (!finite64(p.ScrollTarget.Y) || p.ScrollTarget.Y < 0 || p.ScrollTarget.Y > 1e6) {
		return false
	}
	switch p.Justify {
	case "", "start", "center", "end", "between":
	default:
		return false
	}
	switch p.Align {
	case "", "start", "center", "end", "stretch":
	default:
		return false
	}
	switch p.Surface {
	case "", "ground", "paper", "field_support", "accent", "danger", "success":
	default:
		return false
	}
	if p.FileDrop != nil && !validFileDropProps(*p.FileDrop) {
		return false
	}
	return validBorderToken(p.BorderToken)
}

func validButtonProps(p UIButtonProps) bool {
	if (p.Action != "" && !localIDPattern.MatchString(p.Action)) ||
		(p.Icon != "" && !localIDPattern.MatchString(p.Icon)) ||
		p.IconSize < 0 || p.IconSize > 64 ||
		p.Width < 0 || p.Width > 1024 || p.Height < 0 || p.Height > 1024 ||
		p.PaddingX < 0 || p.PaddingX > 128 || p.PaddingY < 0 || p.PaddingY > 128 ||
		p.BorderSize < 0 || p.BorderSize > 8 ||
		!textOK(p.Tooltip, 256, false) || !textOK(p.DragPayload, 256, false) ||
		p.DragW < 0 || p.DragW > 1024 || p.DragH < 0 || p.DragH > 1024 {
		return false
	}
	switch p.Variant {
	case "", "primary", "secondary", "danger", "ghost", "swatch", "success":
	default:
		return false
	}
	if !validColorToken(p.SwatchToken) || !validBorderToken(p.BorderToken) {
		return false
	}
	if p.PickFile != nil && !validFilePickerProps(*p.PickFile) {
		return false
	}
	actions := 0
	if p.Action != "" {
		actions++
	}
	if p.PickFile != nil {
		actions++
	}
	if p.ShellAction != "" {
		actions++
	}
	if p.HostAction != "" {
		actions++
	}
	if actions > 1 {
		return false
	}
	if (p.IconOnly || p.Variant == "swatch" || p.SwatchToken != "") &&
		strings.TrimSpace(p.Label) == "" && strings.TrimSpace(p.Tooltip) == "" {
		return false
	}
	switch p.ShellAction {
	case "":
		if p.ShellPath != "" {
			return false
		}
	case ShellActionReveal, ShellActionOpen, ShellActionOpenFolder:
		if !textOK(p.ShellPath, 1024, true) || !filepath.IsAbs(p.ShellPath) || filepath.Clean(p.ShellPath) != p.ShellPath {
			return false
		}
	default:
		return false
	}
	switch p.HostAction {
	case "":
		if p.HostSettingKey != "" {
			return false
		}
	case "open_app_settings":
		if p.HostSettingKey != "" {
			return false
		}
	case "run_app_setting_action":
		if !localIDPattern.MatchString(p.HostSettingKey) {
			return false
		}
	default:
		return false
	}
	if p.DragImage != "" && !ValidUIAssetRef(p.DragImage) {
		return false
	}
	return true
}

func validFilePickerProps(p UIFilePickerProps) bool {
	if !textOK(p.Label, 120, true) || !textOK(p.Value, 1024, false) || len(p.Extensions) > 32 {
		return false
	}
	switch p.Mode {
	case "", "open", "save":
	default:
		return false
	}
	for _, ext := range p.Extensions {
		if !localIDPattern.MatchString(ext) {
			return false
		}
	}
	return true
}

func validFileDropProps(p UIFileDropProps) bool {
	if len(p.Extensions) > 32 || !textOK(p.Hint, 120, false) {
		return false
	}
	for _, ext := range p.Extensions {
		if !localIDPattern.MatchString(ext) {
			return false
		}
	}
	return true
}

func validColorToken(tok string) bool {
	switch tok {
	case "", "ink", "blue_ink", "danger", "accent", "paper", "ground":
		return true
	default:
		return false
	}
}

func validCanvasHexColor(s string) bool {
	if s == "" {
		return true
	}
	if (len(s) != 7 && len(s) != 9) || s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func validBorderToken(tok string) bool {
	switch tok {
	case "", "ink", "quiet", "accent", "warning", "danger", "success":
		return true
	default:
		return false
	}
}

func validCoordPtr(v *float64) bool {
	if v == nil {
		return true
	}
	return finite64(*v) && *v >= -8192 && *v <= 8192
}

func finite64(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// ValidUIAssetRef validates an "asset:<name>" reference for live UI images.
func ValidUIAssetRef(src string) bool {
	name, ok := strings.CutPrefix(src, "asset:")
	if !ok || name == "" {
		return false
	}
	return ValidBundlePath(name)
}

// ValidLoopbackVideoURL validates a strict "http://127.0.0.1:<port>/<path>" URL for live UI video streaming.
func ValidLoopbackVideoURL(src string) bool {
	if !textOK(src, 512, true) || !strings.HasPrefix(src, "http://127.0.0.1:") {
		return false
	}
	if strings.ContainsRune(src, '\\') {
		return false
	}
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	if u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return false
	}
	portStr := u.Port()
	if portStr == "" {
		return false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	if len(u.Path) < 2 || !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "..") || path.Clean(u.Path) != u.Path {
		return false
	}
	return true
}

// ValidUIVideoSrc validates an "asset:<name>", "file:<path>", or loopback "http://127.0.0.1:<port>/..." reference for live UI video nodes.
func ValidUIVideoSrc(src string) bool {
	if ValidUIAssetRef(src) || ValidLoopbackVideoURL(src) {
		return true
	}
	p, ok := strings.CutPrefix(src, "file:")
	return ok && textOK(p, 1024, true) && filepath.IsAbs(p) && filepath.Clean(p) == p
}

// ValidUIWebViewSrc validates a strict "https://..." or loopback "http://127.0.0.1:<port>/<path>" URL for untrusted live UI webview nodes.
func ValidUIWebViewSrc(src string) bool {
	if !textOK(src, 1024, true) || strings.ContainsRune(src, '\\') {
		return false
	}
	if ValidLoopbackVideoURL(src) {
		return true
	}
	u, err := url.Parse(src)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

func finiteNonNeg32(v float32) bool {
	f := float64(v)
	return !math.IsNaN(f) && !math.IsInf(f, 0) && v >= 0
}

package pluginapi

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BinaryPickerOption describes one detected external binary installation shown
// in BuildBinaryPickerDialog.
type BinaryPickerOption struct {
	Label   string // Optional preformatted label; auto-built when empty
	Path    string // Full executable path (may exceed 128 bytes; shown unwrapped in detail box)
	Source  string // Human-readable origin label (e.g. "WinGet", "Scoop", "Homebrew", "PATH")
	Version string // Optional parsed version string (e.g. "7.1.1")
	Detail  string // Optional extra info line (e.g. "Companion ffprobe detected")
}

// BinaryPickerDialogProps configures the reusable Sage Garden Live UI modal
// for choosing among multiple detected external binaries.
type BinaryPickerDialogProps struct {
	DialogID    string // Default: "detect_binary_dialog"
	SelectID    string // Default: "detect_binary_select"
	CancelID    string // Default: "btn_detect_cancel"
	ApplyID     string // Default: "btn_detect_apply"
	Title       string // Default: "Select Binary"
	Subtitle    string // Optional dialog subtitle
	SelectLabel string // Default: "Detected Installations"
	PathLabel   string // Default: "Executable Path"
	CancelLabel string // Default: "Cancel"
	ApplyLabel  string // Default: "Use Selected"
	Open        bool
	SelectedIdx int
	Options     []BinaryPickerOption
}

const (
	maxBinaryPickerOptions = 128
	maxSelectLabelBytes    = 120
	maxDialogTitleBytes    = 120
	maxDialogSubBytes      = 256
)

// BuildBinaryPickerDialog returns a validated Sage Garden UINodeDialog
// (`Blocking: false`, Escape/backdrop dismissible) containing a dropdown selector
// using compact index values ("0".."N-1") and a read-only unwrapped detail box
// showing the full path, version, source, and detail of the selected binary.
func BuildBinaryPickerDialog(props BinaryPickerDialogProps) UINode {
	dialogID := sanitizePickerNodeID(props.DialogID, "detect_binary_dialog")
	selectID := sanitizePickerNodeID(props.SelectID, "detect_binary_select")
	cancelID := sanitizePickerNodeID(props.CancelID, "btn_detect_cancel")
	applyID := sanitizePickerNodeID(props.ApplyID, "btn_detect_apply")

	title := clampCleanText(props.Title, maxDialogTitleBytes, "Select Binary")
	subtitle := clampCleanText(props.Subtitle, maxDialogSubBytes, "")
	selectLabel := clampCleanText(props.SelectLabel, maxSelectLabelBytes, "Detected Installations")
	pathLabel := clampCleanText(props.PathLabel, maxSelectLabelBytes, "Executable Path")
	cancelLabel := clampCleanText(props.CancelLabel, maxSelectLabelBytes, "Cancel")
	applyLabel := clampCleanText(props.ApplyLabel, maxSelectLabelBytes, "Use Selected")

	opts := props.Options
	if len(opts) > maxBinaryPickerOptions {
		opts = opts[:maxBinaryPickerOptions]
	}

	selIdx := props.SelectedIdx
	if selIdx < 0 || selIdx >= len(opts) {
		selIdx = 0
	}

	children := make([]UINode, 0, 3)

	if len(opts) > 0 {
		surfaceOpts := make([]SurfaceOption, 0, len(opts))
		usedLabels := make(map[string]bool, len(opts))
		for i, opt := range opts {
			baseLabel := buildOptionLabel(opt, i)
			uniqueLabel := makeUniquePickerLabel(baseLabel, usedLabels)
			usedLabels[uniqueLabel] = true
			surfaceOpts = append(surfaceOpts, SurfaceOption{
				Label: uniqueLabel,
				Value: strconv.Itoa(i),
			})
		}

		children = append(children, UINode{
			ID:   selectID,
			Kind: UINodeSelect,
			Props: encodePickerProps(UISelectProps{
				Label:   selectLabel,
				Value:   strconv.Itoa(selIdx),
				Style:   "dropdown",
				Options: surfaceOpts,
			}),
		})

		sel := opts[selIdx]
		detailKids := make([]UINode, 0, 4)

		metaParts := make([]string, 0, 2)
		if ver := clampCleanText(sel.Version, 64, ""); ver != "" {
			metaParts = append(metaParts, "Version: "+ver)
		}
		if src := clampCleanText(sel.Source, 64, ""); src != "" {
			metaParts = append(metaParts, "Source: "+src)
		}
		if len(metaParts) > 0 {
			detailKids = append(detailKids, UINode{
				ID:   dialogID + "_meta",
				Kind: UINodeText,
				Props: encodePickerProps(UITextProps{
					Text:       strings.Join(metaParts, "  ·  "),
					Variant:    "muted",
					FontSize:   12,
					FontWeight: 600,
				}),
			})
		}

		detailKids = append(detailKids, UINode{
			ID:   dialogID + "_path_lbl",
			Kind: UINodeText,
			Props: encodePickerProps(UITextProps{
				Text:       pathLabel,
				Variant:    "muted",
				FontSize:   12,
				FontWeight: 600,
			}),
		})

		fullPath := clampCleanText(sel.Path, MaxUITextBytes, "(unknown path)")
		detailKids = append(detailKids, UINode{
			ID:   dialogID + "_path_val",
			Kind: UINodeText,
			Props: encodePickerProps(UITextProps{
				Text:     fullPath,
				Variant:  "body",
				FontSize: 13,
			}),
		})

		if detail := clampCleanText(sel.Detail, 512, ""); detail != "" {
			detailKids = append(detailKids, UINode{
				ID:   dialogID + "_detail",
				Kind: UINodeText,
				Props: encodePickerProps(UITextProps{
					Text:     detail,
					Variant:  "muted",
					FontSize: 12,
				}),
			})
		}

		children = append(children, UINode{
			ID:   dialogID + "_info",
			Kind: UINodeColumn,
			Props: encodePickerProps(UIContainerProps{
				Surface:     "ground",
				BorderSize:  1,
				BorderToken: "quiet",
				Padding:     10,
				Gap:         4,
			}),
			Children: detailKids,
		})
	} else {
		children = append(children, UINode{
			ID:   dialogID + "_empty",
			Kind: UINodeText,
			Props: encodePickerProps(UITextProps{
				Text:     "No installations available to select.",
				Variant:  "muted",
				FontSize: 13,
			}),
		})
	}

	children = append(children, UINode{
		ID:   dialogID + "_actions",
		Kind: UINodeRow,
		Props: encodePickerProps(UIContainerProps{
			Justify: "end",
			Align:   "center",
			Gap:     8,
		}),
		Children: []UINode{
			{
				ID:   cancelID,
				Kind: UINodeButton,
				Props: encodePickerProps(UIButtonProps{
					Label:   cancelLabel,
					Variant: "secondary",
				}),
			},
			{
				ID:   applyID,
				Kind: UINodeButton,
				Props: encodePickerProps(UIButtonProps{
					Label:    applyLabel,
					Variant:  "primary",
					Disabled: len(opts) == 0,
				}),
			},
		},
	})

	return UINode{
		ID:   dialogID,
		Kind: UINodeDialog,
		Props: encodePickerProps(UIDialogProps{
			Title:       title,
			Subtitle:    subtitle,
			Open:        props.Open,
			Blocking:    false,
			Width:       520,
			MaxWidth:    560,
			BorderWidth: 4,
			Shadow:      [2]int{8, 8},
			Padding:     24,
		}),
		Children: children,
	}
}

func buildOptionLabel(opt BinaryPickerOption, idx int) string {
	if lbl := stripControlText(opt.Label); lbl != "" {
		return truncateUTF8Bytes(lbl, maxSelectLabelBytes)
	}
	parts := make([]string, 0, 3)
	if ver := stripControlText(opt.Version); ver != "" {
		parts = append(parts, ver)
	}
	if src := stripControlText(opt.Source); src != "" {
		parts = append(parts, src)
	}
	if p := stripControlText(opt.Path); p != "" {
		parts = append(parts, compactPathTail(p))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("Installation %d", idx+1)
	}
	return truncateUTF8Bytes(strings.Join(parts, " — "), maxSelectLabelBytes)
}

func compactPathTail(p string) string {
	norm := strings.ReplaceAll(p, `\`, `/`)
	segs := strings.Split(norm, "/")
	nonEmpty := make([]string, 0, len(segs))
	for _, s := range segs {
		if s != "" {
			nonEmpty = append(nonEmpty, s)
		}
	}
	if len(nonEmpty) <= 2 {
		return p
	}
	return ".../" + nonEmpty[len(nonEmpty)-2] + "/" + nonEmpty[len(nonEmpty)-1]
}

func makeUniquePickerLabel(base string, used map[string]bool) string {
	if base == "" {
		base = "Option"
	}
	cand := truncateUTF8Bytes(base, maxSelectLabelBytes)
	if !used[cand] {
		return cand
	}
	for n := 2; n < 10000; n++ {
		suffix := fmt.Sprintf(" (%d)", n)
		prefix := truncateUTF8Bytes(base, maxSelectLabelBytes-len(suffix))
		cand = prefix + suffix
		if !used[cand] {
			return cand
		}
	}
	return cand
}

func sanitizePickerNodeID(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s != "" && uiNodeIDPattern.MatchString(s) && len(s) <= 48 {
		return s
	}
	return fallback
}

func stripControlText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == 0 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

func clampCleanText(raw string, maxBytes int, fallback string) string {
	clean := stripControlText(raw)
	if clean == "" {
		return fallback
	}
	return truncateUTF8Bytes(clean, maxBytes)
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		// Cut cleanly on a UTF-8 rune boundary without ellipsis.
		n := 0
		for i := range s {
			if i > maxBytes {
				break
			}
			n = i
		}
		return s[:n]
	}
	limit := maxBytes - 3
	cut := 0
	for i, r := range s {
		rl := utf8.RuneLen(r)
		if i+rl > limit {
			break
		}
		cut = i + rl
	}
	return strings.TrimRight(s[:cut], " ") + "..."
}

func encodePickerProps(v any) map[string]json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

package pluginapi

import (
	"fmt"
	"strconv"
	"strings"
)

// UIHistoryItem represents one entry displayed inside BuildHistorySection.
type UIHistoryItem struct {
	ID         string
	Title      string
	Subtitle   string
	Timestamp  string
	RevealPath string // Validated via SafeShellPath; Show button is emitted only when valid
	CanDelete  bool
}

// UIHistorySectionProps configures the reusable Sage Garden Live UI history section.
type UIHistorySectionProps struct {
	IDPrefix    string // Default "hist" -> generates <p>_clear, <p>_reveal_<safeID>, <p>_del_<safeID>
	Title       string // Default "History"
	EmptyTitle  string // Default "No History Yet"
	EmptyBody   string // Default "Completed tasks will appear here."
	ShowLabel   string // Default "Show"
	ClearLabel  string // Default "Clear All"
	DeleteLabel string // Default "×"
	Items       []UIHistoryItem
}

const (
	maxHistoryDisplayItems = 50
	maxHistoryPrefixBytes  = 16
	maxHistoryItemIDBytes  = 32
	maxHistoryTitleBytes   = 120
	maxHistorySubBytes     = 256
	maxHistoryTimeBytes    = 64
)

// BuildHistorySection builds a validated Sage Garden UINode tree for displaying
// execution history inside a Live UI workspace. Every node ID is sanitized and
// deduplicated, every text field is UTF-8 truncated and control-char stripped,
// and every RevealPath is checked via SafeShellPath so the returned tree always
// satisfies UITree.Validate().
func BuildHistorySection(props UIHistorySectionProps) UINode {
	prefix := sanitizeHistoryPrefix(props.IDPrefix, "hist")
	title := clampCleanText(props.Title, maxHistoryTitleBytes, "History")
	emptyTitle := clampCleanText(props.EmptyTitle, maxHistoryTitleBytes, "No History Yet")
	emptyBody := clampCleanText(props.EmptyBody, 512, "Completed tasks will appear here.")
	showLabel := clampCleanText(props.ShowLabel, maxHistoryTitleBytes, "Show")
	clearLabel := clampCleanText(props.ClearLabel, maxHistoryTitleBytes, "Clear All")
	deleteLabel := clampCleanText(props.DeleteLabel, maxHistoryTitleBytes, "×")

	total := len(props.Items)
	headerTitle := clampCleanText(fmt.Sprintf("%s (%d)", title, total), maxHistoryTitleBytes, title)

	hdrChildren := []UINode{
		{
			ID:   prefix + "_title",
			Kind: UINodeText,
			Props: encodePickerProps(UITextProps{
				Text:       headerTitle,
				FontSize:   13,
				FontWeight: 700,
				SingleLine: true,
				Grow:       true,
			}),
		},
	}
	if total > 0 {
		hdrChildren = append(hdrChildren, UINode{
			ID:   prefix + "_clear",
			Kind: UINodeButton,
			Props: encodePickerProps(UIButtonProps{
				Label:    clearLabel,
				Variant:  "secondary",
				Height:   28,
				PaddingX: 8,
				PaddingY: 4,
			}),
		})
	}

	sectionChildren := []UINode{
		{
			ID:   prefix + "_hdr",
			Kind: UINodeRow,
			Props: encodePickerProps(UIContainerProps{
				Justify: "between",
				Align:   "center",
				Gap:     8,
			}),
			Children: hdrChildren,
		},
	}

	if total == 0 {
		sectionChildren = append(sectionChildren, UINode{
			ID:   prefix + "_empty",
			Kind: UINodeEmpty,
			Props: encodePickerProps(UIEmptyProps{
				Title:       emptyTitle,
				Subtitle:    emptyBody,
				BorderWidth: 1,
			}),
		})
	} else {
		shown := props.Items
		if len(shown) > maxHistoryDisplayItems {
			shown = shown[:maxHistoryDisplayItems]
		}

		cards := make([]UINode, 0, len(shown)+1)
		usedIDs := make(map[string]bool, len(shown))
		for i, item := range shown {
			safeID := makeUniqueHistoryItemID(item.ID, i, usedIDs)
			usedIDs[safeID] = true
			cards = append(cards, buildHistoryCard(prefix, safeID, item, showLabel, deleteLabel))
		}

		if total > len(shown) {
			cards = append(cards, UINode{
				ID:   prefix + "_more",
				Kind: UINodeText,
				Props: encodePickerProps(UITextProps{
					Text:     fmt.Sprintf("Showing latest %d of %d items", len(shown), total),
					Variant:  "muted",
					FontSize: 12,
				}),
			})
		}

		sectionChildren = append(sectionChildren, UINode{
			ID:   prefix + "_list",
			Kind: UINodeColumn,
			Props: encodePickerProps(UIContainerProps{
				Gap: 8,
			}),
			Children: cards,
		})
	}

	return UINode{
		ID:   prefix,
		Kind: UINodeColumn,
		Props: encodePickerProps(UIContainerProps{
			Gap: 8,
		}),
		Children: sectionChildren,
	}
}

func buildHistoryCard(prefix, safeID string, item UIHistoryItem, showLabel, deleteLabel string) UINode {
	rawTitle := stripControlText(item.Title)
	cardTitle := clampCleanText(rawTitle, maxHistoryTitleBytes, "Completed task")
	titleTooltip := ""
	if rawTitle != "" && rawTitle != cardTitle {
		titleTooltip = truncateUTF8Bytes(rawTitle, 256)
	}

	cardChildren := make([]UINode, 0, 3)
	cardChildren = append(cardChildren, UINode{
		ID:   prefix + "_t_" + safeID,
		Kind: UINodeText,
		Props: encodePickerProps(UITextProps{
			Text:       cardTitle,
			FontSize:   13,
			FontWeight: 600,
			SingleLine: true,
			Tooltip:    titleTooltip,
		}),
	})

	rawSub := stripControlText(item.Subtitle)
	if sub := clampCleanText(rawSub, maxHistorySubBytes, ""); sub != "" {
		subTooltip := ""
		if rawSub != "" && rawSub != sub {
			subTooltip = truncateUTF8Bytes(rawSub, 256)
		}
		cardChildren = append(cardChildren, UINode{
			ID:   prefix + "_s_" + safeID,
			Kind: UINodeText,
			Props: encodePickerProps(UITextProps{
				Text:       sub,
				Variant:    "muted",
				FontSize:   12,
				SingleLine: true,
				Tooltip:    subTooltip,
			}),
		})
	}

	ts := clampCleanText(item.Timestamp, maxHistoryTimeBytes, "")
	actBtns := make([]UINode, 0, 2)
	if safePath, ok := SafeShellPath(item.RevealPath); ok {
		actBtns = append(actBtns, UINode{
			ID:   prefix + "_reveal_" + safeID,
			Kind: UINodeButton,
			Props: encodePickerProps(UIButtonProps{
				Label:       showLabel,
				Variant:     "secondary",
				Height:      28,
				PaddingX:    8,
				PaddingY:    3,
				ShellAction: ShellActionReveal,
				ShellPath:   safePath,
			}),
		})
	}
	if item.CanDelete {
		actBtns = append(actBtns, UINode{
			ID:   prefix + "_del_" + safeID,
			Kind: UINodeButton,
			Props: encodePickerProps(UIButtonProps{
				Label:    deleteLabel,
				Variant:  "ghost",
				Height:   28,
				PaddingX: 8,
				PaddingY: 3,
				Tooltip:  "Remove",
			}),
		})
	}

	if ts != "" || len(actBtns) > 0 {
		botKids := make([]UINode, 0, 2)
		if ts != "" {
			botKids = append(botKids, UINode{
				ID:   prefix + "_ts_" + safeID,
				Kind: UINodeText,
				Props: encodePickerProps(UITextProps{
					Text:        ts,
					Variant:     "muted",
					FontSize:    11,
					SingleLine:  true,
					TabularNums: true,
					Grow:        true,
				}),
			})
		}
		if len(actBtns) > 0 {
			botKids = append(botKids, UINode{
				ID:   prefix + "_acts_" + safeID,
				Kind: UINodeRow,
				Props: encodePickerProps(UIContainerProps{
					Gap:         6,
					Align:       "center",
					NoFillWidth: true,
				}),
				Children: actBtns,
			})
		}
		justify := "between"
		if ts == "" {
			justify = "end"
		}
		cardChildren = append(cardChildren, UINode{
			ID:   prefix + "_bot_" + safeID,
			Kind: UINodeRow,
			Props: encodePickerProps(UIContainerProps{
				Justify: justify,
				Align:   "center",
				Gap:     8,
			}),
			Children: botKids,
		})
	}

	return UINode{
		ID:   prefix + "_card_" + safeID,
		Kind: UINodeColumn,
		Props: encodePickerProps(UIContainerProps{
			Surface:     "ground",
			BorderSize:  1,
			BorderToken: "quiet",
			Padding:     10,
			Gap:         4,
		}),
		Children: cardChildren,
	}
}

func sanitizeHistoryPrefix(raw, fallback string) string {
	clean := sanitizeIDSegment(raw, maxHistoryPrefixBytes)
	if clean == "" {
		return fallback
	}
	return clean
}

func makeUniqueHistoryItemID(raw string, idx int, used map[string]bool) string {
	base := sanitizeIDSegment(raw, maxHistoryItemIDBytes)
	if base == "" {
		base = fmt.Sprintf("item_%d", idx)
	}
	if !used[base] {
		return base
	}
	for n := 2; n < 10000; n++ {
		suffix := "_" + strconv.Itoa(n)
		limit := maxHistoryItemIDBytes - len(suffix)
		if limit < 1 {
			limit = 1
		}
		cand := base
		if len(cand) > limit {
			cand = cand[:limit]
		}
		cand += suffix
		if !used[cand] {
			return cand
		}
	}
	return fmt.Sprintf("item_%d", idx)
}

func sanitizeIDSegment(raw string, maxBytes int) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || maxBytes <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(min(len(raw), maxBytes))
	for i := 0; i < len(raw) && b.Len() < maxBytes; i++ {
		ch := raw[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' || ch == '.' {
			b.WriteByte(ch)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" || !uiNodeIDPattern.MatchString(out) {
		return ""
	}
	return out
}

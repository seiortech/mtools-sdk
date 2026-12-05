package pluginapi

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	IconFile     = "icon.svg"
	MaxIconBytes = 64 << 10
)

var ErrIcon = errors.New("invalid plugin icon")

// ValidateIconSVG validates raw bytes for an optional plugin icon.svg payload.
// It checks size, UTF-8 validity, absence of NUL bytes, and basic SVG structure.
func ValidateIconSVG(data []byte) error {
	if len(data) == 0 || len(data) > MaxIconBytes {
		return fmt.Errorf("%w: icon size must be 1..%d bytes", ErrIcon, MaxIconBytes)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return fmt.Errorf("%w: icon must be valid UTF-8 without NUL bytes", ErrIcon)
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	lower := strings.ToLower(trimmed)
	if !strings.Contains(lower, "<svg") || !strings.Contains(lower, "</svg>") {
		return fmt.Errorf("%w: icon must be an SVG document", ErrIcon)
	}
	if strings.Contains(lower, "<script") || strings.Contains(lower, "javascript:") || strings.Contains(lower, "<foreignobject") {
		return fmt.Errorf("%w: active or embedded foreign content is disallowed in icon.svg", ErrIcon)
	}
	return nil
}

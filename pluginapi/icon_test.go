package pluginapi

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestValidateIconSVG(t *testing.T) {
	validSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256"><circle cx="128" cy="128" r="64"/></svg>`)
	if err := ValidateIconSVG(validSVG); err != nil {
		t.Fatalf("expected valid SVG to pass, got: %v", err)
	}

	bomSVG := append([]byte("\uFEFF  \n"), validSVG...)
	if err := ValidateIconSVG(bomSVG); err != nil {
		t.Fatalf("expected BOM-prefixed SVG to pass, got: %v", err)
	}

	cases := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "oversized", data: bytes.Repeat([]byte("a"), MaxIconBytes+1)},
		{name: "invalid utf8", data: []byte{0xff, 0xfe, '<', 's', 'v', 'g', '>'}},
		{name: "nul byte", data: []byte("<svg>\x00</svg>")},
		{name: "non-svg xml", data: []byte("<xml><rect/></xml>")},
		{name: "missing close tag", data: []byte("<svg><rect/></g>")},
		{name: "script tag", data: []byte(`<svg><script>alert(1)</script></svg>`)},
		{name: "javascript uri", data: []byte(`<svg><a href="javascript:alert(1)"></a></svg>`)},
		{name: "foreignObject", data: []byte(`<svg><foreignObject><div>hi</div></foreignObject></svg>`)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateIconSVG(tc.data)
			if !errors.Is(err, ErrIcon) {
				t.Fatalf("expected ErrIcon for %s, got: %v", tc.name, err)
			}
		})
	}

	// Exact MaxIconBytes boundary should succeed when valid SVG.
	pad := strings.Repeat(" ", MaxIconBytes-len(validSVG))
	exact := append([]byte(pad), validSVG...)
	if err := ValidateIconSVG(exact); err != nil {
		t.Fatalf("expected exact MaxIconBytes SVG to pass, got: %v", err)
	}
}

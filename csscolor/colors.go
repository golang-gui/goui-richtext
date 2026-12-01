// Package csscolor handles document-independent sRGB parsing and formatting.
package csscolor

import (
	"fmt"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

var cssNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+|[0-9]*\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// ParseColor accepts named sRGB colors, hex RGB/RGBA and numeric RGB functions.
// Other CSS color spaces and context-dependent keywords remain unsupported.
func ParseColor(text string) (color.NRGBA, bool) {
	s := strings.ToLower(strings.TrimSpace(text))
	if s == "transparent" {
		return color.NRGBA{}, true
	}
	if c, ok := colornames.Map[s]; ok {
		return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}, true
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if len(h) == 3 || len(h) == 4 {
			var b strings.Builder
			for _, r := range h {
				b.WriteRune(r)
				b.WriteRune(r)
			}
			h = b.String()
		}
		if len(h) != 6 && len(h) != 8 {
			return color.NRGBA{}, false
		}
		for _, r := range h {
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
				return color.NRGBA{}, false
			}
		}
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return color.NRGBA{}, false
		}
		if len(h) == 6 {
			n = n<<8 | 255
		}
		return color.NRGBA{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}, true
	}
	i := strings.IndexByte(s, '(')
	if i < 0 || (s[:i] != "rgb" && s[:i] != "rgba") || !strings.HasSuffix(s, ")") {
		return color.NRGBA{}, false
	}
	body := s[i+1 : len(s)-1]
	var parts []string
	if strings.Contains(body, ",") {
		if strings.Contains(body, "/") {
			return color.NRGBA{}, false
		}
		parts = strings.Split(body, ",")
	} else {
		x := strings.Split(body, "/")
		if len(x) > 2 {
			return color.NRGBA{}, false
		}
		parts = strings.Fields(x[0])
		if len(parts) != 3 {
			return color.NRGBA{}, false
		}
		if len(x) == 2 {
			parts = append(parts, strings.TrimSpace(x[1]))
		}
	}
	if len(parts) != 3 && len(parts) != 4 {
		return color.NRGBA{}, false
	}
	values := [4]uint8{0, 0, 0, 255}
	percent := -1
	for j, part := range parts {
		part = strings.TrimSpace(part)
		pct := strings.HasSuffix(part, "%")
		if j < 3 && strings.Contains(body, ",") {
			v := 0
			if pct {
				v = 1
			}
			if percent >= 0 && percent != v {
				return color.NRGBA{}, false
			}
			percent = v
		}
		number := strings.TrimSuffix(part, "%")
		if !cssNumber.MatchString(number) {
			return color.NRGBA{}, false
		}
		x, err := strconv.ParseFloat(number, 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return color.NRGBA{}, false
		}
		if pct {
			x = x * 255 / 100
		} else if j == 3 {
			x *= 255
		}
		values[j] = uint8(math.Round(min(255, max(0, x))))
	}
	return color.NRGBA{R: values[0], G: values[1], B: values[2], A: values[3]}, true
}

// ColorText emits a lossless sRGB CSS value.
func ColorText(c color.NRGBA) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c.R, c.G, c.B, c.A)
}

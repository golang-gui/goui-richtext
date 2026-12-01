package htmlconv

import (
	"image/color"
	"strings"

	"github.com/golang-gui/goui-richtext/csscolor"
	"github.com/golang-gui/goui-richtext/document"
)

// font's legacy color attribute does not use CSS color syntax. Accept the
// common named and #RGB/#RRGGBB forms whose HTML and CSS meanings agree;
// leave other legacy spellings as source rather than guessing their color.
func fontColor(text string) (color.NRGBA, bool) {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "#") {
		if len(s) != 4 && len(s) != 7 {
			return color.NRGBA{}, false
		}
	} else {
		if s == "" {
			return color.NRGBA{}, false
		}
		for _, r := range s {
			if (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
				return color.NRGBA{}, false
			}
		}
	}
	c, ok := csscolor.ParseColor(s)
	return c, ok && c.A == 255
}

func colorStyle(sp document.Span) string {
	var parts []string
	if sp.Foreground.Set {
		parts = append(parts, "color: "+csscolor.ColorText(sp.Foreground.Value))
	}
	if sp.Background.Set {
		parts = append(parts, "background-color: "+csscolor.ColorText(sp.Background.Value))
	}
	return strings.Join(parts, "; ")
}

// ColorOpen emits only the two document color properties, never arbitrary CSS.
func ColorOpen(sp document.Span) string { return "<span" + attribute("style", colorStyle(sp)) + ">" }

func applyColorStyle(css string, sp *document.Span) bool {
	seen := false
	for _, decl := range strings.Split(css, ";") {
		if strings.TrimSpace(decl) == "" {
			continue
		}
		key, value, ok := strings.Cut(decl, ":")
		if !ok {
			return false
		}
		c, ok := csscolor.ParseColor(value)
		if !ok {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "color":
			sp.Foreground = document.Color(c)
		case "background-color":
			sp.Background = document.Color(c)
		default:
			return false
		}
		seen = true
	}
	return seen
}

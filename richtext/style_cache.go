package richtext

import (
	"image/color"

	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
)

// Colors are compared by value rather than by their potentially non-comparable
// implementations. A missing color remains distinct from transparent black.
type textStyleColor struct {
	r, g, b, a uint32
	present    bool
}

func textColorValue(c color.Color) textStyleColor {
	if c == nil {
		return textStyleColor{}
	}
	r, g, b, a := c.RGBA()
	return textStyleColor{r: r, g: g, b: b, a: a, present: true}
}

// These are the style values embedded in native text layouts and their
// placeholders. Paint-only colors are deliberately resolved on each paint.
type textAppearance struct {
	font                                        typography.FontInfo
	text, quote, code, inlineCode, link, marker textStyleColor
	headings                                    [6]textStyleColor
}

func (d *Editor) resolveTextAppearance() textAppearance {
	base := d.baseFormat()
	result := textAppearance{font: base.Font, text: textColorValue(base.TextColor), link: textColorValue(d.linkColor())}
	foreground := func(name, part string, fallback color.Color) textStyleColor {
		if c, ok := gui.ResolveWidgetStyle(d, name, part, style.Normal).ForegroundColor(); ok {
			return textColorValue(c)
		}
		return textColorValue(fallback)
	}
	result.quote = foreground(StyleQuote, style.PartDefault, base.TextColor)
	result.code = foreground(StyleCodeBlock, style.PartDefault, base.TextColor)
	result.inlineCode = foreground(StyleInlineCode, style.PartDefault, nil)
	marker, ok := gui.ResolveWidgetStyle(d, styleEditor, style.PartDefault, style.Normal).ForegroundColor()
	if !ok || marker == nil {
		marker = base.TextColor
	}
	result.marker = textColorValue(marker)
	for i := range result.headings {
		result.headings[i] = foreground(StyleHeading, "h"+itoa(i+1), base.TextColor)
	}
	return result
}

package richtext

import (
	"image/color"
	"runtime"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-sourceview/language"
	"github.com/golang-gui/goui-sourceview/scheme"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
	"github.com/golang-gui/goui/theme/basic"
	"github.com/golang-gui/goui/theme/modern"
)

const styleEditor = "markdoc-editor"
const StyleQuote = "markdoc-quote"
const StyleCodeBlock = "markdoc-code"
const StyleRule = "markdoc-rule"
const StyleLink = "markdoc-link"
const StyleInlineCode = "markdoc-inline-code"
const StyleImageSelection = "markdoc-image-selection"
const StyleImageRetry = "markdoc-image-retry"
const StyleTable = "markdoc-table"

// StyleHeading supplies heading text and divider colors; part h6 is muted.
const StyleHeading = "markdoc-heading"

// StyleTask supplies task-box colors, with a checked part for completed tasks.
const StyleTask = "markdoc-task"
const caretInterval = 500 * time.Millisecond
const measureExtent = 1 << 20

var defaultLinkColor = color.NRGBA{R: 9, G: 105, B: 218, A: 255}

func init() {
	basic.Register("github.com/golang-gui/goui-richtext", AppearanceRules)
	modern.Register("github.com/golang-gui/goui-richtext", func(_ modern.Options, base style.StyleSheet) []style.Rule { return AppearanceRules(base) })
}

// AppearanceRules derives the editor's colors and typography from base.
// Hosts overriding the text-view surface can append these rules after their
// overrides to keep the editor's decorations aligned with that surface.
func AppearanceRules(base style.StyleSheet) []style.Rule {
	input := base.Resolve(style.Sel{Name: "text-view"})
	label := base.Resolve(style.Sel{Name: "label"})
	family, _ := label.FontFamily()
	size, _ := label.FontSize()
	size = max(size, 12)
	fg, _ := input.ForegroundColor()
	bg, _ := input.BackgroundColor()
	if fg == nil {
		fg = color.Black
	}
	if bg == nil {
		bg = color.White
	}
	link := defaultLinkColor
	if fg != nil {
		c := color.NRGBAModel.Convert(fg).(color.NRGBA)
		if int(c.R)+int(c.G)+int(c.B) > 3*128 {
			link = color.NRGBA{R: 88, G: 166, B: 255, A: 255}
		}
	}
	selection := base.Resolve(style.Sel{Name: "text-view", Part: "selection"})
	// Keep explicit text fills visible beneath the selection overlay. Hosts can
	// still override the editor's selection part without changing TextView.
	if value, ok := selection.BackgroundColor(); ok && value != nil {
		c := color.NRGBAModel.Convert(value).(color.NRGBA)
		c.A = min(c.A, 96)
		selection = (style.Rule{Style: selection}).BackgroundColor(c).Style
	}
	// Images and whole tables share one object-selection palette. Keep their
	// selectors separate so hosts can still override either object explicitly.
	objectSelection := style.Rule{}.BackgroundColor(color.NRGBA{R: link.R, G: link.G, B: link.B, A: 36}).BorderColor(link).BorderWidth(2).Style
	caret := base.Resolve(style.Sel{Name: "text-view", Part: "caret"})
	tint := func(alpha uint8) color.Color { return tableTint(fg, bg, alpha) }
	rules := []style.Rule{
		style.Name(StyleImageRetry).BackgroundColor(color.Transparent).ForegroundColor(link).BorderWidth(0).Radius(4),
		style.Name(StyleImageRetry).State(style.Hovered).BackgroundColor(tint(12)),
		style.Name(StyleImageRetry).State(style.Pressed).BackgroundColor(tint(22)),
		style.Name(StyleImageRetry).State(style.Focused).BorderColor(link).BorderWidth(1),
		style.Name("markdoc-image-retry-label").ForegroundColor(link).FontSize(10.5),
		style.Name(styleEditor).FontFamily(family).FontSize(size).ForegroundColor(fg).BackgroundColor(bg),
		{Sel: style.Sel{Name: styleEditor, Part: "selection"}, Style: selection},
		{Sel: style.Sel{Name: styleEditor, Part: "caret"}, Style: caret},
		style.Name(styleEditor).Part("search").BackgroundColor(color.NRGBA{R: 255, G: 190, B: 50, A: 90}),
		style.Name(styleEditor).Part("search-current").BorderColor(link).BorderWidth(1),
		style.Name(StyleHeading).ForegroundColor(fg).BorderColor(tint(20)),
		style.Name(StyleHeading).Part("h6").ForegroundColor(tint(155)),
		style.Name(StyleQuote).ForegroundColor(tint(155)).BorderWidth(4).BorderColor(tint(40)),
		style.Name(StyleCodeBlock).ForegroundColor(fg).BackgroundColor(tint(8)).BorderWidth(1).BorderColor(tint(30)).Radius(3),
		{Sel: style.Sel{Name: StyleImageSelection}, Style: objectSelection},
		style.Name(StyleTable).BackgroundColor(bg).BorderColor(tint(38)).BorderWidth(1),
		{Sel: style.Sel{Name: StyleTable, Part: "selected"}, Style: objectSelection},
		style.Name(StyleTable).Part("alternate").BackgroundColor(tint(8)),
		style.Name(StyleTable).Part("header").BackgroundColor(tint(8)),
		style.Name(StyleRule).BackgroundColor(tint(38)), style.Name(StyleLink).ForegroundColor(link),
		style.Name(StyleInlineCode).ForegroundColor(fg).BackgroundColor(tint(8)).BorderColor(tint(30)).BorderWidth(1).Radius(2),
		style.Name(StyleTask).BackgroundColor(bg).BorderColor(tint(128)).BorderWidth(1).Radius(2),
		style.Name(StyleTask).Part("checked").BackgroundColor(link).BorderColor(link).ForegroundColor(color.White),
	}
	colors := scheme.Light()
	background := color.NRGBAModel.Convert(bg).(color.NRGBA)
	if int(background.R)+int(background.G)+int(background.B) < 3*128 {
		colors = scheme.Dark()
	}
	// Only lexical foregrounds are shared with SourceView. MarkDoc retains
	// ownership of its block chrome, selection and editing behavior.
	for _, kind := range []language.Kind{
		language.KindProperty, language.KindString, language.KindEscape, language.KindNumber,
		language.KindKeyword, language.KindDelimiter, language.KindTag, language.KindAttribute,
		language.KindEntity, language.KindComment, language.KindMeta, language.KindInvalid,
		language.KindVariable, language.KindHeading, language.KindCode, language.KindEmphasis,
		language.KindLink, language.KindFence, language.KindMarker,
	} {
		rules = append(rules, style.Name(StyleCodeBlock).Part(string(kind)).ForegroundColor(colors.Color(kind)))
	}
	return rules
}
func codeFontFamily() string {
	switch runtime.GOOS {
	case "windows":
		return "Consolas"
	case "darwin":
		return "Menlo"
	}
	return "monospace"
}
func headingSize(level int, body float32) float32 {
	if level < 1 || level > 6 {
		return body
	}
	return body * [...]float32{2.25, 1.75, 1.5, 1.25, 1, 1}[level-1]
}
func pointLineHeight(pt float32) float32 {
	if pt <= 0 {
		pt = 12
	}
	return pt * 96 / 72
}
func orInf(v float32) float32 {
	if v <= 0 {
		return 1 << 30
	}
	return v
}
func snapRunes(text string, start, end int) (int, int) {
	start = min(max(start, 0), len(text))
	end = min(max(end, 0), len(text))
	for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
		start--
	}
	for end < len(text) && end > 0 && !utf8.RuneStart(text[end]) {
		end++
	}
	return start, end
}

// Font ranges are resolved from the union of all active marks. Applying one
// independent font override per span would lose bold when italic overlaps it.
func applySpanLayout(l typography.TextLayout, text string, spans []document.Span, base typography.TextFormat, link, codeColor color.Color) {
	// Retained neutral wrappers are source metadata, not visual runs. Including
	// their boundaries would multiply native layout work for no visual change.
	visual := make([]document.Span, 0, len(spans))
	for _, s := range spans {
		if s.RawHTMLOpen == "" {
			visual = append(visual, s)
		}
	}
	if len(visual) == 0 {
		return
	}
	spans = visual
	points := []int{0, len(text)}
	for _, s := range spans {
		points = append(points, s.Start, s.End)
	}
	sort.Ints(points)
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		if a >= b {
			continue
		}
		a, b = snapRunes(text, a, b)
		font := base.Font
		var bold, italic, code, strike, linked, underline bool
		for _, s := range spans {
			if s.Start <= a && s.End >= b {
				bold = bold || s.Bold
				italic = italic || s.Italic
				code = code || s.Code
				strike = strike || s.Strike
				underline = underline || s.Underline
				linked = linked || s.HasLink()
			}
		}
		if code {
			font.Family = codeFontFamily()
			font.Size *= docCodeFontScale
		}
		if bold {
			font.Weight = typography.FontWeightBold
		}
		if italic {
			font.Style = typography.FontStyleItalic
		}
		if bold || italic || code {
			l.SetTextFont(a, b-a, font)
		}
		if strike {
			l.SetStrikethrough(a, b-a, true)
		}
		if linked || underline {
			l.SetUnderline(a, b-a, true)
		}
		fg, _ := document.ColorAt(spans, a)
		if fg.Set {
			l.SetTextColor(a, b-a, fg.Value)
		} else if linked {
			l.SetTextColor(a, b-a, link)
		} else if code && codeColor != nil {
			l.SetTextColor(a, b-a, codeColor)
		}
	}
}

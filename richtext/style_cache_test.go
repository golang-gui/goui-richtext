package richtext

import (
	"image/color"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-sourceview/language"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
)

type styleCacheApplication struct {
	gui.Application
	context typography.Context
	sheet   style.StyleSheet
}

func (a *styleCacheApplication) Typography() typography.Context { return a.context }
func (a *styleCacheApplication) StyleSheet() style.StyleSheet   { return a.sheet }

type styleCacheTypography struct{ viewportTypography }

type styleCacheLayout struct {
	*viewportLayout
	format typography.TextFormat
	colors []syntaxColorRange
}

func (c *styleCacheTypography) NewTextLayout(text string, format typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	l, err := c.viewportTypography.NewTextLayout(text, format, width, height)
	if err != nil {
		return nil, err
	}
	return &styleCacheLayout{viewportLayout: l.(*viewportLayout), format: format}, nil
}

func (l *styleCacheLayout) SetTextColor(start, length int, value color.Color) {
	l.colors = append(l.colors, syntaxColorRange{start, length, color.NRGBAModel.Convert(value).(color.NRGBA)})
}
func (*styleCacheLayout) SetTextFont(int, int, typography.FontInfo) {}
func (*styleCacheLayout) SetUnderline(int, int, bool)               {}
func (*styleCacheLayout) SetStrikethrough(int, int, bool)           {}

func styleCacheSheet(extra ...style.Rule) style.StyleSheet {
	rules := []style.Rule{
		style.Name(styleEditor).FontFamily("sans").FontSize(12).ForegroundColor(color.Black).BackgroundColor(color.White),
		style.Name(styleEditor).State(style.Selected).BackgroundColor(color.Gray{Y: 210}),
		style.Name(StyleHeading).ForegroundColor(color.Black),
		style.Name(StyleQuote).ForegroundColor(color.Gray{Y: 80}),
		style.Name(StyleCodeBlock).ForegroundColor(color.Black),
		style.Name(StyleCodeBlock).Part(string(language.KindKeyword)).ForegroundColor(color.RGBA{R: 200, A: 255}),
		style.Name(StyleInlineCode).ForegroundColor(color.Black),
		style.Name(StyleLink).ForegroundColor(color.RGBA{B: 200, A: 255}),
	}
	return style.Sheet(append(rules, extra...)...)
}

func styleCacheEditor(t *testing.T) (*Editor, *styleCacheApplication, *styleCacheTypography) {
	t.Helper()
	previous := gui.App
	w := New()
	context := &styleCacheTypography{}
	app := &styleCacheApplication{context: context, sheet: styleCacheSheet()}
	gui.App = app
	t.Cleanup(func() {
		w.releaseAllLayouts()
		if context.live != 0 {
			t.Errorf("native layouts were retained: %d", context.live)
		}
		gui.App = previous
	})
	doc := mustDocument(t,
		document.Node{Kind: document.Heading, Level: 1, Text: "Heading"},
		document.Node{Kind: document.Heading, Level: 6, Text: "Small heading"},
		document.Node{Kind: document.Quote, Children: []document.Node{{Text: "Quote"}}},
		document.Node{Text: "A link and inline.", Spans: []document.Span{
			{Start: 2, End: 6, Link: "https://example.com", LinkPresent: true},
			{Start: 11, End: 17, Code: true},
		}},
		document.Node{Kind: document.CodeBlock, Info: "json", Text: "{\"key\": true}\n"},
	)
	w.StyleChanged() // A mounted widget receives its initial style before layout.
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 700, 600))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	return w, app, context
}

func codeCache(t *testing.T, w *Editor) *blockCache {
	t.Helper()
	for i := range w.blocks {
		if w.blocks[i].Kind == document.CodeBlock {
			return &w.caches[i]
		}
	}
	t.Fatal("fixture has no code block")
	return nil
}

func TestPaintOnlyStyleChangesKeepTextAndMeasurementCaches(t *testing.T) {
	w, app, context := styleCacheEditor(t)
	constraint := layout.Loose(geometry.Size{Width: 540, Height: 600})
	w.Measure(constraint)
	beforeDocument, beforeSelection, beforeRevision := w.Document(), w.Selection(), w.Revision()
	beforeExtent, beforeEpoch := w.ContentSize(), w.styleEpoch
	beforeCreated, beforeReleased := context.created, context.released
	rasterKey := imageRasterKey{source: "vector", width: 10, height: 10}
	nativeImage := &rasterNative{width: 10, height: 10}
	w.imageRasters = map[imageRasterKey]*imageRaster{rasterKey: {native: nativeImage}}
	beforeLayouts := make([]typography.TextLayout, len(w.caches))
	for i := range w.caches {
		beforeLayouts[i] = w.caches[i].layout
	}
	for i := 0; i < 6; i++ {
		w.SetState(style.Selected, i%2 == 0)
		w.StyleChanged()
		w.LayoutVisible(w.Rect().Size, geometry.Point{})
		w.Measure(constraint)
	}
	selectionColor := color.NRGBA{B: 220, A: 100}
	app.sheet = styleCacheSheet(style.Name(styleEditor).Part("selection").BackgroundColor(selectionColor))
	w.StyleChanged()
	if got, _ := w.resolvedStyle("selection").BackgroundColor(); got == nil || color.NRGBAModel.Convert(got) != color.NRGBAModel.Convert(selectionColor) {
		t.Fatal("paint-only selection style did not update", got)
	}
	if context.created != beforeCreated || context.released != beforeReleased || w.styleEpoch != beforeEpoch {
		t.Fatalf("paint-only state rebuilt layouts: created %d -> %d, released %d -> %d, style epoch %d -> %d",
			beforeCreated, context.created, beforeReleased, context.released, beforeEpoch, w.styleEpoch)
	}
	if w.imageRasters[rasterKey] == nil || nativeImage.destroyed != 0 {
		t.Fatal("paint-only state discarded an existing image raster")
	}
	for i := range w.caches {
		if w.caches[i].layout != beforeLayouts[i] {
			t.Fatalf("layout %d was replaced", i)
		}
	}
	if !reflect.DeepEqual(w.Document(), beforeDocument) || w.Selection() != beforeSelection || w.Revision() != beforeRevision || w.ContentSize() != beforeExtent {
		t.Fatal("paint-only state changed the document, selection, revision or viewport geometry")
	}
	request := &pasteRequest{editor: w, state: w.operationState()}
	w.pendingPaste = request
	w.SetEnabled(false)
	w.StyleChanged()
	if w.pendingPaste != nil || request.editor != nil || w.EditingState().CanEdit || w.styleEpoch != beforeEpoch {
		t.Fatal("unchanged text styles skipped disabled-state cleanup")
	}
}

func TestStateDependentTextStyleRebuildsOnlyWhenEffective(t *testing.T) {
	w, app, _ := styleCacheEditor(t)
	app.sheet = styleCacheSheet(style.Name(styleEditor).State(style.Selected).ForegroundColor(color.RGBA{G: 128, A: 255}))
	before, epoch := w.caches[0].layout, w.styleEpoch
	w.StyleChanged() // The selected rule does not yet apply.
	if w.caches[0].layout != before || w.styleEpoch != epoch {
		t.Fatal("an inactive text style invalidated the current layouts")
	}
	w.SetState(style.Selected, true)
	w.StyleChanged()
	if w.caches[0].layout != nil || w.styleEpoch != epoch+1 {
		t.Fatal("effective state-dependent text style did not invalidate layouts")
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	var got color.Color
	for i, block := range w.blocks {
		if block.Kind == document.Paragraph && block.QuoteDepth == 0 {
			got = w.caches[i].layout.(*styleCacheLayout).format.TextColor
			break
		}
	}
	if got == nil || color.NRGBAModel.Convert(got) != (color.NRGBA{G: 128, A: 255}) {
		t.Fatal("state-dependent foreground was not applied", got)
	}
}

func TestMarkerStyleTracksNormalStateWithCustomEditorStyle(t *testing.T) {
	w, app, _ := styleCacheEditor(t)
	custom := style.Name("custom-editor").FontFamily("sans").FontSize(12).ForegroundColor(color.Black)
	app.sheet = styleCacheSheet(custom)
	w.SetStyleName("custom-editor")
	w.StyleChanged()
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	epoch := w.styleEpoch
	app.sheet = styleCacheSheet(custom, style.Name(styleEditor).ForegroundColor(color.RGBA{R: 50, A: 255}))
	w.StyleChanged()
	if w.styleEpoch != epoch+1 {
		t.Fatal("normal marker color changed without invalidating cached marker layouts")
	}
}

func TestTextStyleTracksNearestScope(t *testing.T) {
	w, app, _ := styleCacheEditor(t)
	scope := gui.NewStyleScope()
	scope.SetStyleSheet(styleCacheSheet())
	scope.SetChild(w)
	w.StyleChanged()
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	epoch, before := w.styleEpoch, w.caches[0].layout
	app.sheet = styleCacheSheet(style.Name(styleEditor).FontSize(21))
	w.StyleChanged()
	if w.styleEpoch != epoch || w.caches[0].layout != before {
		t.Fatal("application style outside the nearest scope invalidated text")
	}
	scope.SetStyleSheet(styleCacheSheet(style.Name(styleEditor).FontSize(18)))
	w.StyleChanged()
	if w.styleEpoch != epoch+1 || w.caches[0].layout != nil {
		t.Fatal("nearest scope's changed font did not invalidate text")
	}
}

func TestTextStyleChangesRebuildNativeLayouts(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule style.Rule
		want color.NRGBA
	}{
		{"font size", style.Name(styleEditor).FontSize(19), color.NRGBA{}},
		{"base foreground", style.Name(styleEditor).ForegroundColor(color.RGBA{R: 60, A: 255}), color.NRGBA{R: 60, A: 255}},
		{"heading foreground", style.Name(StyleHeading).Part("h6").ForegroundColor(color.RGBA{R: 70, A: 255}), color.NRGBA{R: 70, A: 255}},
		{"quote foreground", style.Name(StyleQuote).ForegroundColor(color.RGBA{G: 90, A: 255}), color.NRGBA{G: 90, A: 255}},
		{"code foreground", style.Name(StyleCodeBlock).ForegroundColor(color.RGBA{B: 70, A: 255}), color.NRGBA{B: 70, A: 255}},
		{"inline code foreground", style.Name(StyleInlineCode).ForegroundColor(color.RGBA{R: 80, A: 255}), color.NRGBA{R: 80, A: 255}},
		{"link foreground", style.Name(StyleLink).ForegroundColor(color.RGBA{G: 70, A: 255}), color.NRGBA{G: 70, A: 255}},
		{"syntax foreground", style.Name(StyleCodeBlock).Part(string(language.KindKeyword)).ForegroundColor(color.RGBA{G: 120, A: 255}), color.NRGBA{G: 120, A: 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, app, context := styleCacheEditor(t)
			before, epoch, released := w.caches[0].layout, w.styleEpoch, context.released
			doc, selection, revision := w.Document(), w.Selection(), w.Revision()
			app.sheet = styleCacheSheet(tc.rule)
			w.StyleChanged()
			if w.styleEpoch != epoch+1 || context.released <= released || w.caches[0].layout != nil {
				t.Fatal("changed text appearance did not invalidate native layouts", tc.name)
			}
			w.LayoutVisible(w.Rect().Size, geometry.Point{})
			if w.caches[0].layout == nil || w.caches[0].layout == before {
				t.Fatal("changed text appearance did not rebuild native layouts", tc.name)
			}
			if !reflect.DeepEqual(w.Document(), doc) || w.Selection() != selection || w.Revision() != revision {
				t.Fatal("style change modified editing state", tc.name)
			}
			if tc.name == "font size" && w.caches[0].layout.(*styleCacheLayout).format.Font.Size != 19*2.25 {
				t.Fatal("new font size was not applied to the heading")
			}
			if tc.name != "font size" {
				found := false
				for i, block := range w.blocks {
					l := w.caches[i].layout.(*styleCacheLayout)
					switch tc.name {
					case "base foreground":
						found = found || block.Kind == document.Paragraph && block.QuoteDepth == 0 && color.NRGBAModel.Convert(l.format.TextColor) == tc.want
					case "heading foreground":
						found = found || block.Kind == document.Heading && block.Level == 6 && color.NRGBAModel.Convert(l.format.TextColor) == tc.want
					case "quote foreground":
						found = found || block.QuoteDepth > 0 && color.NRGBAModel.Convert(l.format.TextColor) == tc.want
					case "code foreground":
						found = found || block.Kind == document.CodeBlock && color.NRGBAModel.Convert(l.format.TextColor) == tc.want
					case "inline code foreground", "link foreground", "syntax foreground":
						for _, c := range l.colors {
							found = found || c.color == tc.want
						}
					}
				}
				if !found {
					t.Fatal("updated foreground was not applied", tc.name, tc.want)
				}
			}
		})
	}
}

func TestCustomSyntaxForegroundInvalidatesOnlyWhenUsed(t *testing.T) {
	w, app, _ := styleCacheEditor(t)
	c := codeCache(t, w)
	custom := language.Kind("custom.annotation")
	c.syntax.tokens = []language.Token{{Start: 0, End: 1, Kind: custom}}
	c.syntax.done, c.syntax.err, c.syntaxApplied = true, nil, false
	w.highlightCode(c)
	before, epoch := c.layout, w.styleEpoch
	app.sheet = styleCacheSheet(style.Name(StyleCodeBlock).Part(string(custom)).ForegroundColor(color.RGBA{R: 123, A: 255}))
	w.StyleChanged()
	if w.styleEpoch != epoch+1 || c.layout != nil {
		t.Fatal("new foreground for a cached custom token was not detected")
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	c = codeCache(t, w)
	if c.layout == before || len(c.layout.(*styleCacheLayout).colors) != 1 || c.layout.(*styleCacheLayout).colors[0].color.R != 123 {
		t.Fatal("custom token did not receive its new foreground")
	}
	epoch, before = w.styleEpoch, c.layout
	app.sheet = styleCacheSheet(
		style.Name(StyleCodeBlock).Part(string(custom)).ForegroundColor(color.RGBA{R: 123, A: 255}),
		style.Name(StyleCodeBlock).Part("unused.kind").ForegroundColor(color.RGBA{G: 222, A: 255}),
	)
	w.StyleChanged()
	if w.styleEpoch != epoch || c.layout != before {
		t.Fatal("an unused token foreground invalidated unrelated text")
	}
	app.sheet = styleCacheSheet()
	w.StyleChanged()
	if w.styleEpoch != epoch+1 || c.layout != nil {
		t.Fatal("removing a custom token foreground retained the old layout")
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	colors := codeCache(t, w).layout.(*styleCacheLayout).colors
	if len(colors) != 1 || colors[0].color != (color.NRGBA{A: 255}) {
		t.Fatal("custom token did not return to the code foreground", colors)
	}
}

type nonComparableColor []uint32

func (c nonComparableColor) RGBA() (uint32, uint32, uint32, uint32) {
	return c[0], c[1], c[2], c[3]
}

func TestTextAppearanceComparesColorValues(t *testing.T) {
	a := nonComparableColor{0x1111, 0x2222, 0x3333, 0xffff}
	b := nonComparableColor{0x1111, 0x2222, 0x3333, 0xffff}
	if textColorValue(a) != textColorValue(b) || textColorValue(nil) == textColorValue(color.Transparent) {
		t.Fatal("colors were not compared by value and presence")
	}
	w, app, _ := styleCacheEditor(t)
	before, epoch := w.caches[0].layout, w.styleEpoch
	app.sheet = styleCacheSheet(style.Name(styleEditor).ForegroundColor(nonComparableColor{0, 0, 0, 0xffff}))
	w.StyleChanged()
	if w.caches[0].layout != before || w.styleEpoch != epoch {
		t.Fatal("an equivalent color implementation invalidated text layouts")
	}
}

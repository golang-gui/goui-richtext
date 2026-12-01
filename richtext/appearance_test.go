package richtext

import (
	"image/color"
	"math"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
	"github.com/golang-gui/goui/theme/basic"
	"github.com/golang-gui/goui/theme/modern"
)

func TestGitHubHeadingSpacingAndRuleGeometry(t *testing.T) {
	previous := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = previous })
	doc := mustDocument(t,
		document.Node{Kind: document.Heading, Level: 1, Text: "H1"},
		document.Node{Kind: document.Heading, Level: 2, Text: "H2"},
		document.Node{Kind: document.Heading, Level: 3, Text: "H3"},
		document.Node{Kind: document.Heading, Level: 4, Text: "H4"},
		document.Node{Kind: document.Heading, Level: 5, Text: "H5"},
		document.Node{Kind: document.Heading, Level: 6, Text: "H6"},
		document.Node{Text: "body"},
	)
	w := New()
	w.SetPadding(geometry.UniformInsets(20))
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 340, 600))
	p := &framePainter{}
	w.Paint(p)
	if len(p.fills) != 3 {
		t.Fatal("expected the canvas and exactly two heading rules", p.fills)
	}
	for i := 0; i < 6; i++ {
		extra := float32(0)
		if i < 2 {
			extra = 7 // 六像素文字下留白及一像素分隔线，使用独立预期。
			slot := w.slots[i]
			if p.fills[i+1] != geometry.Rect(20, slot.Y+slot.Height-1, 300, 1) {
				t.Fatal("heading rule does not follow allocated width and height", p.fills[i+1], slot)
			}
		}
		if math.Abs(float64(w.slots[i].Height-w.caches[i].textHeight-extra)) > .0001 {
			t.Fatal("heading decoration did not participate in measurement", i, w.slots[i])
		}
		if w.origins[i].Y != w.slots[i].Y || w.blockAtPoint(w.slots[i].Center()) != i {
			t.Fatal("heading ink and hit coordinates diverged", i)
		}
		if i > 0 && math.Abs(float64(w.slots[i].Y-w.slots[i-1].Y-w.slots[i-1].Height-24)) > .0001 {
			t.Fatal("heading leading space is not 24 DIP", i, w.slots)
		}
	}
	if math.Abs(float64(w.slots[6].Y-w.slots[5].Y-w.slots[5].Height-16)) > .0001 {
		t.Fatal("paragraph trailing space is not 16 DIP", w.slots)
	}
}

func TestGitHubCellPaddingAndCodeMeasurement(t *testing.T) {
	previous := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = previous })
	doc := mustDocument(t,
		document.Node{Kind: document.CodeBlock, Text: "code\n"},
		testTable(nil, []string{"h", "v"}, []string{"a", "b"}),
	)
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Measure(layout.Loose(geometry.Size{Width: 400, Height: 1000}))
	w.ensureLayout(geometry.Size{Width: 400, Height: 1000})
	if w.origins[0].Y != w.slots[0].Y+8 || w.slots[0].Height != w.caches[0].textHeight+16 {
		t.Fatal("code padding missing from ink origin or measured height", w.slots[0], w.origins[0])
	}
	for i := 1; i < len(w.slots); i++ {
		if w.origins[i].X != w.slots[i].X+13 || w.origins[i].Y != w.slots[i].Y+6 || w.slots[i].Height != w.caches[i].height+12 {
			t.Fatal("table padding does not match its actual cell geometry", i, w.slots[i], w.origins[i])
		}
		if w.blockAtPoint(w.origins[i]) != i {
			t.Fatal("cell inset changed horizontal hit mapping", i)
		}
	}
}

func TestGitHubInlineCodeKeepsEmphasisAndUsesCompactFont(t *testing.T) {
	l := &fontLayout{}
	applySpanLayout(l, "code", []document.Span{{Start: 0, End: 4, Code: true, Bold: true, Italic: true}}, typography.TextFormat{Font: typography.FontInfo{Size: 12}}, defaultLinkColor, nil)
	if len(l.fonts) != 1 || math.Abs(float64(l.fonts[0].Size-10.8)) > .0001 || l.fonts[0].Weight != typography.FontWeightBold || l.fonts[0].Style != typography.FontStyleItalic || l.fonts[0].Family != codeFontFamily() {
		t.Fatal("compact code font lost overlapping marks", l.fonts)
	}
}

func TestColorAndNeutralRangesUseNormalNativeText(t *testing.T) {
	doc := mustDocument(t, document.Node{Text: "date red", Spans: []document.Span{
		{Start: 0, End: 4, RawHTMLOpen: `<time datetime="2026">`, RawHTMLClose: "</time>"},
		{Start: 5, End: 8, Foreground: document.Color(color.NRGBA{R: 255, A: 255})},
	}})
	n := doc.Children[0]
	l := &syntaxLayout{}
	applySpanLayout(l, n.Text, n.Spans, typography.TextFormat{Font: typography.FontInfo{Size: 12}}, defaultLinkColor, nil)
	want := []syntaxColorRange{{start: 5, length: 3, color: color.NRGBA{R: 255, A: 255}}}
	if !reflect.DeepEqual(l.colors, want) {
		t.Fatal("native layout did not receive the span color", l.colors)
	}
}

func TestGitHubElementColorsFollowBasicAndModern(t *testing.T) {
	for _, sheet := range []style.StyleSheet{basic.Sheet(), modern.Sheet(modern.Options{}), modern.Sheet(modern.Options{Dark: true})} {
		foreground, _ := sheet.Resolve(style.Sel{Name: styleEditor}).ForegroundColor()
		background, _ := sheet.Resolve(style.Sel{Name: styleEditor}).BackgroundColor()
		fg := color.NRGBAModel.Convert(foreground).(color.NRGBA)
		bg := color.NRGBAModel.Convert(background).(color.NRGBA)
		for _, name := range []string{StyleCodeBlock, StyleInlineCode, StyleTable} {
			s := sheet.Resolve(style.Sel{Name: name})
			fill, _ := s.BackgroundColor()
			border, _ := s.BorderColor()
			if fill == nil || border == nil || color.NRGBAModel.Convert(border).(color.NRGBA).A != 255 {
				t.Fatal("missing or translucent default decoration", name)
			}
			if name != StyleTable && color.NRGBAModel.Convert(fill).(color.NRGBA) == bg {
				t.Fatal("element fill is indistinguishable from canvas", name)
			}
		}
		for _, sel := range []style.Sel{{Name: StyleHeading, Part: "h6"}, {Name: StyleQuote}} {
			c, _ := sheet.Resolve(sel).ForegroundColor()
			muted := color.NRGBAModel.Convert(c).(color.NRGBA)
			if muted == fg || muted == bg || muted.A != 255 {
				t.Fatal("muted text did not follow the current theme", sel, muted, fg, bg)
			}
		}
	}
}

type appearanceApplication struct {
	gui.Application
	sheet style.StyleSheet
}

func (a *appearanceApplication) StyleSheet() style.StyleSheet { return a.sheet }
func (*appearanceApplication) Typography() typography.Context { return nil }

func TestGitHubColorsRemainOverridableWithoutDocumentChanges(t *testing.T) {
	previous := gui.App
	a := &appearanceApplication{sheet: style.Sheet(
		style.Name(styleEditor).FontSize(12).ForegroundColor(color.Black).BackgroundColor(color.White),
		style.Name(StyleHeading).ForegroundColor(color.NRGBA{R: 160, A: 255}),
		style.Name(StyleCodeBlock).ForegroundColor(color.NRGBA{B: 160, A: 255}),
		style.Name(StyleQuote).ForegroundColor(color.NRGBA{G: 160, A: 255}),
	)}
	gui.App = a
	t.Cleanup(func() { gui.App = previous })
	w := New()
	for _, tc := range []struct {
		b    docBlock
		want color.NRGBA
	}{
		{docBlock{Kind: document.Heading, Level: 1}, color.NRGBA{R: 160, A: 255}},
		{docBlock{Kind: document.CodeBlock}, color.NRGBA{B: 160, A: 255}},
		{docBlock{Kind: document.Paragraph, QuoteDepth: 1}, color.NRGBA{G: 160, A: 255}},
	} {
		if got := color.NRGBAModel.Convert(w.blockFormat(tc.b).TextColor); got != tc.want {
			t.Fatalf("element %v ignored its GOUI foreground: got %v, want %v", tc.b, got, tc.want)
		}
	}
	doc := mustDocument(t, document.Node{Kind: document.Heading, Level: 1, Text: "title"}, document.Node{Text: "body"})
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: doc.Children[1].ID}, Caret: document.Position{Node: doc.Children[1].ID, Offset: 4}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	before, selected, revision := w.Document(), w.Selection(), w.Revision()
	w.StyleChanged()
	if !reflect.DeepEqual(w.Document(), before) || w.Selection() != selected || w.Revision() != revision || !w.EditingState().CanUndo {
		t.Fatal("style invalidation changed document, selection or history")
	}
	w.Undo()
	if !reflect.DeepEqual(w.Document(), doc) {
		t.Fatal("style invalidation lost the previous undo entry")
	}
}

func TestSelectionRetainsUnderlyingFill(t *testing.T) {
	for _, sheet := range []style.StyleSheet{basic.Sheet(), modern.Sheet(modern.Options{}), modern.Sheet(modern.Options{Dark: true})} {
		c, ok := sheet.Resolve(style.Sel{Name: styleEditor, Part: "selection"}).BackgroundColor()
		if !ok || c == nil {
			t.Fatal("选区缺少背景")
		}
		selection := color.NRGBAModel.Convert(c).(color.NRGBA)
		if selection.A == 0 || selection.A > 96 {
			t.Fatal("选区遮住文字填充色", selection)
		}
		base, _ := sheet.Resolve(style.Sel{Name: "text-view", Part: "selection"}).BackgroundColor()
		original := color.NRGBAModel.Convert(base).(color.NRGBA)
		if selection.R != original.R || selection.G != original.G || selection.B != original.B {
			t.Fatal("选区改变主题色相")
		}
	}
}

func TestTableAndImageSelectionShareObjectStyle(t *testing.T) {
	for _, sheet := range []style.StyleSheet{basic.Sheet(), modern.Sheet(modern.Options{}), modern.Sheet(modern.Options{Dark: true})} {
		image := sheet.Resolve(style.Sel{Name: StyleImageSelection})
		table := sheet.Resolve(style.Sel{Name: StyleTable, Part: "selected"})
		imageFill, _ := image.BackgroundColor()
		tableFill, _ := table.BackgroundColor()
		imageEdge, _ := image.BorderColor()
		tableEdge, _ := table.BorderColor()
		imageWidth, _ := image.BorderWidth()
		tableWidth, _ := table.BorderWidth()
		if imageFill == nil || imageEdge == nil || !reflect.DeepEqual(imageFill, tableFill) || !reflect.DeepEqual(imageEdge, tableEdge) || imageWidth != tableWidth {
			t.Fatal("table selection differs from image selection")
		}
		if color.NRGBAModel.Convert(tableFill).(color.NRGBA).A != 36 || tableWidth != 2 {
			t.Fatal("object selection changed the existing image appearance")
		}
	}
}

func TestRenderedBlockRetainsAlignment(t *testing.T) {
	d, err := document.New(document.Node{Text: "center", Alignment: document.AlignCenter})
	if err != nil {
		t.Fatal(err)
	}
	r := renderDocument(d)
	if r.Blocks[0].Alignment != document.AlignCenter {
		t.Fatal(r.Blocks)
	}
}

func TestHeadingScaleFollowsBodyStyle(t *testing.T) {
	for _, body := range []float32{9, 12, 18} {
		for i, ratio := range []float32{2.25, 1.75, 1.5, 1.25, 1, 1} {
			if got := headingSize(i+1, body); got != body*ratio {
				t.Fatalf("H%d at %g pt: got %g, want %g", i+1, body, got, body*ratio)
			}
		}
	}
}

func TestAlignedTextOffset(t *testing.T) {
	for _, test := range []struct {
		name  string
		lines []typography.TextLine
		align typography.TextAlignment
		want  float32
	}{
		{"center occupied origin", []typography.TextLine{{Width: 40}}, typography.TextAlignCenter, 80},
		{"right occupied origin", []typography.TextLine{{Width: 40}}, typography.TextAlignEnd, 160},
		{"center layout origin", []typography.TextLine{{X: 80, Width: 40}}, typography.TextAlignCenter, 0},
		{"right layout origin", []typography.TextLine{{X: 160, Width: 40}}, typography.TextAlignEnd, 0},
		{"multiline occupied", []typography.TextLine{{X: 20, Width: 40}, {Width: 80}}, typography.TextAlignCenter, 60},
		{"overflow", []typography.TextLine{{Width: 240}}, typography.TextAlignEnd, 0},
		{"left unchanged", []typography.TextLine{{X: 8, Width: 40}}, typography.TextAlignBegin, 0},
		{"empty", nil, typography.TextAlignEnd, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := alignedTextOffset(test.lines, 200, test.align); got != test.want {
				t.Fatalf("offset=%g want %g", got, test.want)
			}
		})
	}
}

func TestCodeBoxesMergeRangesAndKeepLinePadding(t *testing.T) {
	lines := []typography.TextLine{{Height: 20, Width: 50, Baseline: 16}, {Start: 5, Y: 20, Height: 20, Width: 50, Baseline: 36}}
	var clusters []typography.TextCluster
	for i := 0; i < 10; i++ {
		clusters = append(clusters, typography.TextCluster{Start: i, Length: 1, X: float32(i%5) * 10, Y: float32(i/5) * 20, Width: 10, Height: 20, LineIndex: i / 5})
	}
	c := &blockCache{text: "0123456789", spans: []document.Span{{Start: 4, End: 8, Code: true}, {Start: 1, End: 5, Code: true}, {Start: 2, End: 4, Code: true, Bold: true}}}
	c.geom = textedit.NewGeometry(lines, clusters, 10, 20)
	if got := codeRanges(c); !reflect.DeepEqual(got, []textedit.Range{{Start: 1, End: 8}}) {
		t.Fatal(got)
	}
	want := []geometry.Rectangle{geometry.Rect(10, 2, 40, 16), geometry.Rect(0, 22, 30, 16)}
	if got := codeBoxes(c, 16); !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
	// A bidi range may have disjoint visual boxes; it must not bridge the gap.
	c.geom = textedit.NewGeometry([]typography.TextLine{{Height: 20, Baseline: 16}}, []typography.TextCluster{{Start: 0, Length: 1, X: 0, Width: 10}, {Start: 1, Length: 1, X: 30, Width: 10, Direction: typography.TextRightToLeft}}, 2, 20)
	c.text = "ab"
	c.spans = []document.Span{{Start: 0, End: 2, Code: true}}
	if got := codeBoxes(c, 16); len(got) != 2 || got[0].Width != 10 || got[1].X != 30 {
		t.Fatal("bidi gap decorated", got)
	}
}

type coloredCodeLayout struct {
	fontLayout
	colors     []color.Color
	underlines []textedit.Range
}

func (l *coloredCodeLayout) SetUnderline(start, length int, enabled bool) {
	if enabled {
		l.underlines = append(l.underlines, textedit.Range{Start: start, End: start + length})
	}
}

func (l *coloredCodeLayout) SetTextColor(_, _ int, c color.Color) { l.colors = append(l.colors, c) }

func TestCodeForegroundUsesStyleAndPreservesLinks(t *testing.T) {
	code, link := color.NRGBA{R: 160, A: 255}, color.NRGBA{B: 200, A: 255}
	l := &coloredCodeLayout{}
	applySpanLayout(l, "abcd", []document.Span{{Start: 0, End: 4, Code: true}, {Start: 1, End: 2, Link: "local.md"}}, typography.TextFormat{Font: typography.FontInfo{Size: 12}}, link, code)
	if !reflect.DeepEqual(l.colors, []color.Color{code, link, code}) {
		t.Fatal(l.colors)
	}
	if !reflect.DeepEqual(l.underlines, []textedit.Range{{Start: 1, End: 2}}) {
		t.Fatal("code styling lost link underline", l.underlines)
	}
}

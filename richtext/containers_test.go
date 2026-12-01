package richtext

import (
	"math"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/graphics"
)

type framePainter struct {
	gui.Painter
	frames []geometry.Rectangle
	fills  []geometry.Rectangle
}

func (p *framePainter) FillRect(r geometry.Rectangle, _ graphics.Brush) {
	p.fills = append(p.fills, r)
}
func (p *framePainter) FillRoundRect(r geometry.Rectangle, _ float32, _ graphics.Brush) {
	p.frames = append(p.frames, r)
}
func (*framePainter) SnapRect(r geometry.Rectangle) geometry.Rectangle                   { return r }
func (*framePainter) FillPath(graphics.Path, graphics.Brush)                             {}
func (*framePainter) DrawRoundRect(geometry.Rectangle, float32, float32, graphics.Brush) {}

func TestQuotesPaintOncePerContainerIncludingGapsAndNestedFrames(t *testing.T) {
	w := New()
	w.SetPadding(geometry.UniformInsets(0)) // Container geometry is tested independently of the outer inset.
	doc, err := document.New(document.Node{Kind: document.Quote, Children: []document.Node{
		{Kind: document.Paragraph, Text: "first"},
		{Kind: document.Quote, Children: []document.Node{{Kind: document.Paragraph, Text: "nested"}, {Kind: document.Paragraph, Text: "continued"}}},
		{Kind: document.Paragraph, Text: "last"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 300, 200))
	p := &framePainter{}
	w.Paint(p)
	if len(p.fills) != 3 || p.fills[0] != geometry.Rect(0, 0, 300, 200) {
		t.Fatal("editor background does not cover its own allocation", p.fills)
	}
	if len(p.frames) != 0 || len(w.quoteFrames) != 2 {
		t.Fatalf("quote should have one left bar per container, not an enclosing frame: %v", p.frames)
	}
	outer, inner := w.quoteFrames[0], w.quoteFrames[1]
	// 外观从完整圆角框改为左侧竖线，容器边界、嵌套及间隙覆盖断言保持。
	if p.fills[1] != geometry.Rect(outer.X, outer.Y, 4, outer.Height) || p.fills[2] != geometry.Rect(inner.X, inner.Y, 4, inner.Height) {
		t.Fatal("quote bars do not cover their actual container height", p.fills)
	}
	if outer.X != 0 || outer.Y != 0 || outer.Width != 300 || outer.Height != w.docHeight ||
		inner.X != docFrameInset || inner.Width != 300-2*docFrameInset ||
		inner.Y <= outer.Y || inner.Y+inner.Height >= outer.Y+outer.Height {
		t.Fatal("quote bounds do not enclose their actual children", outer, inner)
	}
	if inner.Y >= w.slots[1].Y || inner.Y+inner.Height <= w.slots[2].Y+w.slots[2].Height {
		t.Fatal("nested frame omitted padding or inter-paragraph gap")
	}
	if w.origins[1].X != 2*docFrameInset || w.textRightPad(w.blocks[1]) != 2*docFrameInset {
		t.Fatal("nested text does not retain both container insets")
	}
	w.SetInheritedBackground(true)
	underlay := &framePainter{}
	w.Paint(underlay)
	if len(underlay.fills) != 2 || underlay.fills[0] != p.fills[1] || underlay.fills[1] != p.fills[2] {
		t.Fatal("inherited background changed the content decorations", underlay.fills)
	}
	w.SetInheritedBackground(false)
	restored := &framePainter{}
	w.Paint(restored)
	if len(restored.fills) != 3 || restored.fills[0] != p.fills[0] {
		t.Fatal("standalone background was not restored", restored.fills)
	}
}

func TestListSpacingUsesIdentityAndCodeFrameUsesContainerInset(t *testing.T) {
	list := func(nodes ...document.Node) document.Node {
		return document.Node{Kind: document.BulletList, Tight: true, Children: nodes}
	}
	item := func(nodes ...document.Node) document.Node {
		return document.Node{Kind: document.ListItem, Children: nodes}
	}
	w := New()
	w.SetPadding(geometry.UniformInsets(0))
	doc, err := document.New(
		list(item(document.Node{Kind: document.Paragraph, Text: "A"}, document.Node{Kind: document.Paragraph, Text: "continuation"}), item(document.Node{Kind: document.Paragraph, Text: "B"})),
		list(item(document.Node{Kind: document.Quote, Children: []document.Node{{Kind: document.CodeBlock, Text: "code"}}})))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Measure(layout.Loose(geometry.Size{Width: 320, Height: 1000}))
	w.ensureLayout(geometry.Size{Width: 320, Height: 1000})
	gap := func(a, b int) float32 { return w.slots[b].Y - w.slots[a].Y - w.slots[a].Height }
	// Font-derived fallback heights are fractional float32 DIP. Subtraction may
	// round by a few ulps; 1e-4 DIP is below any physical pixel at tested scales.
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }
	if !near(gap(0, 1), docBlockGap) || !near(gap(1, 2), docListGap) || !near(gap(2, 3), docBlockGap+docQuotePadV) {
		t.Fatal("list spacing ignored item/list identity", gap(0, 1), gap(1, 2), gap(2, 3))
	}
	if w.quoteFrames[0].X != docListIndent || w.slots[3].X != docListIndent+docFrameInset || w.origins[3].X != docListIndent+2*docFrameInset {
		t.Fatal("quote/code frames cover list gutter or parent decoration")
	}
}

func TestCompositionUsesItsOwnQuoteRangesAndCancellationRestoresThem(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.Paragraph, Text: "a"}, document.Node{Kind: document.Quote, Children: []document.Node{{Kind: document.Paragraph, Text: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	p := w.Document().Project()
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: p.Leaves[0].Node.ID}, Caret: document.Position{Node: p.Leaves[1].Node.ID, Offset: 1}}); err != nil {
		t.Fatal(err)
	}
	preview, _, err := w.model.Preview("preview")
	if err != nil {
		t.Fatal(err)
	}
	rendered := renderDocument(preview)
	w.preedit = textedit.NewProjection(w.textModel, w.selection)
	w.preedit.Update("preview", len("preview"))
	w.composition = &rendered
	w.Measure(layout.Loose(geometry.Size{Width: 300, Height: 1000}))
	w.ensureLayout(geometry.Size{Width: 300, Height: 1000})
	if len(w.quoteFrames) != 0 || len(w.quotes) != 1 {
		t.Fatal("preview reused committed container decoration")
	}
	w.cancelPreedit(false)
	w.Measure(layout.Loose(geometry.Size{Width: 300, Height: 1000}))
	w.ensureLayout(geometry.Size{Width: 300, Height: 1000})
	if len(w.quoteFrames) != 1 || w.Document().Children[1].Kind != document.Quote {
		t.Fatal("cancel did not restore committed container bounds")
	}
}

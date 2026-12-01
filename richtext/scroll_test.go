package richtext

import (
	"math"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
)

func TestResizePreservesReadingPositionAcrossReflow(t *testing.T) {
	for _, count := range []int{80, 1600} {
		w, c := viewportEditor(t, count)
		gui.App = typographyApplication{context: wrappingTypography{c}}
		nodes := make([]document.Node, count)
		for i := range nodes {
			nodes[i].Text = strings.Repeat("wrapped paragraph ", 10)
		}
		doc, err := document.New(nodes...)
		if err != nil {
			t.Fatal(err)
		}
		if err = w.SetDocument(doc); err != nil {
			t.Fatal(err)
		}
		scroll := gui.NewScrollView()
		scroll.SetDirection(gui.ScrollVertical)
		scroll.SetChild(w)
		scroll.Arrange(geometry.Rect(0, 0, 600, 300))
		pos := document.Position{Node: w.projection.Leaves[count/2].Node.ID}
		r, ok := w.PositionRect(pos)
		if !ok {
			t.Fatal("missing initial anchor")
		}
		// Publish the exact prefix extent before asking the host to scroll;
		// its earlier virtual estimate may otherwise clamp this destination.
		scroll.Arrange(scroll.Rect())
		scroll.SetScrollY(r.Y + r.Height/4)
		selection, revision := w.Selection(), w.Revision()
		initial, fraction, _ := w.ViewportPosition()
		if initial.Node != pos.Node || math.Abs(float64(fraction-.25)) > .02 {
			t.Fatal("fixture did not reach its initial reading position", initial, fraction)
		}
		for _, width := range []float32{350, 800, 450, 600} {
			created := c.created
			scroll.Arrange(geometry.Rect(0, 0, width, 300))
			// A virtual host can defer a newer reveal to a following layout.
			for pass := 0; pass < 10 && w.resizeAnchor != nil; pass++ {
				scroll.Arrange(scroll.Rect())
			}
			a, fraction, ok := w.ViewportPosition()
			if !ok || a.Node != pos.Node || math.Abs(float64(fraction-.25)) > .02 {
				t.Fatalf("count=%d width=%g: reader moved to %+v fraction=%g (want node %d, .25)", count, width, a, fraction, pos.Node)
			}
			if count > layoutEagerBlocks && c.created-created > 100 {
				t.Fatal("resize shaped the distant document prefix", c.created-created)
			}
			if w.Selection() != selection || w.Revision() != revision || w.model.CanUndo() {
				t.Fatal("resize changed document selection or history")
			}
		}
	}
}

func TestPositionRectMeasuresPrefixWithoutNavigation(t *testing.T) {
	w, _ := viewportEditor(t, 700)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	selection, revision, offset := w.Selection(), w.Revision(), w.scrollOffset
	reveals := 0
	w.ConnectScrollIntoView(func(geometry.Rectangle) { reveals++ })
	pos := document.Position{Node: w.projection.Leaves[640].Node.ID, Offset: 3}
	r, ok := w.PositionRect(pos)
	if !ok || r.Y <= 640*24 || r.Height <= 0 {
		t.Fatal("missing destination after unmeasured prefix", r, ok)
	}
	for row := 0; row <= w.blockRows[640]; row++ {
		if !w.measuredBlock(w.rows[row].first) {
			t.Fatal("destination still depends on an estimated preceding row", row)
		}
	}
	if selection != w.Selection() || revision != w.Revision() || offset != w.scrollOffset || reveals != 0 || w.model.CanUndo() {
		t.Fatal("geometry lookup changed navigation or history", reveals)
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{Y: r.Y + r.Height/2})
	anchor, fraction, ok := w.ViewportPosition()
	if !ok || anchor.Node != pos.Node || fraction < .49 || fraction > .51 {
		t.Fatal("partial top line not retained", anchor, fraction, ok)
	}
}

func TestEstimatedPositionRectOnlyMeasuresTarget(t *testing.T) {
	w, typography := viewportEditor(t, 700)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	selection, revision, offset, before := w.Selection(), w.Revision(), w.scrollOffset, typography.created
	pos := document.Position{Node: w.projection.Leaves[640].Node.ID, Offset: 3}
	r, ok := w.EstimatedPositionRect(pos)
	if !ok || r.Y <= 0 || r.Height <= 0 || typography.created-before != 1 {
		t.Fatal("estimated lookup did not limit shaping to the target", r, ok, typography.created-before)
	}
	if w.measuredBlock(w.rows[400].first) {
		t.Fatal("estimated lookup measured a distant preceding row")
	}
	if selection != w.Selection() || revision != w.Revision() || offset != w.scrollOffset || w.model.CanUndo() {
		t.Fatal("estimated lookup changed navigation or history")
	}
}

func TestDragScrollStepAndStructuralViewport(t *testing.T) {
	for _, tc := range []struct{ point, want float32 }{{-200, -36}, {0, -4}, {50, 0}, {100, 4}, {300, 36}} {
		if got := dragScrollStep(tc.point, 0, 100); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	w := New()
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(w)
	doc, _ := document.New(document.Node{Text: "top"}, document.Node{Kind: document.CodeBlock, Text: "bottom"})
	_ = w.SetDocument(doc)
	scroll.Arrange(geometry.Rect(20, 30, 200, 40))
	scroll.SetScrollY(10)
	vp := w.visibleRect()
	if vp.Y != 0 || vp.Width > 200 || vp.Height > 40 || w.scrollOffset.Y != 10 || w.Rect().Height != 40 {
		t.Fatal("viewport did not use structural clip", vp)
	}
	w.input.dragPoint = w.windowOrigin().Add(geometry.Point{X: 20, Y: vp.Y + vp.Height + 50})
	if w.input.scrollDelta().Y <= 0 {
		t.Fatal("image-independent downward scroll not requested")
	}
}

package richtext

import (
	"math"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
)

func paddingDocument(t *testing.T) document.Document {
	return mustDocument(t,
		document.Node{Kind: document.Quote, Children: []document.Node{{Text: "quote"}}},
		document.Node{Kind: document.CodeBlock, Text: "x\n"},
		testTable(nil, []string{"h", "v"}, []string{"a", "b"}),
	)
}

func TestContentPaddingFramesAndHitShareCoordinates(t *testing.T) {
	previous := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = previous })
	w := New()
	if w.Padding() != geometry.UniformInsets(8) {
		t.Fatal("default padding", w.Padding())
	}
	if err := w.SetDocument(paddingDocument(t)); err != nil {
		t.Fatal(err)
	}
	for _, padding := range []geometry.Insets{
		{}, geometry.UniformInsets(8), geometry.UniformInsets(16),
		{Left: 11, Top: 19, Right: 23, Bottom: 31},
	} {
		w.SetPadding(padding)
		w.Measure(layout.Loose(geometry.Size{Width: 320, Height: 400}))
		w.Arrange(geometry.Rect(0, 0, 320, 400))
		if w.quoteFrames[0].X != padding.Left || w.quoteFrames[0].Y != padding.Top || w.quoteFrames[0].Width != 320-padding.Horizontal() {
			t.Fatal("quote inset", padding, w.quoteFrames)
		}
		for i, b := range w.blocks {
			r := w.slots[i]
			if r.X < padding.Left || r.X+r.Width > 320-padding.Right+.001 {
				t.Fatal("block touches outer gutter", padding, r)
			}
			if b.Kind == document.TableCell && w.blockAtPoint(r.Center()) != i {
				t.Fatal("table hit lost inset", padding, i)
			}
		}
		last := w.slots[len(w.slots)-1]
		if w.docHeight != last.Y+last.Height+padding.Bottom {
			t.Fatal("bottom inset omitted", w.docHeight, last, padding)
		}
		if w.Measure(layout.Loose(geometry.Size{Width: 320, Height: 2000})).Width > 320 {
			t.Fatal("padding double counted")
		}
	}
	for _, value := range []float32{-1, float32(math.NaN()), float32(math.Inf(1))} {
		w.SetPadding(geometry.UniformInsets(8))
		w.SetPadding(geometry.UniformInsets(value))
		if w.Padding() != (geometry.Insets{}) {
			t.Fatal("invalid padding", value, w.Padding())
		}
	}
	// 非法边独立归零，不清除其他合法边，也不产生 NaN 几何。
	w.SetPadding(geometry.Insets{Left: -1, Top: 9, Right: float32(math.Inf(1)), Bottom: 17})
	if w.Padding() != (geometry.Insets{Top: 9, Bottom: 17}) {
		t.Fatal("非法内边距影响其他边", w.Padding())
	}
}

func TestCenteredContentGeometryAndHit(t *testing.T) {
	previous := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = previous })
	w := New()
	if err := w.SetDocument(paddingDocument(t)); err != nil {
		t.Fatal(err)
	}
	w.SetPadding(geometry.Insets{Left: 20, Right: 40, Top: 12, Bottom: 16})
	w.SetContentMaxWidth(600)
	for _, width := range []float32{1000, 1400, 400, 1000} {
		w.Measure(layout.Loose(geometry.Size{Width: width, Height: 800}))
		w.Arrange(geometry.Rect(0, 0, width, 800))
		left := max(float32(0), (width-600)/2) + 20
		right := max(float32(0), (width-600)/2) + 40
		frame := w.quoteFrames[0]
		if frame.X != left || frame.Width != min(width, 600)-60 || frame.Y != 12 {
			t.Fatal("居中引用框几何错误", width, frame)
		}
		for i, b := range w.blocks {
			r := w.slots[i]
			if r.X < left || r.X+r.Width > width-right+.001 {
				t.Fatal("块越出正文列", width, r)
			}
			if b.Kind == document.TableCell && w.blockAtPoint(r.Center()) != i {
				t.Fatal("居中后表格命中错位", width, i)
			}
		}
	}
	if got := w.measureSize(geometry.Size{Width: layout.Inf}).Width; got != 600 {
		t.Fatal("无限约束未采用正文列宽", got)
	}
	for _, invalid := range []float32{-1, float32(math.NaN()), float32(math.Inf(1))} {
		w.SetContentMaxWidth(600)
		w.SetContentMaxWidth(invalid)
		if w.ContentMaxWidth() != 0 {
			t.Fatal("非法列宽未恢复不限宽", invalid)
		}
	}
	w.Measure(layout.Loose(geometry.Size{Width: 1000, Height: 800}))
	w.Arrange(geometry.Rect(0, 0, 1000, 800))
	if w.quoteFrames[0].X != 20 || w.quoteFrames[0].Width != 940 {
		t.Fatal("取消限宽未恢复全宽", w.quoteFrames[0])
	}
}

func TestCenteredContentReusesLayoutsWhenColumnWidthIsUnchanged(t *testing.T) {
	w, context := viewportEditor(t, 12)
	w.SetPadding(geometry.UniformInsets(32))
	w.SetContentMaxWidth(880)
	w.Arrange(geometry.Rect(0, 0, 1000, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	count, origin := context.created, w.origins[0]
	if count == 0 {
		t.Fatal("没有测量正文")
	}
	w.Arrange(geometry.Rect(0, 0, 1400, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if context.created != count || w.origins[0].X != origin.X+200 {
		t.Fatal("宽窗仅应移动正文位置，不应重复测量", count, context.created, w.origins[0])
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if context.created <= count || w.origins[0].X != 32 {
		t.Fatal("窄窗未重新测量或内边距错误")
	}
}

package richtext

import (
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
)

type testCodeHeader struct{ gui.WidgetBase }

func (h *testCodeHeader) Measure(c layout.Constraint) layout.Measurement {
	return layout.Measured(c.Clamp(geometry.Size{Width: 90, Height: 24}))
}

type testHeaderDelegate struct{ blocks map[gui.Widget]CodeBlockInfo }

func (h *testHeaderDelegate) Setup() gui.Widget                     { return &testCodeHeader{} }
func (h *testHeaderDelegate) Bind(w gui.Widget, info CodeBlockInfo) { h.blocks[w] = info }

func TestCodeHeaderSpaceHitScrollAndRemoval(t *testing.T) {
	beforeApp := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = beforeApp })
	doc, _ := document.New(document.Node{Kind: document.CodeBlock, Info: "go", Text: "one\n"}, document.Node{Kind: document.CodeBlock, Info: "json", Text: "two"})
	w := New()
	_ = w.SetDocument(doc)
	size := geometry.Size{Width: 320, Height: 400}
	w.Measure(layout.Loose(size))
	w.Arrange(geometry.Rectangle{Size: size})
	oldOrigin := w.origins[0]
	delegate := &testHeaderDelegate{blocks: make(map[gui.Widget]CodeBlockInfo)}
	w.SetCodeBlockHeaderDelegate(delegate)
	w.Measure(layout.Loose(size))
	w.Arrange(geometry.Rectangle{Size: size})
	if w.origins[0].Y != oldOrigin.Y+codeHeaderHeight || len(w.Children()) != 2 {
		t.Fatal("headers overlap text or missing children", w.origins, len(w.Children()))
	}
	for id, header := range w.codeHeaders {
		if delegate.blocks[header].Node != id || gui.Pick(w, header.Rect().Center()) != header {
			t.Fatal("header does not own its target/hit", id)
		}
		if header.Rect().Y+header.Rect().Height > w.origins[w.nodeIndex[id]].Y {
			t.Fatal("header overlaps code text")
		}
	}
	w.LayoutVisible(size, geometry.Point{Y: 300})
	if len(w.Children()) != 0 {
		t.Fatal("offscreen header controls were retained")
	}
	w.LayoutVisible(size, geometry.Point{})
	if len(w.Children()) != 2 {
		t.Fatal("visible code headers did not return")
	}
	w.SetCodeBlockHeaderDelegate(nil)
	w.Measure(layout.Loose(size))
	w.ensureLayout(size)
	if len(w.Children()) != 0 || w.origins[0] != oldOrigin {
		t.Fatal("removing optional headers changed default layout")
	}
}

func TestCodeOverlayPreservesGeometryAndFollowsOnlyCaret(t *testing.T) {
	beforeApp := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = beforeApp })
	doc, _ := document.New(document.Node{Text: "body"}, document.Node{Kind: document.CodeBlock, Info: "go", Text: "one"}, document.Node{Kind: document.CodeBlock, Info: "go", Text: "two"}, document.Node{Text: "following paragraph"})
	w := New()
	_ = w.SetDocument(doc)
	size := geometry.Size{Width: 320, Height: 400}
	arrange := func() {
		w.Measure(layout.Loose(size))
		w.Arrange(geometry.Rectangle{Size: size})
	}
	arrange()
	origins := append([]geometry.Point(nil), w.origins...)
	slots := append([]geometry.Rectangle(nil), w.slots...)
	extent := w.ContentSize()
	stable := func() {
		t.Helper()
		if !reflect.DeepEqual(w.origins, origins) || !reflect.DeepEqual(w.slots, slots) || w.ContentSize() != extent {
			t.Fatal("floating control changed code, following paragraph or document extent", w.origins, w.slots, w.ContentSize())
		}
	}
	delegate := &testHeaderDelegate{blocks: make(map[gui.Widget]CodeBlockInfo)}
	w.SetCodeBlockOverlayDelegate(delegate)
	arrange()
	visible := func(want uint64) {
		t.Helper()
		count := 0
		for id, field := range w.codeHeaders {
			if field.Visible() {
				count++
				if id != want || gui.Pick(w, field.Rect().Center()) != field {
					t.Fatal("language control belongs to another code block or loses input", id, want)
				}
			}
		}
		expected := 0
		if want != 0 {
			expected = 1
		}
		if count != expected {
			t.Fatal("wrong number of visible language controls", count, expected)
		}
	}
	visible(0)
	stable()
	for _, index := range []int{1, 2, 1, 3} {
		pos := document.Position{Node: doc.Children[index].ID}
		if err := w.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
			t.Fatal(err)
		}
		// Visibility must follow node identity even when formatting is identical
		// and no StateChanged notification is emitted between the code blocks.
		want := uint64(0)
		if index != 3 {
			want = pos.Node
		}
		visible(want)
		arrange()
		visible(want)
		stable()
	}
	pos := document.Position{Node: doc.Children[1].ID}
	_ = w.SetSelection(document.Selection{Anchor: pos, Caret: pos})
	arrange()
	overlay := w.codeHeaders[pos.Node]
	if overlay.Rect().Height != 22 || overlay.Rect().Y < slots[1].Y+slots[1].Height {
		t.Fatal("overlay overlaps code or is not compact", overlay.Rect())
	}
	w.SetReadOnly(true)
	arrange()
	if delegate.blocks[overlay].Editable {
		t.Fatal("readonly overlay still advertises editing")
	}
	visible(pos.Node)
	stable()
	w.SetCodeBlockOverlayDelegate(nil)
	arrange()
	stable()
	if len(w.Children()) != 0 {
		t.Fatal("removing overlay retained its controls")
	}
}

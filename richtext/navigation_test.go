package richtext

import (
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/platform/typography"
)

func TestHorizontalNavigationKeepsCollapsedWrapSpaces(t *testing.T) {
	for _, text := range []string{"a  b", "a\n\nb"} {
		c := blockCache{text: text}
		c.geom = textedit.NewGeometry(
			[]typography.TextLine{{Length: 3, Height: 20}, {Start: 3, Length: 1, Y: 20, Height: 20}},
			[]typography.TextCluster{
				{Start: 0, Length: 1, Width: 10},
				{Start: 1, Length: 1, X: 10},
				{Start: 2, Length: 1, X: 10},
				{Start: 3, Length: 1, LineIndex: 1, Width: 10},
			}, len(text), 20)
		for _, right := range []bool{false, true} {
			pos, step, end := textedit.Position{}, 1, len(text)
			if !right {
				pos.Offset, step, end = len(text), -1, 0
			}
			for pos.Offset != end {
				next, ok := c.horizontal(pos, right)
				if !ok || next.Offset != pos.Offset+step {
					t.Fatal("a key skipped whitespace or changed only wrap affinity", text, right, pos, next, ok)
				}
				pos = next
			}
			if _, ok := c.horizontal(pos, right); ok {
				t.Fatal("navigation did not leave the block at its boundary")
			}
		}
	}
}

func TestHorizontalNavigationRetainsBidiVisualOrder(t *testing.T) {
	c := blockCache{text: "aאבb"}
	c.geom = textedit.NewGeometry([]typography.TextLine{{Length: len(c.text), Width: 40, Height: 20}}, []typography.TextCluster{
		{Start: 0, Length: 1, Width: 10},
		{Start: 1, Length: 2, X: 20, Width: 10, Direction: typography.TextRightToLeft},
		{Start: 3, Length: 2, X: 10, Width: 10, Direction: typography.TextRightToLeft},
		{Start: 5, Length: 1, X: 30, Width: 10},
	}, len(c.text), 20)
	for _, offset := range []int{0, 1, 3, 5, 6} {
		for _, upstream := range []bool{false, true} {
			for _, right := range []bool{false, true} {
				pos := textedit.Position{Offset: offset, Upstream: upstream}
				want, wok := c.geom.Visual(pos, right)
				got, gok := c.horizontal(pos, right)
				if got != want || gok != wok {
					t.Fatal("bidi navigation no longer follows native visual order", pos, right, got, want)
				}
			}
		}
	}
}

func TestNavigationEdgesRespectPlatformAndModifiers(t *testing.T) {
	for _, tc := range []struct {
		key  events.Key
		mods events.Modifiers
		mac  bool
		want navigationEdge
	}{
		{events.KeyHome, 0, false, lineStart},
		{events.KeyEnd, 0, false, lineEnd},
		{events.KeyHome, events.ModifierControl, false, documentStart},
		{events.KeyEnd, events.ModifierControl, false, documentEnd},
		{events.KeyHome, events.ModifierAlt, false, noNavigationEdge},
		{events.KeyEnd, events.ModifierControl | events.ModifierAlt, false, noNavigationEdge},
		{events.KeyArrowLeft, events.ModifierControl, false, noNavigationEdge},
		{events.KeyHome, 0, true, lineStart},
		{events.KeyEnd, events.ModifierCommand, true, documentEnd},
		{events.KeyArrowLeft, events.ModifierCommand, true, lineStart},
		{events.KeyArrowRight, events.ModifierCommand, true, lineEnd},
		{events.KeyArrowUp, events.ModifierCommand, true, documentStart},
		{events.KeyArrowDown, events.ModifierCommand, true, documentEnd},
		{events.KeyArrowLeft, events.ModifierOption, true, noNavigationEdge},
		{events.KeyArrowDown, events.ModifierCommand | events.ModifierOption, true, noNavigationEdge},
	} {
		for _, shift := range []events.Modifiers{0, events.ModifierShift} {
			event := events.KeyEvent{Key: tc.key, Modifiers: tc.mods | shift}
			if got := keyNavigationEdge(event, tc.mac); got != tc.want {
				t.Fatalf("key=%v mods=%v mac=%v: got %v, want %v", tc.key, event.Modifiers, tc.mac, got, tc.want)
			}
		}
	}
}

func TestUnboundNavigationModifiersLeaveCompositionAlone(t *testing.T) {
	w := New()
	w.preedit = textedit.NewProjection(w.textModel, w.selection)
	w.preedit.Update("pending", 7)
	composition := w.preedit
	for _, event := range []events.KeyEvent{
		{Key: events.KeyHome, Modifiers: events.ModifierAlt},
		{Key: events.KeyEnd, Modifiers: events.ModifierControl | events.ModifierAlt},
		{Key: events.KeyPageUp, Modifiers: events.ModifierControl},
		{Key: events.KeyPageDown, Modifiers: events.ModifierAlt | events.ModifierShift},
	} {
		if w.editingKey(event) || w.preedit != composition || w.selection != (textedit.Selection{}) {
			t.Fatal("unbound navigation consumed the key or changed preedit/selection", event)
		}
	}
}

func TestPageNavigationKeepsHistoryAndBoundsLayoutWork(t *testing.T) {
	w, typography := viewportEditor(t, 8000)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	w.SetReadOnly(true)
	initial, revision := w.Text(), w.Revision()
	for _, start := range []int{0, 4000, 7999} {
		w.moveTo(textedit.Position{Offset: w.blocks[start].Start}, false)
		w.hasDesiredX = false
		w.revealPending = false
		w.LayoutVisible(w.Rect().Size, geometry.Point{Y: w.origins[start].Y})
		for _, down := range []bool{false, true} {
			before, created := w.selection, typography.created
			pos := w.page(down)
			if typography.created-created > 6 {
				t.Fatal("page navigation shaped unrelated rows", typography.created-created)
			}
			if down && pos.Offset <= before.Caret && start < 7999 || !down && pos.Offset >= before.Caret && start > 0 {
				t.Fatal("page navigation did not advance", start, down, before, pos)
			}
			w.moveTo(pos, true)
			if w.selection.Anchor != before.Anchor || !w.hasDesiredX {
				t.Fatal("page navigation lost the selection anchor or horizontal intent")
			}
		}
	}
	if w.Text() != initial || w.Revision() != revision || w.model.CanUndo() || w.model.CanRedo() {
		t.Fatal("readonly navigation changed content or history")
	}
}

// A non-first block exposes accidental mixing of local and global offsets.
func TestWordBackwardsUsesDocumentOffsetExactlyOnce(t *testing.T) {
	w, _ := viewportEditor(t, 1)
	doc, err := document.New(document.Node{Text: "Prefix kept"}, document.Node{Text: "Alpha Beta Gamma "})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	b := w.blocks[1]
	clusters := make([]typography.TextCluster, b.Len())
	for i := range clusters {
		clusters[i] = typography.TextCluster{Start: i, Length: 1, X: float32(i * 8), Width: 8, Height: 24}
	}
	w.caches[1].geom = textedit.NewGeometry([]typography.TextLine{{Length: b.Len(), Height: 24}}, clusters, b.Len(), 24)
	for _, tc := range [][2]int{{17, 11}, {16, 11}, {10, 6}, {5, 0}, {0, 0}} {
		if got := w.wordAdjacent(b.Start+tc[0], false); got != b.Start+tc[1] {
			t.Fatalf("from %d: got %d want %d", tc[0], got, b.Start+tc[1])
		}
	}
}

func TestWordModifierMatchesPlatform(t *testing.T) {
	for _, mac := range []bool{false, true} {
		for _, mods := range []events.Modifiers{0, events.ModifierControl, events.ModifierOption, events.ModifierAltGraph, events.ModifierControl | events.ModifierAlt, events.ModifierCommand} {
			want := mods == events.ModifierControl
			if mac {
				want = mods == events.ModifierOption
			}
			for _, shift := range []events.Modifiers{0, events.ModifierShift} {
				if got := wordKeyModifier(mods|shift, mac); got != want {
					t.Fatalf("mac=%t mods=%v got=%t", mac, mods|shift, got)
				}
			}
		}
	}
}

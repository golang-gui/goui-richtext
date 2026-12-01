package richtext

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
)

func TestClickSequenceCountsAndResets(t *testing.T) {
	var clicks clickSequence
	start := time.Unix(1, 0)
	p := geometry.Point{X: 10, Y: 20}
	for i, want := range []int{1, 2, 3, 1, 2, 3} {
		if got := clicks.press(start.Add(time.Duration(i)*100*time.Millisecond), p); got != want {
			t.Fatalf("press %d: got %d, want %d", i, got, want)
		}
	}
	if got := clicks.press(start.Add(2*time.Second), p); got != 1 {
		t.Fatalf("expired click sequence: %d", got)
	}
	if got := clicks.press(start.Add(2100*time.Millisecond), geometry.Point{X: p.X + clickDistance + 1, Y: p.Y}); got != 1 {
		t.Fatalf("distant click continued sequence: %d", got)
	}
	clicks.reset()
	if got := clicks.press(start.Add(2200*time.Millisecond), p); got != 1 {
		t.Fatalf("reset did not start a new sequence: %d", got)
	}
	if got := clicks.press(start.Add(2100*time.Millisecond), p); got != 1 {
		t.Fatalf("backwards timestamp continued sequence: %d", got)
	}
	clicks.reset()
	_ = clicks.press(start, p)
	if got := clicks.press(start.Add(100*time.Millisecond), geometry.Point{X: p.X + 3, Y: p.Y}); got != 2 {
		t.Fatalf("nearby second click: %d", got)
	}
	if got := clicks.press(start.Add(200*time.Millisecond), geometry.Point{X: p.X + 6, Y: p.Y}); got != 1 {
		t.Fatalf("cumulative movement continued sequence: %d", got)
	}
}

func TestClickSequenceClearsOnGestureCancelAndReset(t *testing.T) {
	w := New()
	start, p := time.Unix(1, 0), geometry.Point{X: 10, Y: 20}
	_ = w.input.clicks.press(start, p)
	w.input.GestureCanceled(gui.GestureInterrupted)
	if got := w.input.clicks.press(start.Add(100*time.Millisecond), p); got != 1 {
		t.Fatalf("canceled gesture retained click sequence: %d", got)
	}
	w.input.Reset()
	if got := w.input.clicks.press(start.Add(200*time.Millisecond), p); got != 1 {
		t.Fatalf("reset retained click sequence: %d", got)
	}
}

func TestTripleClickRangeFollowsDocumentStructure(t *testing.T) {
	doc, err := document.New(
		document.Node{Kind: document.Paragraph, Text: "中文👩‍💻\nsecond visual line", HardBreaks: []int{len("中文👩‍💻")}},
		document.Node{Kind: document.Heading, Level: 2, Text: "heading"},
		document.Node{Kind: document.Quote, Children: []document.Node{{Kind: document.Paragraph, Text: "quote"}, {Kind: document.Paragraph, Text: "other quote"}}},
		document.Node{Kind: document.BulletList, Tight: true, Children: []document.Node{
			{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "list item"}, {Kind: document.BulletList, Tight: true, Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "child"}}}}}}},
			{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "next item"}}},
		}},
		document.Node{Kind: document.CodeBlock, Text: "first α\nsecond β\n\nlast\n"},
		document.Node{Kind: document.Table, Alignments: []document.Alignment{document.AlignDefault, document.AlignDefault}, Children: []document.Node{{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "left cell", Header: true}, {Kind: document.TableCell, Text: "right cell", Header: true}}}}},
		document.Node{Kind: document.HTMLBlock, Text: "<custom>\nbody\n</custom>"},
	)
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		leaf  int
		at    string
		start string
		end   string
	}{
		{0, "second", "", "中文👩‍💻\nsecond visual line"},
		{1, "head", "", "heading"},
		{2, "quote", "", "quote"},
		{4, "list", "", "list item"},
		{5, "child", "", "child"},
		{7, "first", "", "first α"},
		{7, "second", "first α\n", "second β"},
		{7, "last", "first α\nsecond β\n\n", "last"},
		{8, "left", "", "left cell"},
		{9, "right", "", "right cell"},
		{10, "body", "<custom>\n", "body"},
	} {
		leaf := w.projection.Leaves[tc.leaf]
		at := strings.Index(leaf.Node.Text, tc.at)
		if at < 0 {
			t.Fatalf("missing %q in leaf %d", tc.at, tc.leaf)
		}
		want := textedit.Range{Start: leaf.Start + len(tc.start), End: leaf.Start + len(tc.start) + len(tc.end)}
		if got := w.tripleClickRange(leaf.Start + at); got != want {
			t.Errorf("leaf %d at %q: got %+v, want %+v", tc.leaf, tc.at, got, want)
		}
	}
	code := w.projection.Leaves[7]
	blank := code.Start + strings.Index(code.Node.Text, "\n\n") + 1
	if got := w.tripleClickRange(blank); got != (textedit.Range{Start: blank, End: blank}) {
		t.Fatalf("empty code line included another line: %+v", got)
	}
}

func TestTripleClickDragKeepsInitialRange(t *testing.T) {
	rng := textedit.Range{Start: 4, End: 9}
	for _, tc := range []struct {
		offset int
		want   textedit.Selection
	}{
		{2, textedit.Selection{Anchor: 9, Caret: 2}},
		{4, textedit.Selection{Anchor: 4, Caret: 9}},
		{6, textedit.Selection{Anchor: 4, Caret: 9}},
		{9, textedit.Selection{Anchor: 4, Caret: 9}},
		{12, textedit.Selection{Anchor: 4, Caret: 12}},
	} {
		if got := expandParagraphDrag(rng, tc.offset); got != tc.want {
			t.Errorf("drag to %d: got %+v, want %+v", tc.offset, got, tc.want)
		}
	}
}

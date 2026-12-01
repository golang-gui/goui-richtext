package document

import (
	"image/color"
	"reflect"
	"testing"
)

func TestCollapsedFormattingScopeAndHistory(t *testing.T) {
	for _, tc := range []struct {
		name, text      string
		caret, from, to int
	}{
		{"word-end", "Alpha Beta", 10, 6, 10},
		{"word-middle", "Alpha Beta", 2, 0, 5},
		{"left-edge", "Alpha Beta", 5, 0, 5},
		{"right-edge", "Alpha Beta", 6, 6, 10},
		{"combining", "e\u0301clair 中文", 3, 0, 8},
		{"cjk", "Hello 中文", 9, 6, 12},
		{"apostrophe", "don't stop", 3, 0, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := editorFor(t, Node{Kind: Paragraph, Text: tc.text})
			selectLeaf(t, e, 0, tc.caret, tc.caret)
			before, selection := e.Document(), e.Selection()
			must(t, e.Toggle(AttrBold))
			after := e.Document()
			if e.Selection() != selection || !HasAttr(after.Children[0].Spans, tc.from, tc.to, AttrBold) || e.State().Bold != MarkOn {
				t.Fatal("wrong inferred range/caret", after, e.Selection())
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != selection {
				t.Fatal("formatting was not one reversible transaction")
			}
		})
	}
}

func TestCollapsedFormattingRemovesWholeStyleRun(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "One Two Three tail", Spans: []Span{
		{Start: 0, End: 8, Bold: true}, {Start: 8, End: 13, Bold: true, Italic: true},
	}})
	selectLeaf(t, e, 0, 5, 5)
	sel := e.Selection()
	must(t, e.Toggle(AttrBold))
	n := e.Document().Children[0]
	if e.Selection() != sel || HasAttr(n.Spans, 0, 1, AttrBold) || HasAttr(n.Spans, 12, 13, AttrBold) || !HasAttr(n.Spans, 8, 13, AttrItalic) {
		t.Fatal("did not remove whole contiguous style range", n)
	}
	must(t, e.InsertText("New", false))
	if e.Document().Children[0].Text != "One TNewwo Three tail" || e.Marks().Bold {
		t.Fatal("typing inherited the removed style")
	}
}

func TestCollapsedFormattingOnWhitespaceRemainsPending(t *testing.T) {
	for _, text := range []string{"", "Alpha  Beta", " \t "} {
		e := editorFor(t, Node{Kind: Paragraph, Text: text})
		at := 0
		if text == "Alpha  Beta" {
			at = 6
		}
		selectLeaf(t, e, 0, at, at)
		before, rev := e.Document(), e.Revision()
		must(t, e.Toggle(AttrBold))
		if !reflect.DeepEqual(before, e.Document()) || e.Revision() != rev || e.CanUndo() || !e.Marks().Bold {
			t.Fatal("pending formatting modified existing content")
		}
		must(t, e.InsertText("New", false))
		if !HasAttr(e.Document().Children[0].Spans, at, at+3, AttrBold) || !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
			t.Fatal("pending formatting not applied reversibly to input")
		}
	}
}

func TestClearTextFormattingPreservesOtherSemantics(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		e := editorFor(t, Node{Kind: Heading, Level: 2, Alignment: AlignRight, Text: "Alpha link", Spans: []Span{{Start: 0, End: 10, Bold: true, Italic: true, Strike: true, Underline: true, Code: true, Foreground: Color(color.NRGBA{R: 255, A: 255}), Background: Color(color.NRGBA{G: 255, A: 255})}, {Start: 6, End: 10, Link: "/target", LinkTitle: "Title"}, {Start: 0, End: 10, RawHTMLOpen: `<span title="keep">`, RawHTMLClose: "</span>"}}})
		n := e.Projection().Leaves[0].Node
		a, b := Position{n.ID, 2}, Position{n.ID, 8}
		if reverse {
			a, b = b, a
		}
		must(t, e.SetSelection(Selection{a, b}))
		before, sel := e.Document(), e.Selection()
		must(t, e.ClearTextFormatting())
		after := e.Document()
		got := after.Children[0]
		if got.Text != n.Text || got.Kind != Heading || got.Level != 2 || got.Alignment != AlignRight || e.Selection() != sel {
			t.Fatal("changed block or selection", got)
		}
		for _, sp := range got.Spans {
			if sp.Start < 8 && sp.End > 2 && (sp.Bold || sp.Italic || sp.Strike || sp.Underline || sp.Code || sp.Foreground.Set || sp.Background.Set) {
				t.Fatal("visual marks survived", sp)
			}
		}
		if l, ok := e.LinkAt(Position{n.ID, 7}); !ok || l.URL != "/target" || l.Title != "Title" {
			t.Fatal("link removed", l)
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
			t.Fatal("undo")
		}
		if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("redo")
		}
	}
}

func TestClearTextFormattingAtCaretOnlyChangesPendingInput(t *testing.T) {
	e := editorFor(t, Node{Text: "Alpha", Spans: []Span{{Start: 0, End: 5, Bold: true, Underline: true, Link: "/keep"}}})
	n := e.Projection().Leaves[0].Node
	p := Position{n.ID, 2}
	must(t, e.SetSelection(Selection{p, p}))
	before := e.Document()
	must(t, e.ClearTextFormatting())
	if !reflect.DeepEqual(before, e.Document()) || e.CanUndo() || e.Marks().Bold || e.Marks().Underline || !e.Marks().HasLink() {
		t.Fatal("caret clearing touched existing text or link")
	}
	must(t, e.InsertText("X", false))
	sp := e.Document().Children[0].Spans
	if HasAttr(sp, 2, 3, AttrBold) || HasAttr(sp, 2, 3, AttrUnderline) || !HasAttr(sp, 2, 3, AttrLink) {
		t.Fatal("future input", sp)
	}
}

func TestTypingAfterClearingDoesNotInheritRightHandRun(t *testing.T) {
	e := editorFor(t, Node{Text: "Alpha", Spans: []Span{{Start: 0, End: 5, Bold: true, Link: "/keep"}}})
	p := Position{e.Projection().Leaves[0].Node.ID, 2}
	must(t, e.SetSelection(Selection{p, p}))
	must(t, e.ClearTextFormatting())
	for _, text := range []string{"X", "Y", "Z"} {
		must(t, e.InsertText(text, true))
		if e.Marks().Bold {
			t.Fatal("right-hand style became pending")
		}
	}
	n := e.Document().Children[0]
	if n.Text != "AlXYZpha" || HasAttr(n.Spans, 2, 5, AttrBold) || !HasAttr(n.Spans, 2, 5, AttrLink) {
		t.Fatal("continuation changed marks", n)
	}
}

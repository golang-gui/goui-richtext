package document

import (
	"errors"
	"reflect"
	"testing"
)

func TestInsertQuoteAddsLayersAndBackspaceRemovesOne(t *testing.T) {
	content := Node{Kind: Paragraph, Text: "a\tb", Spans: []Span{{Start: 0, End: 1, Bold: true}}}
	e := editorFor(t, paragraph("before"), content, paragraph("after"))
	selectLeaf(t, e, 1, 1, 2)
	before, selection := e.Document(), e.Selection()
	for depth := 1; depth <= 3; depth++ {
		if !e.State().CanInsertQuote {
			t.Fatalf("quote unavailable at depth %d", depth)
		}
		must(t, e.InsertQuote())
		n := e.Document().Children[1]
		for i := 0; i < depth; i++ {
			if n.Kind != Quote || len(n.Children) != 1 {
				t.Fatalf("missing quote level %d: %#v", i, n)
			}
			n = n.Children[0]
		}
		if !reflect.DeepEqual(n, before.Children[1]) || e.Selection() != selection {
			t.Fatal("quote insertion changed content, identity or selection")
		}
		must(t, e.Document().Validate())
	}
	after := e.Document()
	for range 3 {
		if !e.Undo() {
			t.Fatal("quote insertion did not create an undo step")
		}
	}
	if !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
		t.Fatal("undo did not restore the original content and selection")
	}
	for range 3 {
		if !e.Redo() {
			t.Fatal("quote insertion could not be redone")
		}
	}
	if !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("redo did not restore nested quotes")
	}
	selectLeaf(t, e, 1, 0, 0)
	for depth := 2; depth >= 0; depth-- {
		must(t, e.Delete(false))
		n := e.Document().Children[1]
		for range depth {
			if n.Kind != Quote {
				t.Fatal("backspace exited more than one quote")
			}
			n = n.Children[0]
		}
		if !reflect.DeepEqual(n, before.Children[1]) {
			t.Fatal("backspace did not remove one quote or changed content")
		}
	}
}

func TestInsertQuoteWrapsOnlySelectedSiblingBlocks(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "forward", true: "reverse"}[reverse], func(t *testing.T) {
			e := editorFor(t, Node{Kind: Quote, Children: []Node{paragraph("before"), paragraph("one"), paragraph("two"), paragraph("after")}})
			p := e.Projection()
			selection := Selection{Anchor: Position{p.Leaves[1].Node.ID, 1}, Caret: Position{p.Leaves[3].Node.ID, 0}}
			if reverse {
				selection.Anchor, selection.Caret = selection.Caret, selection.Anchor
			}
			must(t, e.SetSelection(selection))
			before := e.Document()
			must(t, e.InsertQuote())
			assertTree(t, e.Document(), Node{Kind: Quote, Children: []Node{paragraph("before"), {Kind: Quote, Children: []Node{paragraph("one"), paragraph("two")}}, paragraph("after")}})
			if e.Selection() != selection || !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
				t.Fatal("wrapping a range changed the selection or could not be undone")
			}
		})
	}
}

func TestInsertQuoteRespectsContainerSelectionBoundaries(t *testing.T) {
	t.Run("partial quote and prose", func(t *testing.T) {
		e := editorFor(t, Node{Kind: Quote, Children: []Node{paragraph("not selected"), paragraph("selected")}}, paragraph("tail"))
		p := e.Projection()
		selection := Selection{Anchor: Position{p.Leaves[1].Node.ID, 0}, Caret: Position{p.Leaves[2].Node.ID, 4}}
		must(t, e.SetSelection(selection))
		before, revision := e.Document(), e.Revision()
		if e.State().CanInsertQuote || !errors.Is(e.InsertQuote(), ErrUnavailable) || e.Revision() != revision || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
			t.Fatal("partial cross-container selection changed unrelated content")
		}
	})
	t.Run("partial list and whole list", func(t *testing.T) {
		list := bullet(item(paragraph("one")), item(paragraph("two")), item(paragraph("three")))
		e := editorFor(t, list)
		p := e.Projection()
		must(t, e.SetSelection(Selection{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[1].Node.ID, 3}}))
		if e.State().CanInsertQuote || !errors.Is(e.InsertQuote(), ErrUnavailable) || e.CanUndo() {
			t.Fatal("partial list items produced an invalid quote")
		}
		must(t, e.SetSelection(Selection{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[2].Node.ID, 5}}))
		if !e.State().CanInsertQuote {
			t.Fatal("whole list cannot be quoted")
		}
		must(t, e.InsertQuote())
		assertTree(t, e.Document(), Node{Kind: Quote, Children: []Node{list}})
	})
	t.Run("one list item", func(t *testing.T) {
		e := editorFor(t, bullet(item(paragraph("one")), item(paragraph("two"))))
		selectLeaf(t, e, 1, 1, 1)
		must(t, e.InsertQuote())
		assertTree(t, e.Document(), bullet(item(paragraph("one")), item(Node{Kind: Quote, Children: []Node{paragraph("two")}})))
	})
	t.Run("table cell", func(t *testing.T) {
		e := editorFor(t, paragraph(""))
		must(t, e.InsertTable(2, 2))
		before, revision := e.Document(), e.Revision()
		if e.State().CanInsertQuote || !errors.Is(e.InsertQuote(), ErrUnavailable) || e.Revision() != revision || !reflect.DeepEqual(e.Document(), before) {
			t.Fatal("table cell accepted a quote")
		}
	})
}

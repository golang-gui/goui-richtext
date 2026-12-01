package document

import (
	"errors"
	"testing"
)

func TestStateDistinguishesMixedMarksAndPendingFormatting(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "ab中文", Spans: []Span{{Start: 0, End: 2, Bold: true}, {Start: 0, End: 8, Italic: true}}})
	selectLeaf(t, e, 0, 0, 8)
	s := e.State()
	if s.Bold != MarkMixed || s.Italic != MarkOn || s.Code != MarkOff || !s.CanFormat {
		t.Fatal("selected formatting summary", s)
	}
	must(t, e.Toggle(AttrBold))
	if e.State().Bold != MarkOn || !e.State().CanUndo {
		t.Fatal("mixed formatting did not become uniformly applied")
	}
	if !e.Undo() || e.State().Bold != MarkMixed || !e.State().CanRedo {
		t.Fatal("undo did not restore mixed formatting")
	}
	selectLeaf(t, e, 0, 8, 8)
	rev := e.Revision()
	must(t, e.Toggle(AttrCode))
	s = e.State()
	if s.Code != MarkOn || s.Bold != MarkOff || s.Italic != MarkOff || e.Revision() != rev+1 || !e.CanUndo() || !HasAttr(e.Document().Children[0].Spans, 0, 8, AttrCode) {
		t.Fatal("word formatting did not update content/history or kept conflicting marks", s)
	}
}

func TestStateBlockEndpointsContainersAndUnavailableFormatting(t *testing.T) {
	e := editorFor(t,
		Node{Kind: Quote, Children: []Node{{Kind: Heading, Level: 2, Text: "title"}, {Kind: Paragraph, Text: "body"}}},
		Node{Kind: CodeBlock, Text: "literal"})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[1].Node.ID, 0}}))
	s := e.State()
	if s.Block != Heading || s.Level != 2 || s.BlockMixed || s.Quote != MarkOn {
		t.Fatal("endpoint at next block included it", s)
	}
	must(t, e.SetBlock(Heading, 3))
	if e.Document().Children[0].Children[1].Kind != Paragraph {
		t.Fatal("block command formatted excluded endpoint")
	}
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 7}}))
	s = e.State()
	if !s.BlockMixed || s.Quote != MarkMixed || !s.CanFormat {
		t.Fatal("cross-container block summary", s)
	}
	selectLeaf(t, e, 2, 2, 2)
	before := e.State()
	if before.CanFormat || !errors.Is(e.Toggle(AttrBold), ErrUnavailable) || e.State() != before {
		t.Fatal("code block accepted pending inline formatting")
	}
}

func TestStateEmptyBlocksAndExcludedStructuralSeparators(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph}, Node{Kind: Rule}, Node{Kind: Paragraph, Text: "bold", Spans: []Span{{Start: 0, End: 4, Bold: true}}})
	if !e.State().CanFormat || e.State().Bold != MarkOff {
		t.Fatal("empty paragraph cannot set pending formatting")
	}
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 4}}))
	if e.State().Bold != MarkOn || !e.State().BlockMixed {
		t.Fatal("empty blocks or separators affected inline coverage")
	}
	selectLeaf(t, e, 1, 0, 0)
	if e.State().CanFormat {
		t.Fatal("rule permits inline formatting")
	}
}

func TestInlineCodeStateAndToggleIgnoreLineBreaks(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "a\nb", HardBreaks: []int{1}})
	selectLeaf(t, e, 0, 0, 3)
	must(t, e.Toggle(AttrCode))
	if e.State().Code != MarkOn || !e.Marks().Code {
		t.Fatal("inline-code runs separated by a line break appeared mixed")
	}
	must(t, e.Toggle(AttrCode))
	if e.State().Code != MarkOff || len(e.Document().Children[0].Spans) != 0 {
		t.Fatal("second inline-code toggle did not remove all selected runs")
	}
	if !e.Undo() || e.State().Code != MarkOn {
		t.Fatal("undo did not restore inline-code runs")
	}
	selectLeaf(t, e, 0, 1, 2)
	if e.State().Code != MarkOff || e.Marks().Code {
		t.Fatal("a line break alone was reported as inline code")
	}
}

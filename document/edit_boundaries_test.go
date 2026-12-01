package document

import (
	"reflect"
	"slices"
	"testing"
)

func TestLiteralSelectionRetainsUnselectedRichSuffix(t *testing.T) {
	for _, kind := range []Kind{CodeBlock, HTMLBlock} {
		for _, text := range []string{"", "X", "\n"} {
			for _, reverse := range []bool{false, true} {
				e := editorFor(t, Node{Kind: kind, Text: "code\n"}, Node{Text: "text " + ObjectText + " after", Inlines: []Inline{{Offset: 5, Kind: ImageInline, Source: "/keep", Text: "alt"}}}, paragraph("last"))
				before := e.Document()
				leaves := e.Projection().Leaves
				a, b := Position{leaves[0].Node.ID, 2}, Position{leaves[1].Node.ID, 2}
				if reverse {
					a, b = b, a
				}
				selection := Selection{a, b}
				must(t, e.SetSelection(selection))
				must(t, e.InsertText(text, false))
				after := e.Document()
				if len(after.Children) != 3 || after.Children[0].Kind != kind || after.Children[0].Text != "co"+text || after.Children[1].Text != "xt "+ObjectText+" after" || after.Children[1].Inlines[0].Offset != 3 || !reflect.DeepEqual(after.Children[2], before.Children[2]) {
					t.Fatal("mixed replacement lost unselected content", after)
				}
				if e.Selection().Caret != (Position{leaves[0].Node.ID, 2 + len(text)}) {
					t.Fatal("wrong replacement caret", e.Selection())
				}
				if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
					t.Fatal("mixed undo")
				}
				if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
					t.Fatal("mixed redo")
				}
			}
		}
	}
}

func TestCrossTableDeletionRemovesCompleteOrdinaryBlocks(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("a")), item(paragraph("b"))), Node{Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "h"}}}, {Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "12"}}}, {Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "34"}}}}}, paragraph("after"))
	before := e.Document()
	ls := e.Projection().Leaves
	selection := Selection{Position{ls[0].Node.ID, 1}, Position{ls[3].Node.ID, 1}}
	must(t, e.SetSelection(selection))
	must(t, e.Delete(false))
	after := e.Document()
	if len(after.Children[0].Children) != 1 || after.Children[0].Children[0].Children[0].Text != "a" || after.Children[1].Children[0].Children[0].Text != "" || after.Children[1].Children[1].Children[0].Text != "2" || after.Children[1].Children[2].Children[0].Text != "34" || !reflect.DeepEqual(after.Children[2], before.Children[2]) {
		t.Fatal("cross-table deletion changed unselected content", after)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("cross-table history")
	}
}

func TestReplacingCoveredTableKeepsInsertedInline(t *testing.T) {
	e := editorFor(t, selectionTable(), paragraph("after"))
	before := e.Document()
	ls := e.Projection().Leaves
	selection := Selection{Position{ls[0].Node.ID, 0}, Position{ls[len(ls)-1].Node.ID, 0}}
	must(t, e.SetSelection(selection))
	if !e.State().CanInsertInline {
		t.Fatal("inline insertion unavailable")
	}
	must(t, e.InsertInline(Inline{Kind: ImageInline, Source: "/keep", Text: "alt"}))
	after := e.Document()
	if len(after.Children) != 2 || after.Children[0].Kind != Paragraph || after.Children[0].Text != ObjectText || len(after.Children[0].Inlines) != 1 || !reflect.DeepEqual(after.Children[1], before.Children[1]) {
		t.Fatal("table replacement lost insertion", after)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("table replacement history")
	}
}

func TestHalfOpenBlockInsertionBeforeUnselectedTable(t *testing.T) {
	for _, table := range []bool{false, true} {
		e := editorFor(t, paragraph("selected"), selectionTable())
		before := e.Document()
		ls := e.Projection().Leaves
		must(t, e.SetSelection(Selection{Position{ls[0].Node.ID, 0}, Position{ls[1].Node.ID, 0}}))
		if table {
			must(t, e.InsertTable(2, 2))
		} else {
			must(t, e.InsertRule())
		}
		after := e.Document()
		if !reflect.DeepEqual(after.Children[len(after.Children)-1], before.Children[1]) {
			t.Fatal("insertion changed the unselected table", after)
		}
		must(t, after.Validate())
	}
}

func TestDeletingParentContentRetainsEditableListParent(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("parent"), bullet(item(paragraph("child"))))))
	before := e.Document()
	leaves := before.Project().Leaves
	selection := Selection{Anchor: Position{Node: leaves[0].Node.ID}, Caret: Position{Node: leaves[1].Node.ID}}
	must(t, e.SetSelection(selection))
	must(t, e.Delete(false))
	after := e.Document()
	children := after.Children[0].Children[0].Children
	if len(children) != 2 || children[0].Kind != Paragraph || children[0].Text != "" || !children[1].Kind.IsList() || children[1].Children[0].Children[0].ID != leaves[1].Node.ID {
		t.Fatal("missing editable parent", after)
	}
	reimported, err := New(after.Children...)
	if err != nil || !reflect.DeepEqual(reimported, after) {
		t.Fatal("import changed edited structure", err)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
		t.Fatal("undo lost parent")
	}
	if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("redo lost editable parent")
	}
}

func TestDeleteCompleteBlocksRetainsUnselectedRightBlock(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		for _, forward := range []bool{false, true} {
			for _, right := range []Node{
				{Kind: Paragraph, Text: "keep", Spans: []Span{{Start: 0, End: 4, Bold: true}}},
				{Kind: Heading, Level: 3, Text: "keep", Alignment: AlignRight},
				{Kind: Quote, Children: []Node{paragraph("keep")}},
				bullet(item(paragraph("keep")), item(paragraph("also keep"))),
			} {
				e := editorFor(t, paragraph("before"), bullet(item(paragraph("selected"))), right)
				before := e.Document()
				leaves := before.Project().Leaves
				a, b := Position{Node: leaves[1].Node.ID}, Position{Node: leaves[2].Node.ID}
				if reverse {
					a, b = b, a
				}
				selection := Selection{a, b}
				must(t, e.SetSelection(selection))
				must(t, e.Delete(forward))
				want := Document{Children: []Node{before.Children[0], before.Children[2]}}
				pos := Position{Node: leaves[2].Node.ID}
				if !reflect.DeepEqual(e.Document(), want) || e.Selection() != (Selection{pos, pos}) {
					t.Fatal("deletion changed the unselected block or its container", e.Document(), e.Selection())
				}
				if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
					t.Fatal("undo lost the selected blocks or original selection")
				}
				if !e.Redo() || !reflect.DeepEqual(e.Document(), want) || e.Selection() != (Selection{pos, pos}) {
					t.Fatal("redo lost the retained block or caret")
				}
			}
		}
	}
}

func TestRootEndSplitMatchesStructuralHistory(t *testing.T) {
	for _, first := range []Node{
		{Kind: Paragraph, Text: "plain"},
		{Kind: Heading, Level: 2, Text: "中文X", Alignment: AlignCenter, Spans: []Span{{Start: 0, End: 6, Bold: true}}},
		{Kind: Paragraph, Text: "line\n" + ObjectText + "tail", HardBreaks: []int{4}, Inlines: []Inline{{Offset: 5, Kind: ImageInline, Source: "image.png"}}},
	} {
		doc, err := New(first, Node{Kind: Quote, Children: []Node{{Text: "unmodified"}}}, Node{Text: "last"})
		if err != nil {
			t.Fatal(err)
		}
		fast, _ := NewEditor(doc)
		ordinary, _ := NewEditor(doc)
		pos := Position{Node: doc.Children[0].ID, Offset: len(doc.Children[0].Text)}
		for _, editor := range []*Editor{fast, ordinary} {
			if err := editor.SetSelection(Selection{Anchor: pos, Caret: pos}); err != nil {
				t.Fatal(err)
			}
		}
		if err := fast.Split(); err != nil {
			t.Fatal(err)
		}
		// Exercise the established full-copy structural transaction as an
		// independent reference for the optimized top-level case.
		err = ordinary.change(false, func(d *Document, sel *Selection) error {
			p := d.Project()
			leaf := p.Leaves[findLeaf(p, sel.Caret.Node)]
			left, right := splitNode(leaf.Node, sel.Caret.Offset, ordinary.id())
			right.Alignment = AlignDefault
			at := leaf.Path[0]
			d.Children = slices.Replace(d.Children, at, at+1, left, right)
			selection := Position{Node: right.ID}
			*sel = Selection{Anchor: selection, Caret: selection}
			return nil
		})
		if err != nil || !reflect.DeepEqual(fast.Document(), ordinary.Document()) || fast.Selection() != ordinary.Selection() {
			t.Fatal("split changed document or selection", first, err)
		}
		for _, redo := range []bool{false, true} {
			var a, b bool
			if redo {
				a, b = fast.Redo(), ordinary.Redo()
			} else {
				a, b = fast.Undo(), ordinary.Undo()
			}
			if !a || !b || !reflect.DeepEqual(fast.Document(), ordinary.Document()) || fast.Selection() != ordinary.Selection() {
				t.Fatal("split changed undo or redo", first, redo)
			}
		}
		external := fast.Document()
		external.Children[2].Children[0].Text = "changed"
		if fast.Document().Children[2].Children[0].Text != "unmodified" {
			t.Fatal("public snapshot aliases the structural history")
		}
	}
}

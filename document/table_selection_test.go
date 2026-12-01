package document

import (
	"reflect"
	"testing"
)

func selectionTable() Node {
	return Node{Kind: Table, Alignments: []Alignment{AlignLeft, AlignRight}, Children: []Node{
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "head"}, {Kind: TableCell, Header: true}}},
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "body"}, {Kind: TableCell, Text: "end"}}},
	}}
}
func TestDeleteWholeTablePreservesNeighborsAndHistory(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "before", Spans: []Span{{Start: 0, End: 6, Bold: true}}}, selectionTable(), Node{Kind: Paragraph, Text: "after"})
	original := e.Document()
	table := original.Children[1]
	pos := Position{Node: table.Children[1].Children[0].ID, Offset: 2}
	must(t, e.SetSelection(Selection{pos, pos}))
	rev := e.Revision()
	must(t, e.DeleteTable(table.ID))
	if e.Revision() != rev+1 || len(e.Document().Children) != 2 || !reflect.DeepEqual(e.Document().Children[0], original.Children[0]) || !reflect.DeepEqual(e.Document().Children[1], original.Children[2]) {
		t.Fatal("whole table delete changed neighbors")
	}
	if e.Selection().Caret.Node != original.Children[2].ID || e.Selection().Caret.Offset != 0 {
		t.Fatal("wrong deletion landing", e.Selection())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), original) || e.Selection() != (Selection{pos, pos}) {
		t.Fatal("undo lost table formatting or selection")
	}
	if !e.Redo() || len(e.Document().Children) != 2 {
		t.Fatal("redo failed")
	}
	before := e.Document()
	rev = e.Revision()
	if e.DeleteTable(table.ID) != ErrUnavailable || e.Revision() != rev || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("stale table deletion changed document")
	}
}
func TestWholeTableBoundaryQueries(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "before"}, selectionTable(), Node{Kind: Paragraph, Text: "after"})
	p := e.Projection()
	id := e.Document().Children[1].ID
	for _, tc := range []struct {
		leaf, offset  int
		forward, want bool
	}{
		{0, 6, true, true}, {0, 5, true, false}, {5, 0, false, true}, {5, 1, false, false},
		{1, 0, false, true}, {4, 3, true, true}, {1, 4, true, false}, {2, 0, false, false}, {3, 0, false, false}, {4, 2, true, false},
	} {
		pos := Position{p.Leaves[tc.leaf].Node.ID, tc.offset}
		must(t, e.SetSelection(Selection{pos, pos}))
		got := e.TableAtBoundary(tc.forward)
		if (got == id) != tc.want {
			t.Fatalf("boundary %+v got=%v", tc, got)
		}
	}
	sel, ok := e.TableSelection(id)
	if !ok || sel.Anchor.Node != p.Leaves[1].Node.ID || sel.Caret.Node != p.Leaves[4].Node.ID {
		t.Fatal("table range")
	}
	must(t, e.SetSelection(sel))
	if e.CurrentTable() != id || e.TableAtBoundary(true) != 0 {
		t.Fatal("selected text treated as boundary")
	}
}
func TestCrossedTablesAreDeletedButCellSelectionsKeepGrid(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "before"}, selectionTable(), Node{Kind: Paragraph, Text: "between"}, selectionTable(), Node{Kind: Paragraph, Text: "after"})
	original := e.Document()
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 3}, Position{p.Leaves[len(p.Leaves)-1].Node.ID, 2}}))
	if len(e.FullySelectedTables()) != 2 {
		t.Fatal("crossed tables not selected")
	}
	must(t, e.Delete(true))
	must(t, e.Document().Validate())
	if len(e.Document().Children) != 2 || e.Document().Children[0].Text != "bef" || e.Document().Children[1].Text != "ter" {
		t.Fatal("crossed table deletion", e.Document())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), original) {
		t.Fatal("crossed delete undo")
	}
	table := original.Children[1]
	sel, _ := e.TableSelection(table.ID)
	must(t, e.SetSelection(sel))
	if len(e.FullySelectedTables()) != 0 {
		t.Fatal("cell text range became structural selection")
	}
	must(t, e.Delete(false))
	if e.Document().Children[1].Kind != Table || e.Document().Children[1].Children[0].Children[0].Text != "" {
		t.Fatal("text selection removed grid")
	}
}
func TestDeleteOnlyTableLeavesValidParagraph(t *testing.T) {
	table := Node{Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true}}}}}
	for _, nested := range []bool{false, true} {
		node := table
		if nested {
			node = Node{Kind: Quote, Children: []Node{table}}
		}
		e := editorFor(t, node)
		before := e.Document()
		id := e.CurrentTable()
		sel, ok := e.TableSelection(id)
		if !ok || !sel.Empty() {
			t.Fatal("empty one-cell structural target")
		}
		must(t, e.DeleteTable(id))
		must(t, e.Document().Validate())
		got := e.Document().Children[0]
		if nested {
			if got.Kind != Quote {
				t.Fatal("removed container")
			}
			got = got.Children[0]
		}
		if got.Kind != Paragraph || e.Selection().Caret.Node != got.ID {
			t.Fatal("missing paragraph landing")
		}
		if !e.Undo() || !reflect.DeepEqual(before, e.Document()) {
			t.Fatal("only table undo")
		}
	}
}

func TestOneCellTextSelectionDoesNotClaimStructuralCoverage(t *testing.T) {
	e := editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "text", Header: true}}}}})
	sel, _ := e.TableSelection(e.CurrentTable())
	must(t, e.SetSelection(sel))
	if len(e.FullySelectedTables()) != 0 {
		t.Fatal("one-cell text selection falsely advertised structural deletion")
	}
	must(t, e.Delete(true))
	if e.Document().Children[0].Kind != Table || e.Document().Children[0].Children[0].Children[0].Text != "" {
		t.Fatal("ordinary cell text selection removed table")
	}
}

package document

import (
	"errors"
	"reflect"
	"testing"
)

func TestTableCommandsMaintainGridAndAtomicHistory(t *testing.T) {
	d, _ := New(Node{Kind: Paragraph, Text: "before after"})
	e, _ := NewEditor(d)
	p := e.Projection()
	pos := p.Position(7)
	_ = e.SetSelection(Selection{pos, pos})
	if err := e.InsertTable(2, 2); err != nil {
		t.Fatal(err)
	}
	initial := e.Document()
	if initial.Children[0].Text != "before " || initial.Children[1].Kind != Table || initial.Children[2].Text != "after" {
		t.Fatal(initial)
	}
	if err := e.InsertText("head", false); err != nil {
		t.Fatal(err)
	}
	if err := e.MoveTableCell(true); err != nil {
		t.Fatal(err)
	}
	if e.Selection().Caret.Node != initial.Children[1].Children[0].Children[1].ID {
		t.Fatal("Tab failed")
	}
	if err := e.SetColumnAlignment(AlignRight); err != nil {
		t.Fatal(err)
	}
	before := e.Document()
	if err := e.InsertTableColumn(true); err != nil {
		t.Fatal(err)
	}
	table := e.Document().Children[1]
	if len(table.Alignments) != 3 || len(table.Children[1].Children) != 3 {
		t.Fatal(table)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("column insertion not atomic")
	}
	if err := e.DeleteTableRow(); !errors.Is(err, ErrUnavailable) {
		t.Fatal("header deletion allowed", err)
	}
	if err := e.InsertTableRow(true); err != nil {
		t.Fatal(err)
	}
	if len(e.Document().Children[1].Children) != 3 {
		t.Fatal("row not inserted")
	}
	if err := e.DeleteTableRow(); err != nil {
		t.Fatal(err)
	}
	if len(e.Document().Children[1].Children) != 2 {
		t.Fatal("row not deleted")
	}
	table = e.Document().Children[1]
	last := table.Children[len(table.Children)-1].Children[1]
	pos = Position{last.ID, 0}
	_ = e.SetSelection(Selection{pos, pos})
	before = e.Document()
	if err := e.MoveTableCell(true); err != nil {
		t.Fatal(err)
	}
	if len(e.Document().Children[1].Children) != 3 {
		t.Fatal("final Tab did not append row")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("final Tab history")
	}
}
func TestTableCrossCellReplacementAndBoundaryDeletion(t *testing.T) {
	e, _ := NewEditor(Document{})
	_ = e.InsertTable(2, 2)
	table := e.Document().Children[0]
	a, b := table.Children[0].Children[0], table.Children[1].Children[1]
	_ = e.InsertText("head", false)
	pos := Position{b.ID, 0}
	_ = e.SetSelection(Selection{pos, pos})
	_ = e.InsertText("tail", false)
	_ = e.SetSelection(Selection{Position{a.ID, 2}, Position{b.ID, 2}})
	before := e.Document()
	if err := e.InsertText("replacement", false); err != nil {
		t.Fatal(err)
	}
	table = e.Document().Children[0]
	if table.Children[0].Children[0].Text != "hereplacement" || table.Children[1].Children[1].Text != "il" {
		t.Fatal(table)
	}
	if err := e.Document().Validate(); err != nil {
		t.Fatal(err)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("cross-cell undo")
	}
	pos = Position{a.ID, len(a.Text)}
	pos.Offset = 0
	_ = e.SetSelection(Selection{pos, pos})
	before = e.Document()
	if err := e.Delete(false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("boundary delete broke table")
	}
	p := e.Projection()
	_ = e.SetSelection(Selection{p.Position(0), p.Position(len(p.Text))})
	if err := e.InsertText("replaced all", false); err != nil {
		t.Fatal(err)
	}
	if len(e.Document().Children) != 2 || e.Document().Children[0].Kind != Table || e.Document().Children[0].Children[0].Children[0].Text != "replaced all" {
		t.Fatal("whole document text replacement did not retain the table grid")
	}
}

func TestTableCommandAvailability(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "outside"})
	unavailable := func() {
		t.Helper()
		s := e.State()
		if s.CanInsertTableRowBefore || s.CanInsertTableRowAfter || s.CanDeleteTableRow || s.CanInsertTableColumn || s.CanDeleteTableColumn || s.CanAlignTableColumn {
			t.Fatal("table commands enabled outside one cell", s)
		}
	}
	unavailable()
	must(t, e.InsertTable(2, 2))
	s := e.State()
	if !s.InTable || s.CanInsertTableRowBefore || s.CanDeleteTableRow || !s.CanInsertTableRowAfter || !s.CanInsertTableColumn || !s.CanDeleteTableColumn || !s.CanAlignTableColumn {
		t.Fatal("header availability", s)
	}
	must(t, e.MoveTableCell(true))
	must(t, e.MoveTableCell(true))
	s = e.State()
	if !s.CanInsertTableRowBefore || !s.CanDeleteTableRow {
		t.Fatal("body availability", s)
	}
	must(t, e.SetColumnAlignment(AlignCenter))
	if e.State().TableColumnAlignment != AlignCenter {
		t.Fatal("column alignment missing")
	}
	must(t, e.DeleteTableColumn())
	if e.State().CanDeleteTableColumn {
		t.Fatal("last column deletable")
	}
	must(t, e.DeleteTableRow())
	if e.State().CanDeleteTableRow || e.State().CanInsertTableRowBefore {
		t.Fatal("last header row deletable")
	}
	if !e.Undo() || !e.State().CanDeleteTableRow {
		t.Fatal("undo did not restore availability")
	}
	leaves := e.Projection().Leaves
	must(t, e.SetSelection(Selection{Anchor: Position{Node: leaves[1].Node.ID}, Caret: Position{Node: leaves[0].Node.ID}}))
	unavailable()
	// HTML permits headerless and mixed-header rows. Only a complete first
	// header row is protected; the last remaining row is always protected.
	for _, headers := range [][]bool{{false, false}, {true, false}, {true, true}} {
		e = editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignDefault, AlignDefault}, Children: []Node{
			{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: headers[0]}, {Kind: TableCell, Header: headers[1]}}},
			{Kind: TableRow, Children: []Node{{Kind: TableCell}, {Kind: TableCell}}},
		}})
		s = e.State()
		protected := headers[0] && headers[1]
		if s.CanInsertTableRowBefore == protected || s.CanDeleteTableRow == protected {
			t.Fatal("HTML header availability", headers, s)
		}
		if !protected {
			must(t, e.DeleteTableRow())
			if e.State().CanDeleteTableRow || !e.State().CanInsertTableRowBefore {
				t.Fatal("last headerless row availability")
			}
		}
	}
}

func TestTableTabSelectsDestinationWithoutEditing(t *testing.T) {
	e := editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignDefault, AlignDefault}, Children: []Node{
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "Head"}, {Kind: TableCell, Header: true, Text: "Other"}}},
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "Alpha"}, {Kind: TableCell, Text: "Bravo"}}},
	}})
	selectLeaf(t, e, 3, 5, 5)
	revision := e.Revision()
	must(t, e.MoveTableCell(false))
	cell := e.Projection().Leaves[2].Node
	if e.Selection() != (Selection{Position{cell.ID, 0}, Position{cell.ID, 5}}) || e.CanUndo() || e.Revision() != revision {
		t.Fatal("Shift+Tab did not select the previous cell without history", e.Selection())
	}
	must(t, e.InsertText("New", false))
	if e.Projection().Leaves[2].Node.Text != "New" || e.Projection().Leaves[3].Node.Text != "Bravo" {
		t.Fatal("typing did not replace only the target cell")
	}
	must(t, e.MoveTableCell(true))
	cell = e.Projection().Leaves[3].Node
	if e.Selection() != (Selection{Position{cell.ID, 0}, Position{cell.ID, 5}}) {
		t.Fatal("Tab did not select the next cell", e.Selection())
	}
}

func TestTabAtLastCellCreatesOneRowAndStartsAtFirstColumn(t *testing.T) {
	e := editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignDefault, AlignRight}, Children: []Node{
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "H"}, {Kind: TableCell, Header: true, Text: "K"}}},
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "A"}, {Kind: TableCell, Text: "B"}}},
	}})
	selectLeaf(t, e, 3, 1, 1)
	before := e.Document()
	sel := e.Selection()
	must(t, e.MoveTableCell(true))
	after := e.Document()
	first := after.Children[0].Children[2].Children[0]
	if len(after.Children[0].Children) != 3 || e.Selection() != (Selection{Position{Node: first.ID}, Position{Node: first.ID}}) {
		t.Fatal("new row did not start at first column", e.Selection())
	}
	if !e.Undo() || e.Selection() != sel || !reflect.DeepEqual(before, e.Document()) || !e.Redo() || e.Selection().Caret.Node != first.ID {
		t.Fatal("new row history")
	}
}

func TestTableEnterNavigatesAndExits(t *testing.T) {
	table := Node{Kind: Table, Alignments: []Alignment{AlignDefault, AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "A"}, {Kind: TableCell, Header: true, Text: "B"}}}, {Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "C"}, {Kind: TableCell, Text: "D"}}}}}
	for _, nested := range []bool{false, true} {
		nodes := []Node{table}
		if nested {
			nodes = []Node{{Kind: Quote, Children: nodes}}
		}
		e := editorFor(t, nodes...)
		selectLeaf(t, e, 1, 1, 1)
		before := e.Document()
		must(t, e.EnterTable())
		cell := e.Projection().Leaves[3].Node
		if e.Selection() != (Selection{Position{cell.ID, 0}, Position{cell.ID, 1}}) || e.Revision() != 0 || e.CanUndo() || !reflect.DeepEqual(e.Document(), before) {
			t.Fatal("Enter did not select the next row in the same column")
		}
		selected := e.Selection()
		must(t, e.EnterTable())
		after := e.Document()
		leaves := after.Project().Leaves
		if len(leaves) != 5 || leaves[4].Node.Kind != Paragraph || e.Selection().Caret.Node != leaves[4].Node.ID {
			t.Fatal("last-row Enter did not exit table", after)
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selected || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("table exit history changed the grid")
		}
		revision := e.Revision()
		selectLeaf(t, e, 3, 1, 1)
		must(t, e.EnterTable())
		if e.Revision() != revision || len(e.Projection().Leaves) != 5 {
			t.Fatal("existing paragraph was not reused")
		}
	}
}

func TestTabNavigatesCrossCellTextSelection(t *testing.T) {
	for _, endpoints := range [][2]int{{2, 3}, {3, 2}, {2, 4}, {4, 2}, {0, 2}, {2, 0}} {
		for _, forward := range []bool{false, true} {
			e := editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignDefault, AlignDefault}, Children: []Node{
				{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "Heading"}, {Kind: TableCell, Header: true, Text: "Other"}}},
				{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "Alpha"}, {Kind: TableCell, Text: "Bravo"}}},
			}}, Node{Kind: Paragraph, Text: "Tail"})
			p := e.Projection()
			sel := Selection{Anchor: Position{Node: p.Leaves[endpoints[0]].Node.ID, Offset: 2}, Caret: Position{Node: p.Leaves[endpoints[1]].Node.ID, Offset: 3}}
			must(t, e.SetSelection(sel))
			before, revision := e.Document(), e.Revision()
			want := sel
			target := -1
			if endpoints[0] < 4 && endpoints[1] < 4 {
				if !forward && min(endpoints[0], endpoints[1]) > 0 {
					target = min(endpoints[0], endpoints[1]) - 1
				} else if forward && max(endpoints[0], endpoints[1]) < 3 {
					target = max(endpoints[0], endpoints[1]) + 1
				}
			}
			if target >= 0 {
				n := p.Leaves[target].Node
				want = Selection{Anchor: Position{Node: n.ID}, Caret: Position{Node: n.ID, Offset: len(n.Text)}}
			}
			must(t, e.MoveTableCell(forward))
			if e.Selection() != want || !reflect.DeepEqual(before, e.Document()) || e.Revision() != revision || e.CanUndo() {
				t.Fatal("Tab changed content/history or chose the wrong range edge", endpoints, forward, e.Selection())
			}
		}
	}
}

func TestTableTSVQuotedCellsExpansionAndAtomicHistory(t *testing.T) {
	e := editorFor(t, Node{Kind: Table, Alignments: []Alignment{AlignLeft, AlignRight}, Children: []Node{
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "H"}, {Kind: TableCell, Header: true, Text: "K"}}},
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "Keep"}, {Kind: TableCell, Text: "Replace"}}},
		{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: ObjectText, Inlines: []Inline{{Kind: ImageInline, Source: "keep.png", Text: "alt"}}}, {Kind: TableCell, Text: "Other"}}},
	}})
	selectLeaf(t, e, 3, 2, 2)
	before, sel := e.Document(), e.Selection()
	must(t, e.PasteText("One\tTwo\r\n\"Three\tInside\"\t\"Line1\nLine2\"\r\n\tSix\r\n"))
	table := e.Document().Children[0]
	if len(table.Alignments) != 3 || len(table.Children) != 4 || table.Children[1].Children[0].Text != "Keep" || table.Children[2].Children[0].Inlines[0].Source != "keep.png" || table.Children[1].Children[1].Text != "One" || table.Children[2].Children[1].Text != "Three\tInside" || table.Children[2].Children[2].Text != "Line1\nLine2" || len(table.Children[2].Children[2].HardBreaks) != 1 || table.Children[3].Children[1].Text != "" || table.Children[3].Children[2].Text != "Six" || !table.Children[0].Children[2].Header {
		t.Fatal(table)
	}
	after := e.Document()
	if !e.Undo() || e.CanUndo() || !reflect.DeepEqual(before, e.Document()) || e.Selection() != sel || !e.Redo() || !reflect.DeepEqual(after, e.Document()) {
		t.Fatal("TSV history")
	}
}

func TestTableClipboardRoundTripPreservesEmptyAndQuotedFields(t *testing.T) {
	e := editorFor(t, Node{Text: ""})
	must(t, e.InsertTable(2, 2))
	must(t, e.PasteText("Head\tOther\n\"Line1\nLine2\"\t\"a\"\"b\"\n"))
	p := e.Projection()
	clip := p.ClipboardText(0, p.Leaves[3].End)
	if clip != "Head\tOther\n\"Line1\nLine2\"\t\"a\"\"b\"" {
		t.Fatal(clip)
	}
	other := editorFor(t, Node{Text: ""})
	must(t, other.InsertTable(1, 1))
	must(t, other.PasteText(clip))
	if !reflect.DeepEqual(e.Document().Children[0].Alignments, other.Document().Children[0].Alignments) || other.Projection().Text != e.Projection().Text {
		t.Fatal("TSV text did not roundtrip", other.Document())
	}
	for _, invalid := range []string{"\"unterminated\tvalue", "\"closed\"bad\tvalue"} {
		if _, ok := tableClipboardRows(invalid); ok {
			t.Fatal("ambiguous quoting accepted", invalid)
		}
	}
}

func TestHeaderlessRowDeletionAndHeaderColumns(t *testing.T) {
	d, _ := New(Node{Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "first"}}}, {Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "second"}}}}})
	e, _ := NewEditor(d)
	if err := e.DeleteTableRow(); err != nil {
		t.Fatal("data first row cannot be deleted", err)
	}
	if e.Document().Project().Text != "second" {
		t.Fatal(e.Document())
	}
	if err := e.DeleteTableRow(); err != ErrUnavailable {
		t.Fatal("last row was deleted", err)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) {
		t.Fatal("row undo changed headers")
	}
	fresh, _ := New()
	e, _ = NewEditor(fresh)
	if err := e.InsertTable(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := e.InsertTableColumn(true); err != nil {
		t.Fatal(err)
	}
	table := e.Document().Children[0]
	for _, c := range table.Children[0].Children {
		if !c.Header {
			t.Fatal("new header column lost header state")
		}
	}
	for _, c := range table.Children[1].Children {
		if c.Header {
			t.Fatal("data column became header")
		}
	}
}

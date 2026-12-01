package richtext

import (
	"image/color"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/style"
)

func TestTableNaturalMeasureAndTwoDimensionalHit(t *testing.T) {
	previous := gui.App
	gui.App = nil
	t.Cleanup(func() { gui.App = previous })
	doc := mustDocument(t, testTable(
		[]document.Alignment{document.AlignLeft, document.AlignCenter, document.AlignRight},
		[]string{"left", "center", "right"}, []string{"a", "b", "c"},
	))
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	measurement := w.Measure(layout.Unbounded())
	if measurement.Width > 640 || measurement.Width <= 0 {
		t.Fatal("table created enormous natural width", measurement)
	}
	w.ensureLayout(geometry.Size{Width: 600, Height: 500})
	for i, b := range w.displayBlocks {
		if b.Kind != document.TableCell {
			t.Fatal(b)
		}
		slot := w.slots[i]
		if w.blockAtPoint(slot.Center()) != i {
			t.Fatal("table hit ignored horizontal coordinate", i, slot)
		}
		if i%3 != 0 && slot.Y != w.slots[i-1].Y {
			t.Fatal("table cells stacked vertically")
		}
	}
	if w.slots[3].Y <= w.slots[0].Y {
		t.Fatal("table rows overlap")
	}
}

func TestTableStripesSkipOnlyFullHeaderRows(t *testing.T) {
	for _, tc := range []struct {
		headers []bool
		want    []string
	}{
		{[]bool{true, true, false, false, false, false, false, false}, []string{"", "", "alternate", ""}},
		{[]bool{false, false, false, false, false, false}, []string{"", "alternate", ""}},
		{[]bool{true, false, false, false, true, true, false, false}, []string{"", "alternate", "", ""}},
	} {
		blocks := make([]docBlock, len(tc.headers))
		for i, h := range tc.headers {
			blocks[i].Header = h
		}
		want := append([]string(nil), tc.want...)
		for i := range want {
			if want[i] == "" {
				want[i] = style.PartDefault
			}
		}
		if got := tableRowParts(blocks, 2); !reflect.DeepEqual(got, want) {
			t.Fatal(got, want)
		}
	}
}

func TestTableGridCoversEachBorderPixelOnce(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		for _, width := range []float32{1 / scale, 1, 2} {
			rects := tableGrid([]float32{0, 30, 60}, []float32{0, 20, 40, 60}, width)
			for y := 0; y < int(60*scale); y++ {
				for x := 0; x < int(60*scale); x++ {
					p := geometry.Point{X: (float32(x) + .5) / scale, Y: (float32(y) + .5) / scale}
					hits := 0
					for _, r := range rects {
						if p.X >= r.X && p.X < r.X+r.Width && p.Y >= r.Y && p.Y < r.Y+r.Height {
							hits++
						}
					}
					border := p.X < width || p.X >= 60-width || p.X >= 30 && p.X < 30+width || p.Y < width || p.Y >= 60-width || p.Y >= 20 && p.Y < 20+width || p.Y >= 40 && p.Y < 40+width
					want := 0
					if border {
						want = 1
					}
					if hits != want {
						t.Fatalf("scale=%g width=%g pixel=%v coats=%d want=%d", scale, width, p, hits, want)
					}
				}
			}
		}
	}
}

func TestTableDefaultTintIsOpaqueAndThemeRelative(t *testing.T) {
	if got := tableTint(color.Black, color.White, 65); got != (color.NRGBA{R: 190, G: 190, B: 190, A: 255}) {
		t.Fatal(got)
	}
	if got := tableTint(color.White, color.Black, 65); got != (color.NRGBA{R: 65, G: 65, B: 65, A: 255}) {
		t.Fatal(got)
	}
}

func TestStructuralTableSelectionAndHistory(t *testing.T) {
	w := New()
	if err := w.InsertTable(2, 2); err != nil {
		t.Fatal(err)
	}
	original, origin, rev := w.Document(), w.Selection(), w.Revision()
	if err := w.SelectTable(); err != nil {
		t.Fatal(err)
	}
	if !w.EditingState().TableSelected || w.Revision() != rev || w.EditingState().CanDeleteTableRow {
		t.Fatal("selection changed history or enabled cell action")
	}
	for _, cell := range w.Snapshot().Attributes["markdoc.cells"].([]map[string]any) {
		if cell["selected"] != true {
			t.Fatal("empty cell has no selection semantics")
		}
	}
	w.editingKey(events.KeyEvent{Key: events.KeyEscape})
	if w.EditingState().TableSelected || w.Selection() != origin {
		t.Fatal("Escape lost original caret")
	}
	if !w.tableSelectionKey(false) || !w.EditingState().TableSelected {
		t.Fatal("boundary did not select whole table")
	}
	if !w.tableSelectionKey(true) || len(w.Document().Children) != 1 {
		t.Fatal("second deletion did not remove table")
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), original) {
		t.Fatal("whole table undo lost contents")
	}
	if w.EditingState().TableSelected || w.Selection() != origin {
		t.Fatal("undo did not restore the original caret")
	}
	if !w.Redo() || len(w.Document().Children) != 1 {
		t.Fatal("whole table redo")
	}
}
func TestTableSelectionReadOnlyReloadAndReentry(t *testing.T) {
	w := New()
	_ = w.InsertTable(1, 1)
	w.SetReadOnly(true)
	if err := w.SelectTable(); err != nil {
		t.Fatal(err)
	}
	before, rev := w.Document(), w.Revision()
	if w.EditingState().CanDeleteTable || w.DeleteTable() == nil {
		t.Fatal("readonly table deletion")
	}
	if w.Revision() != rev || !reflect.DeepEqual(before, w.Document()) {
		t.Fatal("readonly table mutated")
	}
	w.SetReadOnly(false)
	_ = w.SelectTable()
	w.SetEnabled(false)
	if w.selectedTable != 0 {
		t.Fatal("disabled retained selection")
	}
	w.SetEnabled(true)
	_ = w.SelectTable()
	_ = w.SetDocument(before)
	if w.selectedTable != 0 {
		t.Fatal("reload retained selection")
	}
	w.ConnectSelection(func(document.Selection) { _ = w.SetDocument(before) })
	if w.SelectTable() == nil || w.selectedTable != 0 {
		t.Fatal("selection callback reload accepted stale table")
	}
}
func TestTableSelectionProtectsContextAndOrdinaryTyping(t *testing.T) {
	w := New()
	_ = w.InsertTable(1, 1)
	_ = w.InsertText("kept")
	_ = w.SelectTable()
	snapshot := w.operationState()
	w.clearTableSelection()
	if snapshot.sameSelection(w) {
		t.Fatal("context did not distinguish structural and text selection")
	}
	_ = w.SelectTable()
	_ = w.InsertText("new ")
	if w.Document().Children[0].Children[0].Children[0].Text != "new kept" || w.selectedTable != 0 {
		t.Fatal("typing silently deleted selected structure or contents")
	}
}

func TestSelectAllSelectsAnEmptyOneCellTable(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.Table, Alignments: []document.Alignment{document.AlignDefault}, Children: []document.Node{{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Header: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.SelectAll()
	if !w.EditingState().TableSelected || !w.canCommand(commandDelete) {
		t.Fatal("empty table cannot be selected/deleted through SelectAll")
	}
	if err = w.DeleteTable(); err != nil {
		t.Fatal(err)
	}
	if w.Document().Children[0].Kind != document.Paragraph {
		t.Fatal("empty table remained")
	}
}

func TestTableSelectionDisablesListActions(t *testing.T) {
	doc := mustDocument(t, testTaskList(document.TaskChecked, document.Node{Text: "task"}))
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	revision := w.Revision()
	// Model the table-selection layer independently of the last text caret.
	// It must override even a caret that was previously inside a task item.
	w.selectedTable = 1
	state := w.EditingState()
	if state.CanList || state.CanInsertList || state.CanTask || state.CanSetTaskList || state.CanIndent || state.CanOutdent || w.InsertList(document.OrderedList, false) == nil || w.SetList(document.OrderedList) == nil || w.SetTaskList() == nil || w.ClearTaskMarkers() == nil || w.Revision() != revision {
		t.Fatal("table selection accepted a list action")
	}
}

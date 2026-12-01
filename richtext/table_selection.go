package richtext

import (
	"math"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/style"
)

func (d *Editor) clearTableSelection() {
	if d.selectedTable != 0 {
		d.selectedTable = 0
		d.invalidateInput()
		d.RequestPaint()
	}
}

// SelectTable selects the whole current table without changing document history.
func (d *Editor) SelectTable() error { return d.selectTable(d.model.CurrentTable()) }
func (d *Editor) selectTable(id uint64) error {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return document.ErrUnavailable
	}
	if id != 0 && id == d.selectedTable {
		return nil
	}
	state := d.operationState()
	d.cancelPreedit(true)
	if !state.sameSelection(d) {
		return document.ErrUnavailable
	}
	sel, ok := d.model.TableSelection(id)
	if !ok {
		return document.ErrUnavailable
	}
	origin := d.Selection()
	if err := d.SetSelection(sel); err != nil {
		return err
	}
	if d.Destroyed() || d.model != state.model || d.Revision() != state.revision || d.mountEpoch != state.mount || d.Selection() != sel {
		return document.ErrUnavailable
	}
	d.tableOrigin = origin
	d.selectedTable = id
	d.invalidateInput()
	d.RequestPaint()
	d.notifyStateChanged()
	return nil
}

// DeleteTable removes the structurally selected or current table.
func (d *Editor) DeleteTable() error {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) || d.readOnly {
		return document.ErrUnavailable
	}
	state := d.operationState()
	id := d.selectedTable
	if id == 0 {
		id = d.model.CurrentTable()
	}
	if _, ok := d.model.TableSelection(id); !ok {
		return document.ErrUnavailable
	}
	return d.edit(func() error {
		if !state.sameSelection(d) || d.readOnly {
			return document.ErrUnavailable
		}
		// Structural selection is transient. Undo restores the caret that
		// preceded it, rather than an indistinguishable range of cell text.
		if d.selectedTable != 0 {
			if err := d.model.SetSelection(d.tableOrigin); err != nil {
				return err
			}
		}
		return d.model.DeleteTable(id)
	})
}

// Returning to ordinary typing exits structural selection before editing cell
// text. It never silently deletes a table merely because typing starts.
func (d *Editor) leaveTableSelection() bool {
	if d.selectedTable == 0 {
		return true
	}
	state := d.operationState()
	pos := d.model.Selection().Anchor
	sel := document.Selection{Anchor: pos, Caret: pos}
	d.clearTableSelection()
	if err := d.SetSelection(sel); err != nil {
		d.report(err)
		return false
	}
	return !d.Destroyed() && d.model == state.model && d.Revision() == state.revision && d.mountEpoch == state.mount && d.Selection() == sel
}

func (d *Editor) cellTextSelected(b docBlock) bool {
	r := d.selection.Range()
	return b.TableID != 0 && r.Start < r.End && r.Start <= b.Start && r.End >= b.End && b.Start < r.End
}

func (d *Editor) selectedTables() map[uint64]bool {
	selected := make(map[uint64]bool)
	if d.selectedTable != 0 {
		selected[d.selectedTable] = true
	}
	for _, id := range d.model.FullySelectedTables() {
		selected[id] = true
	}
	return selected
}

func (d *Editor) tableContainsSelectionPoint(point geometry.Point) bool {
	if !d.layoutReady {
		return false
	}
	point = point.Add(d.scrollOffset)
	for i, b := range d.displayBlocks {
		if (b.TableID != 0 && b.TableID == d.selectedTable || d.cellTextSelected(b)) && d.measuredBlock(i) && pointInRect(point, d.slots[i]) {
			return true
		}
	}
	return false
}

func (d *Editor) paintTableSelection(p gui.Painter, selected map[uint64]bool, first, last int) {
	active := false
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if (selected[b.TableID] || d.cellTextSelected(b)) && d.measuredBlock(i) {
			active = true
			break
		}
	}
	if !active {
		return
	}
	textFill, _ := d.resolvedStyle("selection").BackgroundColor()
	selectedStyle := gui.ResolveWidgetStyle(d, StyleTable, "selected", style.Normal)
	objectFill, _ := selectedStyle.BackgroundColor()
	border, hasBorder := selectedStyle.BorderColor()
	edge, _ := selectedStyle.BorderWidth()
	gridStyle := gui.ResolveWidgetStyle(d, StyleTable, style.PartDefault, style.Normal)
	grid, _ := gridStyle.BorderWidth()
	if c, ok := gridStyle.BorderColor(); !ok || c == nil {
		grid = 0
	}
	scale := p.PixelScale()
	if scale <= 0 {
		scale = 1
	}
	pixelWidth := func(width float32) float32 {
		if width <= 0 {
			return 0
		}
		return max(1, float32(math.Round(float64(width*scale)))) / scale
	}
	grid, edge = pixelWidth(grid), pixelWidth(edge)
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if (!selected[b.TableID] && !d.cellTextSelected(b)) || !d.measuredBlock(i) {
			continue
		}
		r := d.slots[i]
		r = geometry.Rect(snap(r.X), snap(r.Y), snap(r.X+r.Width)-snap(r.X), snap(r.Y+r.Height)-snap(r.Y))
		lastColumn := b.Column == b.Columns-1
		lastRow := i+b.Columns >= len(d.displayBlocks) || d.displayBlocks[i+b.Columns].TableID != b.TableID
		// Fill only cell interiors. Selection must not tint or obscure the
		// existing shared grid lines, including at fractional display scales.
		fill := geometry.Rect(r.X+grid, r.Y+grid, r.Width-grid, r.Height-grid)
		if lastColumn {
			fill.Width -= grid
		}
		if lastRow {
			fill.Height -= grid
		}
		fillColor := textFill
		if selected[b.TableID] {
			fillColor = objectFill
		}
		if fillColor != nil && fill.Width > 0 && fill.Height > 0 {
			p.FillRect(fill, graphics.ColorOf(fillColor))
		}
		if hasBorder && border != nil && edge > 0 && selected[b.TableID] {
			brush := graphics.ColorOf(border)
			if b.Column == 0 {
				p.FillRect(geometry.Rect(r.X, r.Y, edge, r.Height), brush)
			}
			if lastColumn {
				p.FillRect(geometry.Rect(r.X+r.Width-edge, r.Y, edge, r.Height), brush)
			}
			if b.Row == 0 {
				p.FillRect(geometry.Rect(r.X, r.Y, r.Width, edge), brush)
			}
			if lastRow {
				p.FillRect(geometry.Rect(r.X, r.Y+r.Height-edge, r.Width, edge), brush)
			}
		}
	}
}

func (d *Editor) tableSelectionKey(forward bool) bool {
	if d.selectedTable != 0 {
		d.report(d.DeleteTable())
		return true
	}
	if id := d.model.TableAtBoundary(forward); id != 0 {
		d.report(d.selectTable(id))
		return true
	}
	return false
}

func (d *Editor) cancelTableSelection() {
	origin := d.tableOrigin
	d.clearTableSelection()
	d.report(d.SetSelection(origin))
}

func (d *Editor) collapseTableSelection(end bool) {
	sel := d.Selection()
	pos := sel.Anchor
	if end {
		pos = sel.Caret
	}
	off, _ := d.projection.Offset(pos)
	d.setSelection(textedit.Selection{Anchor: off, Caret: off}, end, true)
}

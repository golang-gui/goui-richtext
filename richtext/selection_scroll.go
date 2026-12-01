package richtext

import (
	"time"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
)

// All ancestor bounds are structural clips in GOUI. Keep this calculation in
// widget-local DIP, including the ScrollView's actual viewport child.
func (d *Editor) visibleRect() geometry.Rectangle {
	r := geometry.Rect(0, 0, d.Rect().Width, d.Rect().Height)
	origin := geometry.Point{}
	child := gui.Widget(d)
	for parent := child.Parent(); parent != nil; parent = child.Parent() {
		origin = origin.Add(child.Rect().Pos.Scale(-1))
		if !parent.Visible() {
			return geometry.Rectangle{}
		}
		r = r.Intersect(geometry.Rectangle{Pos: origin, Size: parent.Rect().Size})
		child = parent
	}
	return r
}

func (d *Editor) windowOrigin() geometry.Point {
	origin := d.Rect().Pos
	for p := d.Parent(); p != nil; p = p.Parent() {
		origin = origin.Add(p.Rect().Pos)
	}
	return origin
}

func (c *docController) dragLocalPoint() geometry.Point {
	return c.dragPoint.Add(c.editor.windowOrigin().Scale(-1))
}

func (d *Editor) selectionRevealRect() (geometry.Rectangle, bool) {
	if d.input.dragging {
		p := clampPoint(d.input.dragLocalPoint(), d.visibleRect())
		return geometry.Rect(p.X+d.scrollOffset.X, p.Y+d.scrollOffset.Y, 1, 1), true
	}
	r, ok := d.caretRect()
	if !ok {
		return r, false
	}
	i := blockAt(d.displayBlocks, d.displayCaret().Offset)
	if i < 0 {
		return r, true
	}
	height := r.Height
	if ordinary := pointLineHeight(d.blockFormat(d.displayBlocks[i]).Font.Size); height > 2*ordinary {
		height = ordinary
	}
	bottom := d.selection.Caret >= d.selection.Anchor
	if d.selection.Caret == d.selection.Anchor {
		local := d.displayCaret().Offset - d.displayBlocks[i].Start
		for _, obj := range d.caches[i].objects {
			if obj.object.Kind == document.ImageInline && local == obj.object.Offset {
				bottom = false
				break
			}
		}
	}
	if bottom {
		r.Y += r.Height - height
	}
	r.Height = height
	return r, true
}

func clampPoint(p geometry.Point, r geometry.Rectangle) geometry.Point {
	p.X = min(max(p.X, r.X), r.X+max(0, r.Width-1))
	p.Y = min(max(p.Y, r.Y), r.Y+max(0, r.Height-1))
	return p
}

func dragScrollStep(point, start, extent float32) float32 {
	if extent <= 0 {
		return 0
	}
	edge := min(float32(12), extent/4)
	distance := float32(0)
	if point < start+edge {
		distance = point - (start + edge)
	} else if point > start+extent-edge {
		distance = point - (start + extent - edge)
	}
	if distance < 0 {
		return -min(float32(36), max(float32(2), -distance/3))
	}
	if distance > 0 {
		return min(float32(36), max(float32(2), distance/3))
	}
	return 0
}

func (c *docController) scrollDelta() geometry.Point {
	d := c.editor
	vp := d.visibleRect()
	if vp.Width <= 0 || vp.Height <= 0 {
		return geometry.Point{}
	}
	p := c.dragLocalPoint()
	extent := d.ContentSize()
	return geometry.Point{
		X: min(max(dragScrollStep(p.X, vp.X, vp.Width), -d.scrollOffset.X), max(0, extent.Width-d.scrollOffset.X-vp.X-vp.Width)),
		Y: min(max(dragScrollStep(p.Y, vp.Y, vp.Height), -d.scrollOffset.Y), max(0, extent.Height-d.scrollOffset.Y-vp.Y-vp.Height)),
	}
}

func (c *docController) stopAutoScroll() {
	if c.scrollTimer != nil {
		c.scrollTimer.Stop()
	}
}

func (c *docController) syncAutoScroll() {
	if !c.dragging || c.taskPress != nil || c.linkPress != nil || !c.editor.interactive() || c.editor.preedit != nil || gui.App == nil || c.scrollDelta() == (geometry.Point{}) {
		c.stopAutoScroll()
		return
	}
	if c.scrollTimer == nil {
		c.scrollTimer = gui.App.NewTimer()
		c.scrollTimer.ConnectTimeout(c.autoScroll)
	}
	if !c.scrollTimer.Active() {
		_ = c.scrollTimer.Start(40 * time.Millisecond)
	}
}

func (c *docController) autoScroll() {
	d := c.editor
	if !c.dragging || !d.interactive() || d.preedit != nil {
		c.stopAutoScroll()
		return
	}
	delta := c.scrollDelta()
	if delta == (geometry.Point{}) {
		c.stopAutoScroll()
		return
	}
	before, state := d.scrollOffset, d.operationState()
	d.revealPending = false
	d.revealSignal.Emit(d.visibleRect().Translate(before.Add(delta)))
	if !state.valid(d) || !c.dragging {
		c.stopAutoScroll()
		return
	}
	if d.scrollOffset == before {
		c.stopAutoScroll()
		return
	}
	c.updateDrag()
	c.syncAutoScroll()
}

func (c *docController) updateDrag() {
	d := c.editor
	state := d.operationState()
	point := clampPoint(c.dragLocalPoint(), d.visibleRect())
	pos := d.hitText(point)
	if !state.valid(d) || !c.dragging {
		return
	}
	d.hasDesiredX = false
	if r := c.paragraphDrag; r != nil {
		target := d.tripleClickRange(pos.Offset)
		d.setSelection(expandUnitDrag(*r, target, pos.Offset), pos.Upstream, false)
	} else if r := c.wordDrag; r != nil {
		target := d.wordAt(pos.Offset)
		d.setSelection(expandUnitDrag(*r, target, pos.Offset), pos.Upstream, false)
	} else if r := c.imageDrag; r != nil {
		anchor := r.Start
		if pos.Offset <= r.Start {
			anchor = r.End
		}
		d.setSelection(textedit.Selection{Anchor: anchor, Caret: pos.Offset}, pos.Upstream, false)
	} else {
		sel := d.selection
		sel.Caret = pos.Offset
		d.setSelection(sel, pos.Upstream, false)
	}
}

func expandUnitDrag(origin, target textedit.Range, offset int) textedit.Selection {
	if offset < origin.Start {
		offset = target.Start
	} else if offset > origin.End {
		offset = target.End
	}
	return expandParagraphDrag(origin, offset)
}

// Keep the initially selected paragraph or line intact while dragging in
// either direction; small pointer movements inside it must not collapse it.
func expandParagraphDrag(r textedit.Range, offset int) textedit.Selection {
	if offset < r.Start {
		return textedit.Selection{Anchor: r.End, Caret: offset}
	}
	if offset > r.End {
		return textedit.Selection{Anchor: r.Start, Caret: offset}
	}
	return textedit.Selection{Anchor: r.Start, Caret: r.End}
}

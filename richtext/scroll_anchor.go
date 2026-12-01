package richtext

import (
	"math"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui/textedit"
)

type readingAnchor struct {
	position document.Position
	fraction float32
	state    operationState
	bottom   bool
	targetY  float32
	pending  bool
}

// Capture from allocated geometry, before Arrange replaces its viewport size.
// Candidate measurements never own or move the reader's position.
func (d *Editor) captureReadingAnchor() {
	if !d.layoutReady || d.preedit != nil || d.scrollOffset.Y <= 0 || len(d.blocks) == 0 {
		return
	}
	pos := d.projection.Position(d.visibleRange().Start)
	r, ok := d.EstimatedPositionRect(pos)
	if !ok {
		return
	}
	limit := float32(math.Ceil(float64(max(0, d.contentExtent().Height-d.Rect().Height))))
	d.resizeAnchor = &readingAnchor{
		position: pos,
		fraction: (d.scrollOffset.Y - r.Y) / max(1, r.Height),
		state:    d.operationState(),
		bottom:   d.bottomScrollPending || d.scrollOffset.Y >= limit,
	}
}

func (d *Editor) restoreReadingAnchor(viewport geometry.Size) {
	a := d.resizeAnchor
	if a == nil || d.revealPending || !a.state.valid(d) {
		d.resizeAnchor = nil
		return
	}
	r, ok := d.EstimatedPositionRect(a.position)
	if !ok {
		d.resizeAnchor = nil
		return
	}
	limit := float32(math.Ceil(float64(max(0, d.contentExtent().Height-viewport.Height))))
	y := min(limit, max(0, float32(math.Round(float64(r.Y+a.fraction*r.Height)))))
	if a.bottom {
		y = limit
		d.bottomScrollPending, d.bottomScrollY = y != d.scrollOffset.Y || d.layoutIncomplete, y
	}
	a.targetY, a.pending = y, true
	if y != d.scrollOffset.Y {
		// ScrollView may consume this only after its entire layout pass. Keep
		// reasserting the semantic target across repeats of the old viewport.
		d.revealSignal.Emit(geometry.Rect(d.scrollOffset.X, y, viewport.Width, viewport.Height))
	} else if !d.layoutIncomplete {
		d.resizeAnchor = nil
	}
}

// PositionRect returns a text position's line in content coordinates. It does
// not move the selection, focus, or viewport. Preceding rows are measured too:
// estimated heights are unsuitable for an explicit scroll destination.
func (d *Editor) PositionRect(pos document.Position) (geometry.Rectangle, bool) {
	return d.positionRect(pos, true)
}

// EstimatedPositionRect measures the target row but uses the current height
// estimates for distant preceding rows. This matches the editor's scroll
// coordinates without shaping the entire prefix during linked scrolling.
// Explicit navigation can continue to use PositionRect for exact prefix layout.
func (d *Editor) EstimatedPositionRect(pos document.Position) (geometry.Rectangle, bool) {
	return d.positionRect(pos, false)
}

func (d *Editor) positionRect(pos document.Position, exactPrefix bool) (geometry.Rectangle, bool) {
	if d.preedit != nil || !d.prepareLayout(d.Rect().Size) {
		return geometry.Rectangle{}, false
	}
	at, err := d.projection.Offset(pos)
	if err != nil || len(d.blocks) == 0 {
		return geometry.Rectangle{}, false
	}
	i := blockAt(d.blocks, at)
	changed := false
	first := d.blockRows[i]
	if exactPrefix {
		first = 0
	}
	for row := first; row <= d.blockRows[i]; row++ {
		c, valid := d.measureRow(row)
		if !valid {
			return geometry.Rectangle{}, false
		}
		changed = changed || c
	}
	if changed {
		d.computeOrigins(d.layoutWidth)
		d.RequestLayout()
	}
	b, c := d.displayBlocks[i], &d.caches[i]
	r := c.geom.Caret(c.breakAffinity(textedit.Position{Offset: at - b.Start}))
	return r.Translate(d.origins[i]), true
}

// ViewportPosition identifies the first visible text line and the fraction of
// that line above the viewport. The fraction also describes tall inline images.
func (d *Editor) ViewportPosition() (document.Position, float32, bool) {
	if d.preedit != nil || !d.layoutReady || len(d.blocks) == 0 {
		return document.Position{}, 0, false
	}
	at := d.visibleRange().Start
	pos := d.projection.Position(at)
	r, ok := d.EstimatedPositionRect(pos)
	if !ok {
		return document.Position{}, 0, false
	}
	return pos, min(1, max(0, (d.scrollOffset.Y-r.Y)/max(1, r.Height))), true
}

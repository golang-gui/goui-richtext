package richtext

import (
	"math"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
)

var _ gui.Scrollable = (*Editor)(nil)

// ContentSize reports document extent independently of the allocated viewport.
// A terminal block has room below it to continue typing in an ordinary paragraph.
func (d *Editor) ContentSize() geometry.Size {
	if d.Destroyed() {
		return geometry.Size{}
	}
	if d.Rect().Width <= 0 || d.Rect().Height <= 0 {
		if !d.layoutReady {
			size := d.measureInitial
			if !d.measureInitialReady {
				size.Height = d.padding.Vertical() + pointLineHeight(d.baseFormat().Font.Size)
			}
			if d.tailNeedsParagraph() {
				size.Height += docBlockGap + pointLineHeight(d.baseFormat().Font.Size)
			}
			return size
		}
	} else {
		d.prepareLayout(d.Rect().Size)
	}
	if d.Destroyed() || !d.layoutReady {
		return geometry.Size{}
	}
	return d.contentExtent()
}

// contentExtent reads already prepared geometry without starting another
// layout. Refinement and bottom anchoring use the same extent as ScrollView.
func (d *Editor) contentExtent() geometry.Size {
	height := d.docHeight
	if d.tailNeedsParagraph() {
		height += docBlockGap + pointLineHeight(d.baseFormat().Font.Size)
	}
	return geometry.Size{Width: max(d.docWidth, d.Rect().Width), Height: height}
}

// LayoutVisible receives the ScrollView's viewport and content-local offset.
// Block layouts remain in content coordinates; only input and drawing translate.
func (d *Editor) LayoutVisible(viewport geometry.Size, offset geometry.Point) {
	if d.Destroyed() {
		return
	}
	d.scrolling = true
	previousOffset := d.scrollOffset
	if a := d.resizeAnchor; a != nil && offset.Y != previousOffset.Y &&
		(!d.bottomScrollPending || offset.Y != d.bottomScrollY) && (!a.pending || offset.Y != a.targetY) {
		limit := float32(math.Ceil(float64(max(0, d.contentExtent().Height-viewport.Height))))
		if offset.Y != min(previousOffset.Y, limit) {
			// A newer user scroll wins over the pre-resize reading position.
			d.resizeAnchor = nil
		}
	}
	// A host may defer our reveal until its layout completes. Preserve that
	// intent across repeats of the old offset, but let a different user offset
	// cancel it immediately.
	if d.bottomScrollPending && offset.Y != previousOffset.Y && offset.Y != d.bottomScrollY {
		d.bottomScrollPending = false
	}
	d.scrollOffset = offset
	if offset != previousOffset {
		// GOUI can retain an earlier reveal while SetScrollY starts another
		// content layout. Supersede it with the host's latest viewport before
		// refinement publishes any newer anchor/caret request of its own.
		model, input, mount := d.model, d.inputRevision, d.mountEpoch
		d.revealSignal.Emit(geometry.Rectangle{Pos: offset, Size: viewport})
		if d.Destroyed() || d.suspended || d.model != model || d.inputRevision != input || d.mountEpoch != mount || d.scrollOffset != offset {
			return
		}
	}
	d.ensureLayout(viewport)
	if d.Destroyed() || !d.layoutReady {
		return
	}
	d.restoreReadingAnchor(viewport)
	d.flushReveal()
	d.arrangeCodeHeaders()
	d.arrangeImageRetries()
	d.trimImageCache()
	d.notifyImageViewport()
	d.RequestPaint()
}

func (d *Editor) tailNeedsParagraph() bool {
	if len(d.projection.Leaves) == 0 {
		return false
	}
	last := d.projection.Leaves[len(d.projection.Leaves)-1]
	return len(last.Ancestors) != 0 || last.Node.Kind != document.Paragraph
}

// continueAtTail handles a plain click below the entire document, including
// container decorations. Padding inside a code frame remains part of that block.
func (d *Editor) continueAtTail(point geometry.Point) bool {
	state := d.operationState()
	d.ensureLayout(d.Rect().Size)
	if !state.valid(d) {
		return true
	}
	if d.Destroyed() || !d.layoutReady || d.preedit != nil || point.Y+d.scrollOffset.Y < d.docHeight-d.padding.Bottom {
		return false
	}
	if !d.tailNeedsParagraph() || d.readOnly {
		d.moveTo(textedit.Position{Offset: d.textModel.Len(), Upstream: true}, false)
	} else if d.prepareEdit() {
		d.run(d.model.AppendParagraph)
	}
	return true
}

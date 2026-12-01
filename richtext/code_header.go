package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
)

// CodeBlockInfo identifies a code block independently of the current selection.
type CodeBlockInfo struct {
	Node     uint64
	Info     string
	Editable bool
}

// CodeBlockHeaderDelegate supplies a real control for a code block's top-right
// corner. Setup transfers ownership to the editor. Bind updates that same control
// during layout and must not change the document. Only visible headers are kept.
// A nil delegate leaves the reusable editor's original layout unchanged.
type CodeBlockHeaderDelegate interface {
	Setup() gui.Widget
	Bind(gui.Widget, CodeBlockInfo)
}

// CodeBlockOverlayDelegate supplies a floating control at a code block's
// bottom-right edge. It shares the header's setup/bind and ownership contract,
// but reserves no document space. Only the block containing the document caret
// displays its overlay, including while that control holds keyboard focus.
type CodeBlockOverlayDelegate = CodeBlockHeaderDelegate

const codeHeaderHeight float32 = 30

func (d *Editor) SetCodeBlockHeaderDelegate(delegate CodeBlockHeaderDelegate) {
	d.setCodeBlockDelegate(delegate, false)
}

func (d *Editor) SetCodeBlockOverlayDelegate(delegate CodeBlockOverlayDelegate) {
	d.setCodeBlockDelegate(delegate, true)
}

func (d *Editor) setCodeBlockDelegate(delegate CodeBlockHeaderDelegate, overlay bool) {
	if d.Destroyed() {
		return
	}
	if d.codeHeaderDelegate != delegate || d.codeControlOverlay != overlay {
		d.clearCodeHeaders()
		d.codeHeaderDelegate = delegate
		d.codeControlOverlay = overlay
		d.releaseAllLayouts()
		d.invalidate()
	} else if delegate != nil {
		// Also refresh caller-owned labels after an interface-language change.
		d.RequestLayout()
	}
}

func (d *Editor) codeHeaderHeight(b docBlock) float32 {
	if b.Kind == document.CodeBlock && d.codeHeaderDelegate != nil && !d.codeControlOverlay {
		return codeHeaderHeight
	}
	return 0
}

// refreshCodeOverlayVisibility runs for every selection change, even when two
// code blocks have identical formatting state. Mouse motion never controls it.
func (d *Editor) refreshCodeOverlayVisibility() {
	if !d.codeControlOverlay || d.Destroyed() {
		return
	}
	node := d.model.Selection().Caret.Node
	for id, w := range d.codeHeaders {
		w.SetVisible(id == node)
	}
}

func (d *Editor) clearCodeHeaders() {
	for _, w := range d.codeHeaders {
		d.WidgetBase.RemoveChild(w)
	}
	d.codeHeaders = nil
}

// Header children use viewport coordinates; text and frames retain content
// coordinates. This is the same scroll translation used by input and painting.
func (d *Editor) arrangeCodeHeaders() {
	if d.codeHeaderDelegate == nil || !d.layoutReady || d.Destroyed() {
		return
	}
	if d.codeHeaders == nil {
		d.codeHeaders = make(map[uint64]gui.Widget)
	}
	wanted := make(map[uint64]bool)
	first, last := d.paintRange()
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if b.Kind != document.CodeBlock {
			continue
		}
		frame := d.slots[i].Translate(d.scrollOffset.Scale(-1))
		y, height := frame.Y+3, float32(24)
		if d.codeControlOverlay {
			height = 22
			y = frame.Y + frame.Height + 2
		}
		if y+height <= 0 || y >= d.Rect().Height || d.codeControlOverlay && (y < 0 || y+height > d.Rect().Height) {
			continue
		}
		wanted[b.ID] = true
		w := d.codeHeaders[b.ID]
		if w == nil {
			w = d.codeHeaderDelegate.Setup()
			if w == nil {
				continue
			}
			d.codeHeaders[b.ID] = w
			d.WidgetBase.AddChild(d, w)
		}
		d.codeHeaderDelegate.Bind(w, CodeBlockInfo{Node: b.ID, Info: b.Info, Editable: !d.readOnly && gui.IsEnabled(d)})
		available := geometry.Size{Width: max(0, frame.Width-16), Height: height}
		// Hidden overlays keep useful anchor geometry without contributing to
		// measurement. Remeasure when shown, and on their initial visible setup.
		size := layout.Loose(available).Clamp(w.Rect().Size)
		if w.Visible() {
			size = w.Measure(layout.Loose(available)).Constrain(layout.Loose(available)).Size
		}
		w.Arrange(geometry.Rect(frame.X+frame.Width-8-size.Width, y, size.Width, size.Height))
	}
	for id, w := range d.codeHeaders {
		if !wanted[id] {
			d.WidgetBase.RemoveChild(w)
			delete(d.codeHeaders, id)
		}
	}
	d.refreshCodeOverlayVisibility()
}

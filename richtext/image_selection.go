package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/style"
)

func (d *Editor) imageAt(point geometry.Point) (textedit.Range, bool) {
	d.ensureLayout(d.Rect().Size)
	point = point.Add(d.scrollOffset)
	if d.Destroyed() || !d.layoutReady || d.preedit != nil {
		return textedit.Range{}, false
	}
	for i := range d.caches {
		for _, obj := range d.caches[i].objects {
			r := obj.rect.Translate(d.origins[i])
			if obj.object.Kind == document.ImageInline && point.X >= r.X && point.X < r.X+r.Width && point.Y >= r.Y && point.Y < r.Y+r.Height {
				start := d.displayBlocks[i].Start + obj.object.Offset
				return textedit.Range{Start: start, End: start + len(document.ObjectText)}, true
			}
		}
	}
	return textedit.Range{}, false
}

func (d *Editor) imageSelected(offset int) bool {
	r := d.selection.Range()
	return r.Start <= offset && r.End >= offset+len(document.ObjectText)
}

// Image ink can be smaller than its native text line. Paint its selection at
// the actual object bounds, avoiding a text-selection stripe below the image.
func textSelectionRanges(c *blockCache, r textedit.Range) []textedit.Range {
	var ranges []textedit.Range
	start := r.Start
	for _, in := range c.inlines {
		if in.Kind != document.ImageInline || in.Offset+len(document.ObjectText) <= start || in.Offset >= r.End {
			continue
		}
		if start < in.Offset {
			ranges = append(ranges, textedit.Range{Start: start, End: in.Offset})
		}
		start = in.Offset + len(document.ObjectText)
	}
	if start < r.End {
		ranges = append(ranges, textedit.Range{Start: start, End: r.End})
	}
	return ranges
}

func (d *Editor) paintImageSelection(p gui.Painter, rect geometry.Rectangle, offset int) {
	if !d.imageSelected(offset) {
		return
	}
	s := gui.ResolveWidgetStyle(d, StyleImageSelection, style.PartDefault, style.Normal)
	if c, ok := s.BackgroundColor(); ok {
		p.FillRect(rect, graphics.ColorOf(c))
	}
	if c, ok := s.BorderColor(); ok {
		width, _ := s.BorderWidth()
		width = min(width, rect.Width, rect.Height)
		if width > 0 {
			p.DrawRect(rect.Inset(width/2), width, graphics.ColorOf(c))
		}
	}
}

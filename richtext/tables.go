package richtext

import (
	"image/color"
	"math"

	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/style"
)

// Default grid colors are opaque, so identical edges remain identical over
// both row backgrounds. Hosts can override the ordinary StyleTable parts.
func tableTint(fg, bg color.Color, alpha uint8) color.Color {
	f := color.NRGBAModel.Convert(fg).(color.NRGBA)
	b := color.NRGBAModel.Convert(bg).(color.NRGBA)
	mix := func(x, y uint8) uint8 { return uint8((int(x)*int(alpha) + int(y)*(255-int(alpha)) + 127) / 255) }
	return color.NRGBA{R: mix(f.R, b.R), G: mix(f.G, b.G), B: mix(f.B, b.B), A: 255}
}

func (d *Editor) paintTableRow(p gui.Painter, first int) {
	columns := d.displayBlocks[first].Columns
	end := first + columns
	for i := first; i < end; i++ {
		part := d.displayBlocks[i].TablePart
		if d.displayBlocks[i].Header {
			part = "header"
		}
		s := gui.ResolveWidgetStyle(d, StyleTable, part, style.Normal)
		if c, ok := s.BackgroundColor(); ok {
			p.FillRect(d.slots[i], graphics.ColorOf(c))
		}
	}
	s := gui.ResolveWidgetStyle(d, StyleTable, style.PartDefault, style.Normal)
	c, hasColor := s.BorderColor()
	width, _ := s.BorderWidth()
	if !hasColor || width <= 0 {
		return
	}
	scale := p.PixelScale()
	if scale <= 0 {
		scale = 1
	}
	width = max(1, float32(math.Round(float64(width*scale)))) / scale
	snap := func(v float32) float32 { return float32(math.Round(float64(v*scale))) / scale }
	r := d.slots[first]
	xs := []float32{snap(r.X)}
	for col := 0; col < columns; col++ {
		slot := d.slots[first+col]
		xs = append(xs, snap(slot.X+slot.Width))
	}
	top, bottom := snap(r.Y), snap(r.Y+r.Height)
	last := end == len(d.displayBlocks) || d.displayBlocks[end].TableID != d.displayBlocks[first].TableID
	xs[len(xs)-1] -= width
	brush := graphics.ColorOf(c)
	p.FillRect(geometry.Rect(xs[0], top, xs[len(xs)-1]-xs[0]+width, width), brush)
	if last {
		bottom -= width
		p.FillRect(geometry.Rect(xs[0], bottom, xs[len(xs)-1]-xs[0]+width, width), brush)
	}
	for _, x := range xs {
		if h := bottom - top - width; h > 0 {
			p.FillRect(geometry.Rect(x, top+width, width, h), brush)
		}
	}
}

// Full header rows do not advance body stripes. Headerless and mixed rows
// start with the normal body color; individual header cells override it.
func tableRowParts(blocks []docBlock, columns int) []string {
	var parts []string
	body := 0
	for i := 0; i < len(blocks); i += columns {
		header := true
		for _, b := range blocks[i : i+columns] {
			header = header && b.Header
		}
		part := style.PartDefault
		if !header {
			if body%2 != 0 {
				part = "alternate"
			}
			body++
		}
		parts = append(parts, part)
	}
	return parts
}

// Fill disjoint strips rather than stroking every cell. Shared edges and
// intersections receive exactly one coat, even with a translucent host style.
// Coordinates are already snapped to the painter's physical pixel grid.
func tableGrid(xs, ys []float32, width float32) []geometry.Rectangle {
	xs, ys = append([]float32(nil), xs...), append([]float32(nil), ys...)
	xs[len(xs)-1] -= width
	ys[len(ys)-1] -= width
	var result []geometry.Rectangle
	for _, y := range ys {
		result = append(result, geometry.Rect(xs[0], y, xs[len(xs)-1]-xs[0]+width, width))
	}
	for i := 0; i+1 < len(ys); i++ {
		for _, x := range xs {
			if height := ys[i+1] - ys[i] - width; height > 0 {
				result = append(result, geometry.Rect(x, ys[i]+width, width, height))
			}
		}
	}
	return result
}

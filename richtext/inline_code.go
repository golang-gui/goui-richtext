package richtext

import (
	"sort"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/style"
)

func codeRanges(c *blockCache) []textedit.Range {
	var ranges []textedit.Range
	for _, sp := range c.spans {
		if sp.Code {
			a, b := snapRunes(c.text, sp.Start, sp.End)
			if a < b {
				ranges = append(ranges, textedit.Range{Start: a, End: b})
			}
		}
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i].Start < ranges[j].Start })
	merged := ranges[:0]
	for _, r := range ranges {
		if len(merged) > 0 && merged[len(merged)-1].End >= r.Start {
			merged[len(merged)-1].End = max(merged[len(merged)-1].End, r.End)
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

func codeBoxes(c *blockCache, height float32) []geometry.Rectangle {
	var boxes []geometry.Rectangle
	for _, r := range codeRanges(c) {
		for _, text := range textSelectionRanges(c, r) {
			for _, box := range c.geom.Selection(text) {
				h := min(box.Height, height)
				// Match ordinary text inside an image-height native line to
				// its baseline rather than centering halfway up the picture.
				for line := 0; line < c.geom.LineCount(); line++ {
					m := c.geom.LineMetrics(line)
					if m.Y != box.Y {
						continue
					}
					if box.Height > 2*height {
						box.Y = m.Baseline - .8*h
					} else {
						box.Y += (box.Height - h) / 2
					}
					break
				}
				box.Height = h
				boxes = append(boxes, box)
			}
		}
	}
	return boxes
}

func (d *Editor) paintCodeChips(p gui.Painter, i int, b docBlock) {
	c := &d.caches[i]
	if c.layout == nil || len(c.spans) == 0 {
		return
	}
	s := gui.ResolveWidgetStyle(d, StyleInlineCode, style.PartDefault, style.Normal)
	bg, ok := s.BackgroundColor()
	if !ok || bg == nil {
		return
	}
	for _, box := range codeBoxes(c, pointLineHeight(d.blockFormat(b).Font.Size*docCodeFontScale)+2) {
		gui.PaintStyledBox(p, box.Translate(d.origins[i]), s)
	}
}

// paintTextBackgrounds uses the same visual fragments as selection, including
// wraps and bidi runs. Explicit fills cover default code chips; search and
// selection are painted later. Image object cells are excluded.
func (d *Editor) paintTextBackgrounds(p gui.Painter, i int) {
	c := &d.caches[i]
	if c.layout == nil {
		return
	}
	var backgrounds []document.Span
	points := []int{0, len(c.text)}
	for _, sp := range c.spans {
		if sp.Background.Set {
			backgrounds = append(backgrounds, sp)
			points = append(points, sp.Start, sp.End)
		}
	}
	if len(backgrounds) == 0 {
		return
	}
	sort.Ints(points)
	for j := 1; j < len(points); j++ {
		a, b := points[j-1], points[j]
		if a >= b {
			continue
		}
		_, bg := document.ColorAt(backgrounds, a)
		if !bg.Set || bg.Value.A == 0 {
			continue
		}
		for _, r := range textSelectionRanges(c, textedit.Range{Start: a, End: b}) {
			for _, box := range c.geom.Selection(r) {
				p.FillRect(box.Translate(d.origins[i]), graphics.ColorOf(bg.Value))
			}
		}
	}
}

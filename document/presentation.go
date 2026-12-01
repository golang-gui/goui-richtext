package document

import (
	"image/color"
	"sort"
)

// TextColor is an optional document color. The zero value inherits the host
// style. Set distinguishes an explicit transparent color from no override.
type TextColor struct {
	Value color.NRGBA
	Set   bool
}

// Color constructs an explicit, immutable text color.
func Color(value color.NRGBA) TextColor { return TextColor{Value: value, Set: true} }

func spanColor(s Span, background bool) TextColor {
	if background {
		return s.Background
	}
	return s.Foreground
}
func setSpanColor(s *Span, background bool, value TextColor) {
	if !value.Set {
		value = TextColor{}
	}
	if background {
		s.Background = value
	} else {
		s.Foreground = value
	}
}

// ColorAt returns the resolved foreground and background at a byte offset.
// Valid documents have no conflicting overlapping color ranges.
func ColorAt(spans []Span, offset int) (foreground, background TextColor) {
	for _, s := range spans {
		if s.Start <= offset && offset < s.End {
			if s.Foreground.Set {
				foreground = s.Foreground
			}
			if s.Background.Set {
				background = s.Background
			}
		}
	}
	return
}

func colorCoverage(spans []Span, start, end int, background bool) (value TextColor, mixed bool) {
	points := []int{start, end}
	for _, s := range spans {
		if s.Start > start && s.Start < end {
			points = append(points, s.Start)
		}
		if s.End > start && s.End < end {
			points = append(points, s.End)
		}
	}
	sort.Ints(points)
	first := true
	for i := 1; i < len(points); i++ {
		if points[i] == points[i-1] {
			continue
		}
		fg, bg := ColorAt(spans, points[i-1])
		c := fg
		if background {
			c = bg
		}
		if first {
			value = c
			first = false
		} else {
			mixed = mixed || value != c
		}
	}
	return
}

// SetTextColor sets or clears the foreground on the selection or future input.
func (e *Editor) SetTextColor(c TextColor) error { return e.setColor(c, false) }

// SetTextBackgroundColor sets or clears the fill behind selected or future text.
func (e *Editor) SetTextBackgroundColor(c TextColor) error { return e.setColor(c, true) }

func (e *Editor) setColor(c TextColor, background bool) error {
	if !e.State().CanFormat {
		return ErrUnavailable
	}
	if e.sel.Empty() {
		setSpanColor(&e.pending, background, c)
		e.group = false
		return nil
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		a, b, _, _ := ordered(p, *s)
		for _, l := range selectedLeaves(p, *s) {
			start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
			if start >= end || !editableInline(l.Node.Kind) {
				continue
			}
			n := nodeAt(d, l.Path)
			var out []Span
			for _, sp := range n.Spans {
				if sp.Start >= end || sp.End <= start || !spanColor(sp, background).Set {
					out = append(out, sp)
					continue
				}
				if sp.Start < start {
					left := sp
					left.End = start
					out = append(out, left)
				}
				if sp.End > end {
					right := sp
					right.Start = end
					out = append(out, right)
				}
				sp.Start = max(start, sp.Start)
				sp.End = min(end, sp.End)
				setSpanColor(&sp, background, TextColor{})
				out = append(out, sp)
			}
			sp := Span{Start: start, End: end}
			setSpanColor(&sp, background, c)
			out = append(out, sp)
			n.Spans = NormalizeSpans(n.Text, out)
		}
		return nil
	})
}

func validColors(spans []Span) bool {
	spans = append([]Span(nil), spans...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	for _, background := range []bool{false, true} {
		end := 0
		var previous TextColor
		for _, s := range spans {
			c := spanColor(s, background)
			if !c.Set {
				if c.Value != (color.NRGBA{}) {
					return false
				}
				continue
			}
			if s.Start < end && previous != c {
				return false
			}
			if s.End > end {
				end = s.End
				previous = c
			}
		}
	}
	return true
}

// SetParagraphAlignment changes the selected paragraphs and headings in one
// transaction. A selection containing other leaf kinds is unavailable.
func (e *Editor) SetParagraphAlignment(alignment Alignment) error {
	if alignment > AlignRight {
		return ErrUnavailable
	}
	return e.changeParagraphAlignment(func(Alignment) Alignment { return alignment })
}

// ClearNonLeftParagraphAlignment restores centered and right-aligned prose to
// the default while preserving paragraphs already displayed at the left.
func (e *Editor) ClearNonLeftParagraphAlignment() error {
	return e.changeParagraphAlignment(func(alignment Alignment) Alignment {
		if alignment == AlignCenter || alignment == AlignRight {
			return AlignDefault
		}
		return alignment
	})
}

func (e *Editor) changeParagraphAlignment(next func(Alignment) Alignment) error {
	return e.change(false, func(d *Document, s *Selection) error {
		for _, l := range selectedLeaves(d.Project(), *s) {
			if l.Node.Kind != Paragraph && l.Node.Kind != Heading {
				return ErrUnavailable
			}
			n := nodeAt(d, l.Path)
			n.Alignment = next(n.Alignment)
		}
		return nil
	})
}

func (e *Editor) selectionColor(background bool) (TextColor, bool) {
	if e.sel.Empty() {
		return spanColor(e.pending, background), false
	}
	a, b, _, _ := ordered(e.projection, e.sel)
	first := true
	mixed := false
	var value TextColor
	for _, l := range selectedLeaves(e.projection, e.sel) {
		start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
		if start >= end || !editableInline(l.Node.Kind) {
			continue
		}
		c, m := colorCoverage(l.Node.Spans, start, end, background)
		if first {
			value = c
			first = false
		} else {
			mixed = mixed || value != c
		}
		mixed = mixed || m
	}
	return value, mixed
}

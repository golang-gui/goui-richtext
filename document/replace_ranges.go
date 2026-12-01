package document

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// ReplaceTextRanges replaces non-overlapping, leaf-local search results as one
// history entry. Replacement is literal and inherits each match's first
// character, independent of the document caret or the search field's focus.
func (e *Editor) ReplaceTextRanges(ranges []Selection, text string) error {
	if !utf8.ValidString(text) {
		return errors.New("document: invalid replacement UTF-8")
	}
	if len(ranges) == 0 {
		return nil
	}
	text = normalizeText(text)
	ranges = slices.Clone(ranges)
	p := e.projection
	for i, r := range ranges {
		if _, err := p.Offset(r.Anchor); err != nil {
			return err
		}
		if _, err := p.Offset(r.Caret); err != nil {
			return err
		}
		if r.Anchor.Node != r.Caret.Node || r.Empty() {
			return errors.New("document: replacement must be a nonempty leaf range")
		}
		_, _, a, b := ordered(p, r)
		n := p.Leaves[findLeaf(p, a.Node)].Node
		for _, in := range n.Inlines {
			if in.Offset < b.Offset && in.Offset+len(ObjectText) > a.Offset {
				return errors.New("document: search replacement intersects an object")
			}
		}
		ranges[i] = Selection{a, b}
	}
	slices.SortFunc(ranges, func(a, b Selection) int {
		x, _ := p.Offset(a.Anchor)
		y, _ := p.Offset(b.Anchor)
		return x - y
	})
	for i := 1; i < len(ranges); i++ {
		a, _ := p.Offset(ranges[i-1].Caret)
		b, _ := p.Offset(ranges[i].Anchor)
		if a > b {
			return errors.New("document: overlapping replacements")
		}
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		pending := e.pending
		defer func() { e.pending = pending }()
		for i := len(ranges) - 1; i >= 0; i-- {
			r := ranges[i]
			at := findLeaf(p, r.Anchor.Node)
			leaf := &p.Leaves[at]
			leaf.Node = *nodeAt(d, leaf.Path)
			leaf.End = leaf.Start + len(leaf.Node.Text)
			if len(leaf.Node.Spans) == 0 && len(leaf.Node.Inlines) == 0 && len(leaf.Node.HardBreaks) == 0 && !strings.ContainsRune(text, '\n') {
				// Dense plain-text replace-all is linear in this leaf, rather
				// than copying its entire suffix once for every match.
				first := i
				for first > 0 && ranges[first-1].Anchor.Node == r.Anchor.Node {
					first--
				}
				var out strings.Builder
				cursor := 0
				for _, item := range ranges[first : i+1] {
					out.WriteString(leaf.Node.Text[cursor:item.Anchor.Offset])
					out.WriteString(text)
					cursor = item.Caret.Offset
				}
				out.WriteString(leaf.Node.Text[cursor:])
				nodeAt(d, leaf.Path).Text = out.String()
				pos := Position{Node: r.Anchor.Node, Offset: ranges[first].Anchor.Offset + len(text)}
				*s = Selection{pos, pos}
				i = first
				continue
			}
			e.pending = characterMarks(leaf.Node, r.Anchor.Offset)
			var wrappers []Span
			if text != "" {
				for _, sp := range leaf.Node.Spans {
					if sp.RawHTMLOpen != "" && sp.Start == r.Anchor.Offset && sp.End == r.Caret.Offset {
						sp.End = sp.Start + len(text)
						wrappers = append(wrappers, sp)
					}
				}
			}
			if err := e.replaceProjected(d, &r, text, p); err != nil {
				return err
			}
			if len(wrappers) > 0 {
				n := nodeAt(d, leaf.Path)
				n.Spans = NormalizeSpans(n.Text, append(n.Spans, wrappers...))
			}
			*s = r
		}
		return nil
	})
}

func characterMarks(n Node, at int) Span {
	marks := Span{}
	for _, sp := range n.Spans {
		if sp.Start <= at && at < sp.End {
			marks.Bold = marks.Bold || sp.Bold
			marks.Italic = marks.Italic || sp.Italic
			marks.Strike = marks.Strike || sp.Strike
			marks.Underline = marks.Underline || sp.Underline
			marks.Code = marks.Code || sp.Code
			if sp.HasLink() {
				marks.Link, marks.LinkTitle, marks.LinkPresent = sp.Link, sp.LinkTitle, sp.LinkPresent
			}
		}
	}
	marks.Foreground, marks.Background = ColorAt(n.Spans, at)
	return marks
}

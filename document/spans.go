package document

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Attr is an independent inline attribute addressable by the toolbar.
type Attr uint8

const (
	AttrBold Attr = iota + 1
	AttrItalic
	AttrStrike
	AttrCode
	AttrLink
	AttrUnderline
)

// Span is a half-open [Start, End) byte range of Node.Text carrying inline
// attributes. Spans of different attributes may overlap arbitrarily; spans
// carrying the same attribute never need to be merged for correctness. Link is
// a URL, not a display string, and overlapping link spans are prevented by
// SetLink.
type Span struct {
	Start, End             int
	Foreground, Background TextColor
	Bold                   bool
	Italic                 bool
	Strike                 bool
	Underline              bool
	Code                   bool
	Link                   string
	LinkTitle              string
	LinkPresent            bool
	// RawHTMLOpen/Close retain a visually neutral HTML wrapper that cannot be
	// discarded when surrounding rich text is edited. They are separate from
	// visual marks; Depth orders nested wrappers with identical text ranges.
	RawHTMLOpen, RawHTMLClose string
	RawHTMLDepth              int
}

// HasLink distinguishes an empty-target link from the absence of a link.
func (s Span) HasLink() bool { return s.LinkPresent || s.Link != "" }

// Empty reports whether the span covers no bytes.
func (s Span) Empty() bool { return s.End <= s.Start }

// Attr reports whether attribute a is set on the span.
func (s Span) Attr(a Attr) bool {
	switch a {
	case AttrBold:
		return s.Bold
	case AttrItalic:
		return s.Italic
	case AttrStrike:
		return s.Strike
	case AttrUnderline:
		return s.Underline
	case AttrCode:
		return s.Code
	case AttrLink:
		return s.HasLink()
	}
	return false
}

// hasAnyAttrs reports whether the span carries at least one attribute;
// attribute-less spans are meaningless and dropped by normalization.
func (s Span) hasAnyAttrs() bool {
	return s.Foreground.Set || s.Background.Set || s.Bold || s.Italic || s.Strike || s.Underline || s.Code || s.HasLink() || s.RawHTMLOpen != ""
}

func (s *Span) setAttr(a Attr, v bool) {
	switch a {
	case AttrBold:
		s.Bold = v
	case AttrItalic:
		s.Italic = v
	case AttrStrike:
		s.Strike = v
	case AttrUnderline:
		s.Underline = v
	case AttrCode:
		s.Code = v
	case AttrLink:
		if !v {
			s.Link = ""
			s.LinkPresent = false
			s.LinkTitle = ""
		}
	}
}

// NormalizeSpans clamps spans to [0, len(text)], drops empty and out-of-range
// spans, sorts by position and merges adjacent spans with identical
// attributes. It does not resolve overlaps between different attributes.
func NormalizeSpans(text string, spans []Span) []Span {
	var expanded []Span
	for _, s := range spans {
		start, end := min(max(0, s.Start), len(text)), min(max(0, s.End), len(text))
		if !s.Code || start >= end || !strings.ContainsAny(text[start:end], "\n\ufffc") {
			expanded = append(expanded, s)
			continue
		}
		other := s
		other.Code = false
		if other.hasAnyAttrs() {
			expanded = append(expanded, other)
		}
		for at := start; at < end; {
			next := end
			if i := strings.IndexAny(text[at:end], "\n\ufffc"); i >= 0 {
				next = at + i
			}
			if next > at {
				expanded = append(expanded, Span{Start: at, End: next, Code: true})
			}
			if next == end {
				break
			}
			_, size := utf8.DecodeRuneInString(text[next:end])
			at = next + size
		}
	}
	return normalizeSpans(len(text), expanded)
}

// normalizeSpans sorts, drops empty and attribute-less spans and merges
// spans of the same attribute signature whose ranges touch or overlap
// (overlapping identical attributes are semantically one run). When n >= 0,
// spans are additionally clamped to [0, n).
func normalizeSpans(n int, spans []Span) []Span {
	type spanKey struct {
		bold, italic, strike, underline, code, present bool
		link, title                                    string
		foreground, background                         TextColor
	}
	groups := make(map[spanKey][]Span, len(spans))
	var markup []Span
	for _, s := range spans {
		if n >= 0 {
			s.Start = max(0, min(s.Start, n))
			s.End = max(0, min(s.End, n))
		}
		if s.Start >= s.End || !s.hasAnyAttrs() {
			continue
		}
		if s.RawHTMLOpen != "" {
			// Distinct neighboring wrappers must not merge, even when their
			// spelling and visible attributes happen to be the same.
			markup = append(markup, s)
			continue
		}
		k := spanKey{s.Bold, s.Italic, s.Strike, s.Underline, s.Code, s.LinkPresent, s.Link, s.LinkTitle, s.Foreground, s.Background}
		groups[k] = append(groups[k], s)
	}
	out := markup
	for _, group := range groups {
		slices.SortFunc(group, func(a, b Span) int { return cmpSpanPos(a, b) })
		merged := group[:0]
		for _, s := range group {
			if len(merged) > 0 {
				last := &merged[len(merged)-1]
				if s.Start <= last.End {
					last.End = max(last.End, s.End)
					continue
				}
			}
			merged = append(merged, s)
		}
		out = append(out, merged...)
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b Span) int { return cmpSpanPos(a, b) })
	return out
}

// cmpSpanPos orders spans by Start, End, then attribute signature so ordering
// stays deterministic for spans covering identical ranges.
func cmpSpanPos(a, b Span) int {
	if c := cmpInt(a.Start, b.Start); c != 0 {
		return c
	}
	if c := cmpInt(a.End, b.End); c != 0 {
		return c
	}
	return cmpSpanAttrs(a, b)
}

func cmpSpanAttrs(a, b Span) int {
	if c := cmpInt(a.RawHTMLDepth, b.RawHTMLDepth); c != 0 {
		return c
	}
	if c := cmpString(a.RawHTMLOpen, b.RawHTMLOpen); c != 0 {
		return c
	}
	if c := cmpString(a.RawHTMLClose, b.RawHTMLClose); c != 0 {
		return c
	}
	for _, pair := range [][2]bool{{a.Bold, b.Bold}, {a.Italic, b.Italic}, {a.Strike, b.Strike}, {a.Underline, b.Underline}, {a.Code, b.Code}, {a.LinkPresent, b.LinkPresent}} {
		switch {
		case pair[0] && !pair[1]:
			return 1
		case !pair[0] && pair[1]:
			return -1
		}
	}
	if c := cmpString(a.Link, b.Link); c != 0 {
		return c
	}
	if c := cmpString(a.LinkTitle, b.LinkTitle); c != 0 {
		return c
	}
	for _, pair := range [][2]TextColor{{a.Foreground, b.Foreground}, {a.Background, b.Background}} {
		x, y := pair[0], pair[1]
		if x.Set != y.Set {
			if x.Set {
				return 1
			}
			return -1
		}
		for _, v := range [][2]uint8{{x.Value.R, y.Value.R}, {x.Value.G, y.Value.G}, {x.Value.B, y.Value.B}, {x.Value.A, y.Value.A}} {
			if c := cmpInt(int(v[0]), int(v[1])); c != 0 {
				return c
			}
		}
	}
	return 0
}

func cmpString(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// ShiftSpans maps spans through a text edit that replaces [start, end) with
// replLen bytes. Endpoints inside the removed region collapse to start, so a
// span wholly replaced by the edit disappears; an insertion exactly at a span
// boundary extends the span only when the caret is at its End, matching the
// common "typing right after a bold run stays bold" behavior.
func ShiftSpans(spans []Span, start, end int, replLen int, newLen int) []Span {
	if end < start {
		start, end = end, start
	}
	delta := replLen - (end - start)
	mapPos := func(p int) int {
		switch {
		case p < start:
			return p
		case p < end:
			return start
		default:
			return p + delta
		}
	}
	out := make([]Span, 0, len(spans))
	for _, s := range spans {
		s.Start = mapPos(s.Start)
		s.End = mapPos(s.End)
		s.Start = max(0, min(s.Start, newLen))
		s.End = max(0, min(s.End, newLen))
		if s.Start < s.End {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SplitSpans splits spans at pos, used when a block is split into two.
// Attribute runs are duplicated across the cut so each side keeps its styling.
func SplitSpans(spans []Span, pos int) (before, after []Span) {
	for _, s := range spans {
		if s.Start < pos {
			b := s
			b.End = min(s.End, pos)
			if b.Start < b.End {
				before = append(before, b)
			}
		}
		if s.End > pos {
			a := s
			a.Start = max(s.Start, pos)
			if a.Start < a.End {
				after = append(after, a)
			}
		}
	}
	return before, after
}

// HasAttr reports whether every byte in [start, end) carries attribute a.
// An empty range reports false; callers that want caret semantics use AttrAt.
func HasAttr(spans []Span, start, end int, a Attr) bool {
	if start >= end {
		return false
	}
	pos := start
	for _, s := range spans {
		if !s.Attr(a) || s.End <= pos {
			continue
		}
		if s.Start > pos {
			return false
		}
		pos = min(s.End, end)
		if pos >= end {
			return true
		}
	}
	return pos >= end
}

// AttrAt reports the caret/selection-adjacent state of attribute a: true when
// pos lies strictly inside a covering span or exactly at its start, so the
// toolbar shows the active run the caret is about to extend.
func AttrAt(spans []Span, pos int, a Attr) bool {
	for _, s := range spans {
		if !s.Attr(a) || s.Empty() {
			continue
		}
		if (s.Start < pos && pos < s.End) || s.Start == pos {
			return true
		}
	}
	return false
}

// ToggleAttr adds attribute a to [start, end) when some byte lacks it, and
// removes it from the whole range when every byte already carries it.
// Attribute spans may overlap spans of other attributes; the same attribute
// is never applied twice to the same byte range.
//
// AttrLink is not a toggle: links carry a URL, so use SetLink instead.
func ToggleAttr(textLen int, spans []Span, start, end int, a Attr) []Span {
	if start >= end || a == AttrLink {
		return spans
	}
	if HasAttr(spans, start, end, a) {
		return removeAttr(textLen, spans, start, end, a)
	}
	out := append([]Span(nil), spans...)
	out = append(out, Span{Start: start, End: end}.withAttr(a, true))
	return normalizeSpans(textLen, out)
}

func (s Span) withAttr(a Attr, v bool) Span {
	s.setAttr(a, v)
	return s
}

// removeAttr strips attribute a from [start, end), splitting covering spans.
func removeAttr(textLen int, spans []Span, start, end int, a Attr) []Span {
	var out []Span
	for _, s := range spans {
		if !s.Attr(a) || s.End <= start || s.Start >= end {
			out = append(out, s)
			continue
		}
		// Left remainder keeps every attribute.
		if s.Start < start {
			l := s
			l.End = start
			out = append(out, l)
		}
		// Middle keeps attributes except a.
		m := s
		m.Start = max(s.Start, start)
		m.End = min(s.End, end)
		m.setAttr(a, false)
		if !m.Empty() {
			out = append(out, m)
		}
		// Right remainder keeps every attribute.
		if s.End > end {
			r := s
			r.Start = end
			out = append(out, r)
		}
	}
	return normalizeSpans(textLen, out)
}

// SetLink sets link on [start, end), trimming any link attributes the new
// range would overlap so link spans never overlap, or removes link attributes
// when link is empty.
func SetLink(textLen int, spans []Span, start, end int, link string) []Span {
	if start >= end {
		return spans
	}
	if link == "" {
		return removeAttr(textLen, spans, start, end, AttrLink)
	}
	out := removeAttr(textLen, spans, start, end, AttrLink)
	out = append(out, Span{Start: start, End: end, Link: link})
	return normalizeSpans(textLen, out)
}

// LinkAt returns the link covering pos, if any.
func LinkAt(spans []Span, pos int) (string, bool) {
	for _, s := range spans {
		if s.HasLink() && s.Start <= pos && pos < s.End {
			return s.Link, true
		}
	}
	return "", false
}

// ClearTextFormatting removes visual inline marks in the selected text. Links,
// neutral HTML metadata, objects and block structure are separate semantics.
// At a caret it clears only future input, without changing neighboring text.
func (e *Editor) ClearTextFormatting() error {
	if !e.State().CanFormat {
		return ErrUnavailable
	}
	if e.sel.Empty() {
		e.pending = clearVisualMarks(e.pending)
		e.BreakGroup()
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
				if sp.End <= start || sp.Start >= end {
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
				sp.Start, sp.End = max(start, sp.Start), min(end, sp.End)
				out = append(out, clearVisualMarks(sp))
			}
			n.Spans = NormalizeSpans(n.Text, out)
		}
		return nil
	})
}

func clearVisualMarks(sp Span) Span {
	sp.Bold, sp.Italic, sp.Strike, sp.Underline, sp.Code = false, false, false, false, false
	sp.Foreground, sp.Background = TextColor{}, TextColor{}
	return sp
}

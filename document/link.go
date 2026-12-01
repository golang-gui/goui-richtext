package document

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Link identifies one contiguous link in a text node, using UTF-8 byte offsets.
// Formatting runs with the same URL and title belong to the same link.
// A Link is a snapshot, not a live reference into a changing document.
type Link struct {
	Node       uint64
	Start, End int
	URL, Title string
}

// LinkAt returns the link at pos. At a boundary the link on the right wins;
// otherwise a link ending at pos is returned for caret-based commands.
func (e *Editor) LinkAt(pos Position) (Link, bool) {
	p := e.projection
	i := findLeaf(p, pos.Node)
	if i < 0 || !boundary(p.Leaves[i].Node.Text, pos.Offset) {
		return Link{}, false
	}
	return linkAt(p.Leaves[i].Node, pos.Offset)
}

func linkAt(n Node, offset int) (Link, bool) {
	var found Span
	for _, s := range n.Spans {
		if s.HasLink() && s.Start <= offset && offset < s.End {
			found = s
			break
		}
	}
	if !found.HasLink() {
		for _, s := range n.Spans {
			if s.HasLink() && s.End == offset {
				found = s
				break
			}
		}
	}
	if !found.HasLink() {
		return Link{}, false
	}
	l := Link{Node: n.ID, Start: found.Start, End: found.End, URL: found.Link, Title: found.LinkTitle}
	for {
		before := l
		for _, s := range n.Spans {
			if s.Link == l.URL && s.LinkTitle == l.Title && s.Start <= l.End && s.End >= l.Start {
				l.Start, l.End = min(l.Start, s.Start), max(l.End, s.End)
			}
		}
		if l == before {
			return l, true
		}
	}
}

func validateLink(url, title string) error {
	if !utf8.ValidString(url) || !utf8.ValidString(title) || strings.ContainsAny(url+title, "\r\n") {
		return errors.New("document: link must be valid single-line UTF-8")
	}
	return nil
}

// UpdateLink changes exactly the supplied link, preserving text, other marks
// and selection. An empty URL removes the link. A stale target is unavailable.
// The entire operation is one undo unit; no temporary selection is published.
func (e *Editor) UpdateLink(target Link, url, title string) error {
	if err := validateLink(url, title); err != nil {
		return err
	}
	p := e.projection
	i := findLeaf(p, target.Node)
	if i < 0 {
		return ErrUnavailable
	}
	current, ok := linkAt(p.Leaves[i].Node, target.Start)
	if !ok || current != target {
		return ErrUnavailable
	}
	if target.URL == url && target.Title == title {
		return nil
	}
	return e.change(false, func(d *Document, _ *Selection) error {
		n := nodeAt(d, p.Leaves[i].Path)
		n.Spans = removeAttr(len(n.Text), n.Spans, target.Start, target.End, AttrLink)
		if url != "" {
			n.Spans = NormalizeSpans(n.Text, append(n.Spans, Span{Start: target.Start, End: target.End, Link: url, LinkTitle: title}))
		}
		return nil
	})
}

// InsertLink inserts visible linked text, or links the current selection when
// text matches it. Existing rich content is retained in that case. The caret
// ends after the link and subsequent typing is unlinked. One undo restores both
// content and selection; no temporary selection is published.
func (e *Editor) InsertLink(text, url, title string) error {
	return e.applyVisibleLink(e.sel, text, url, title, false)
}

// EditLink also permits changing a link's visible text in one history entry.
// Metadata-only edits retain all formatting and the original caret/selection.
func (e *Editor) EditLink(target Link, text, url, title string) error {
	current, ok := e.LinkAt(Position{target.Node, target.Start})
	if !ok || current != target {
		return ErrUnavailable
	}
	return e.applyVisibleLink(Selection{Position{target.Node, target.Start}, Position{target.Node, target.End}}, text, url, title, true)
}

func (e *Editor) applyVisibleLink(selection Selection, text, url, title string, editing bool) error {
	if err := validateLink(url, title); err != nil {
		return err
	}
	if url == "" {
		return errors.New("document: link address is required")
	}
	p := e.projection
	a, b, start, end := ordered(p, selection)
	same := a < b && text == p.Text[a:b]
	if !same && (!utf8.ValidString(text) || text == "" || strings.ContainsAny(text, "\r\n") || strings.Contains(text, ObjectText)) {
		return errors.New("document: link text must be nonempty single-line text")
	}
	leaves := selectedLeaves(p, selection)
	for _, l := range leaves {
		if !editableInline(l.Node.Kind) {
			return ErrUnavailable
		}
	}
	// Renaming a multi-block/object selection would silently discard structure.
	if !same && (start.Node != end.Node || strings.Contains(p.Text[a:b], ObjectText)) {
		return ErrUnavailable
	}
	insertMarks := e.pending
	if editing && !same {
		// Dialog edits address a link snapshot and need not have moved the
		// document caret into it. Inherit from the link's first character,
		// rather than formatting at an unrelated caret or the dialog's focus.
		n := p.Leaves[findLeaf(p, start.Node)].Node
		_, size := utf8.DecodeRuneInString(n.Text[start.Offset:])
		insertMarks = Span{}
		for _, attr := range []Attr{AttrBold, AttrItalic, AttrStrike, AttrUnderline, AttrCode} {
			insertMarks.setAttr(attr, HasAttr(n.Spans, start.Offset, start.Offset+size, attr))
		}
		insertMarks.Foreground, insertMarks.Background = ColorAt(n.Spans, start.Offset)
	}
	err := e.change(false, func(d *Document, s *Selection) error {
		linked := selection
		if !same {
			pending := e.pending
			e.pending = insertMarks
			err := e.replace(d, &linked, text)
			e.pending = pending
			if err != nil {
				return err
			}
			// replace operates on its supplied range, not the current caret.
			linked.Anchor = Position{linked.Caret.Node, linked.Caret.Offset - len(text)}
		}
		projected := d.Project()
		left, right, _, tail := ordered(projected, linked)
		for _, l := range selectedLeaves(projected, linked) {
			lo, hi := max(left, l.Start)-l.Start, min(right, l.End)-l.Start
			if lo >= hi {
				continue
			}
			n := nodeAt(d, l.Path)
			n.Spans = removeAttr(len(n.Text), n.Spans, lo, hi, AttrLink)
			n.Spans = NormalizeSpans(n.Text, append(n.Spans, Span{Start: lo, End: hi, Link: url, LinkTitle: title}))
		}
		if !editing || !same {
			*s = Selection{tail, tail}
		}
		return nil
	})
	if err == nil && (!editing || !same) {
		e.pending.Link, e.pending.LinkTitle, e.pending.LinkPresent = "", "", false
		e.group = false
	}
	return err
}

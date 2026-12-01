package document

import (
	"unicode"
	"unicode/utf8"
)

// A collapsed formatting command edits an existing style run first, then the
// word at the caret. Empty paragraphs and whitespace keep pending formatting.
// The caret stays collapsed throughout; the inferred range is never published
// as a user selection or exposed as Markdown delimiters.
func (e *Editor) formatScope(attr Attr) (Selection, bool) {
	leaf := e.projection.Leaves[findLeaf(e.projection, e.sel.Caret.Node)].Node
	pos := e.sel.Caret.Offset
	marked := e.pending.Attr(attr)
	if pos > 0 {
		_, size := utf8.DecodeLastRuneInString(leaf.Text[:pos])
		marked = marked || HasAttr(leaf.Spans, pos-size, pos, attr)
	}
	if marked {
		start, end := -1, -1
		for _, sp := range leaf.Spans {
			if !sp.Attr(attr) {
				continue
			}
			if start < 0 || sp.Start > end {
				if start >= 0 && start <= pos && pos <= end {
					return Selection{Position{leaf.ID, start}, Position{leaf.ID, end}}, true
				}
				start, end = sp.Start, sp.End
			} else {
				end = max(end, sp.End)
			}
		}
		if start >= 0 && start <= pos && pos <= end {
			return Selection{Position{leaf.ID, start}, Position{leaf.ID, end}}, true
		}
	}
	word := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_' || r == '\'' || r == '’'
	}
	start, end := pos, pos
	for start > 0 {
		r, n := utf8.DecodeLastRuneInString(leaf.Text[:start])
		if !word(r) {
			break
		}
		start -= n
	}
	for end < len(leaf.Text) {
		r, n := utf8.DecodeRuneInString(leaf.Text[end:])
		if !word(r) {
			break
		}
		end += n
	}
	if start == end {
		return Selection{}, false
	}
	return Selection{Position{leaf.ID, start}, Position{leaf.ID, end}}, true
}

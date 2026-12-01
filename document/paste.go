package document

import (
	"slices"
	"strings"
)

// PasteText inserts literal clipboard text. Blank line pairs separate editable
// paragraphs, without interpreting inline Markdown syntax. Code and table cells
// keep their literal multiline text. The complete paste is one history step.
func (e *Editor) PasteText(text string) error {
	text = normalizeText(text)
	if text == "" {
		return nil
	}
	if rows, ok := tableClipboardRows(text); ok {
		if handled, err := e.pasteTableClipboard(rows); handled || err != nil {
			return err
		}
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		_, _, first, _ := ordered(p, *s)
		leaf := p.Leaves[findLeaf(p, first.Node)]
		if literalBlock(leaf.Node.Kind) || leaf.Node.Kind == TableCell || !strings.Contains(text, "\n\n") {
			if err := e.replace(d, s, text); err != nil {
				return err
			}
			e.softenPastedBreaks(d, s, len(text))
			return nil
		}
		parts := strings.Split(text, "\n\n")
		if err := e.replace(d, s, parts[0]); err != nil {
			return err
		}
		e.softenPastedBreaks(d, s, len(parts[0]))
		p = d.Project()
		leaf = p.Leaves[findLeaf(p, s.Caret.Node)]
		parentPath := leaf.Path[:len(leaf.Path)-1]
		if len(parentPath) > 0 && nodeAt(d, parentPath).Kind == ListItem {
			// Clipboard paragraphs are continuation paragraphs of this item.
			// Enter's sibling-item rule would invent extra list markers and
			// move the existing descendants to a different item.
			left, right := splitNode(leaf.Node, s.Caret.Offset, e.id())
			nodes := childrenAt(d, parentPath)
			at := leaf.Path[len(leaf.Path)-1]
			*nodes = slices.Replace(*nodes, at, at+1, left, right)
			pos := Position{Node: right.ID}
			*s = Selection{pos, pos}
		} else if err := e.split(d, s); err != nil {
			return err
		}
		p = d.Project()
		right := p.Leaves[findLeaf(p, s.Caret.Node)]
		middle := make([]Node, 0, len(parts)-2)
		for _, part := range parts[1 : len(parts)-1] {
			n := Node{ID: e.id(), Kind: right.Node.Kind, Level: right.Node.Level, Text: part}
			if n.Kind == Heading && strings.ContainsRune(part, '\n') {
				n.Kind, n.Level = Paragraph, 0
			}
			if len(part) > 0 && e.pending.hasAnyAttrs() {
				sp := e.pending
				sp.Start, sp.End = 0, len(part)
				n.Spans = NormalizeSpans(part, []Span{sp})
			}
			for at := range part {
				if part[at] == '\n' && (at == 0 || at+1 == len(part) || part[at-1] == '\n' || part[at+1] == '\n') {
					n.HardBreaks = append(n.HardBreaks, at)
				}
			}
			middle = append(middle, n)
		}
		parent := right.Path[:len(right.Path)-1]
		at := right.Path[len(right.Path)-1]
		if len(middle) > 0 {
			siblings := childrenAt(d, parent)
			*siblings = slices.Insert(*siblings, at, middle...)
		}
		last := parts[len(parts)-1]
		if err := e.replace(d, s, last); err != nil {
			return err
		}
		e.softenPastedBreaks(d, s, len(last))
		return nil
	})
}

func (e *Editor) softenPastedBreaks(d *Document, s *Selection, size int) {
	p := d.Project()
	leaf := p.Leaves[findLeaf(p, s.Caret.Node)]
	if leaf.Node.Kind != Paragraph {
		return
	}
	n := nodeAt(d, leaf.Path)
	start, end := s.Caret.Offset-size, s.Caret.Offset
	kept := n.HardBreaks[:0]
	for _, at := range n.HardBreaks {
		if at < start || at >= end || at == 0 || at+1 == len(n.Text) || n.Text[at-1] == '\n' || n.Text[at+1] == '\n' {
			kept = append(kept, at)
		}
	}
	n.HardBreaks = kept
	if len(kept) == 0 {
		n.HardBreaks = nil
	}
}

// ClipboardText uses paragraph boundaries for prose, preserving plain-text
// copy/paste without exposing Markdown markers. Table rows use TSV cell
// separators; list items keep line separators. Object alternatives stay intact.
func (p Projection) ClipboardText(start, end int) string {
	start, end = max(0, start), min(len(p.Text), end)
	if start >= end {
		return ""
	}
	var out strings.Builder
	grid := false
	for i, l := range p.Leaves {
		if i+1 < len(p.Leaves) && start <= l.End && l.End < end && l.Node.Kind == TableCell && leafTable(l) == leafTable(p.Leaves[i+1]) && leafTable(l) != 0 {
			grid = true
			break
		}
	}
	prose := func(l Leaf) bool {
		if l.Node.Kind != Paragraph && l.Node.Kind != Heading {
			return false
		}
		for _, a := range l.Ancestors {
			if a.Kind == ListItem {
				return false
			}
		}
		return true
	}
	for i, l := range p.Leaves {
		if l.End < start {
			continue
		}
		if l.Start >= end {
			break
		}
		a, b := max(start, l.Start)-l.Start, min(end, l.End)-l.Start
		var cell strings.Builder
		at := a
		for _, in := range l.Node.Inlines {
			if in.Offset >= a && in.Offset+len(ObjectText) <= b {
				cell.WriteString(l.Node.Text[at:in.Offset])
				cell.WriteString(in.Text)
				at = in.Offset + len(ObjectText)
			}
		}
		if at < b {
			cell.WriteString(l.Node.Text[at:b])
		}
		value := cell.String()
		if grid && l.Node.Kind == TableCell && strings.ContainsAny(value, "\t\n\"") {
			value = "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
		}
		out.WriteString(value)
		if i+1 < len(p.Leaves) && start <= l.End && l.End < end {
			if sameTableRow(l, p.Leaves[i+1]) {
				out.WriteByte('\t')
			} else {
				out.WriteByte('\n')
			}
			if prose(l) && prose(p.Leaves[i+1]) {
				out.WriteByte('\n')
			}
		}
	}
	return out.String()
}

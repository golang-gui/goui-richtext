package document

import (
	"errors"
	"slices"
	"strings"
)

func tableLocation(d *Document, s Selection) (tablePath []int, row, col int, ok bool) {
	return tableLocationInProjection(d.Project(), s)
}

func tableLocationInProjection(p Projection, s Selection) (tablePath []int, row, col int, ok bool) {
	if s.Anchor.Node != s.Caret.Node {
		return nil, 0, 0, false
	}
	i := findLeaf(p, s.Caret.Node)
	if i < 0 {
		return nil, 0, 0, false
	}
	l := p.Leaves[i]
	if l.Node.Kind != TableCell || len(l.Path) < 3 {
		return nil, 0, 0, false
	}
	return slices.Clone(l.Path[:len(l.Path)-2]), l.Path[len(l.Path)-2], l.Path[len(l.Path)-1], true
}
func (e *Editor) newRow(columns int) Node {
	row := Node{ID: e.id(), Kind: TableRow}
	for range columns {
		row.Children = append(row.Children, Node{ID: e.id(), Kind: TableCell})
	}
	return row
}

// InsertTable inserts a header and rows-1 body rows, preserving surrounding text.
func (e *Editor) InsertTable(rows, columns int) error {
	if rows < 1 || rows > 10000 || columns < 1 || columns > 64 {
		return errors.New("document: invalid table dimensions")
	}
	if !e.State().CanInsertTable {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if !s.Empty() {
			if err := e.replace(d, s, ""); err != nil {
				return err
			}
		}
		l := e.blockInsertionLeaf(d, s)
		left, right := splitNode(l.Node, s.Caret.Offset, e.id())
		table := Node{ID: e.id(), Kind: Table, Alignments: make([]Alignment, columns)}
		for range rows {
			row := e.newRow(columns)
			if len(table.Children) == 0 {
				for i := range row.Children {
					row.Children[i].Header = true
				}
			}
			table.Children = append(table.Children, row)
		}
		var replacement []Node
		if left.Text != "" {
			replacement = append(replacement, left)
		}
		right.Kind = Paragraph
		right.Level = 0
		right.Info = ""
		replacement = append(replacement, table, right)
		ns := childrenAt(d, l.Path[:len(l.Path)-1])
		at := l.Path[len(l.Path)-1]
		*ns = slices.Replace(*ns, at, at+1, replacement...)
		pos := Position{table.Children[0].Children[0].ID, 0}
		*s = Selection{pos, pos}
		return nil
	})
}
func (e *Editor) insertTableRow(d *Document, s *Selection, after bool) error {
	path, row, col, ok := tableLocation(d, *s)
	if !ok {
		return ErrUnavailable
	}
	table := nodeAt(d, path)
	at := row
	if after {
		at++
	}
	if at == 0 && rowAllHeaders(table.Children[0]) {
		at = 1
	}
	next := e.newRow(len(table.Alignments))
	table.Children = slices.Insert(table.Children, at, next)
	pos := Position{next.Children[col].ID, 0}
	*s = Selection{pos, pos}
	return nil
}
func (e *Editor) InsertTableRow(after bool) error {
	return e.change(false, func(d *Document, s *Selection) error { return e.insertTableRow(d, s, after) })
}
func (e *Editor) DeleteTableRow() error {
	return e.change(false, func(d *Document, s *Selection) error {
		path, row, col, ok := tableLocation(d, *s)
		if !ok {
			return ErrUnavailable
		}
		t := nodeAt(d, path)
		if len(t.Children) == 1 || row == 0 && rowAllHeaders(t.Children[0]) {
			return ErrUnavailable
		}
		table := nodeAt(d, path)
		table.Children = slices.Delete(table.Children, row, row+1)
		row = min(row, len(table.Children)-1)
		pos := Position{table.Children[row].Children[col].ID, 0}
		*s = Selection{pos, pos}
		return nil
	})
}
func (e *Editor) InsertTableColumn(after bool) error {
	return e.change(false, func(d *Document, s *Selection) error {
		path, row, col, ok := tableLocation(d, *s)
		if !ok {
			return ErrUnavailable
		}
		table := nodeAt(d, path)
		if after {
			col++
		}
		table.Alignments = slices.Insert(table.Alignments, col, AlignDefault)
		for i := range table.Children {
			r := &table.Children[i]
			r.Children = slices.Insert(r.Children, col, Node{ID: e.id(), Kind: TableCell, Header: rowAllHeaders(*r)})
		}
		pos := Position{table.Children[row].Children[col].ID, 0}
		*s = Selection{pos, pos}
		return nil
	})
}
func (e *Editor) DeleteTableColumn() error {
	return e.change(false, func(d *Document, s *Selection) error {
		path, row, col, ok := tableLocation(d, *s)
		if !ok {
			return ErrUnavailable
		}
		table := nodeAt(d, path)
		if len(table.Alignments) == 1 {
			return ErrUnavailable
		}
		table.Alignments = slices.Delete(table.Alignments, col, col+1)
		for i := range table.Children {
			r := &table.Children[i]
			r.Children = slices.Delete(r.Children, col, col+1)
		}
		col = min(col, len(table.Alignments)-1)
		pos := Position{table.Children[row].Children[col].ID, 0}
		*s = Selection{pos, pos}
		return nil
	})
}
func (e *Editor) SetColumnAlignment(a Alignment) error {
	if a > AlignRight {
		return errors.New("document: invalid table alignment")
	}
	return e.change(false, func(d *Document, s *Selection) error {
		path, _, col, ok := tableLocation(d, *s)
		if !ok {
			return ErrUnavailable
		}
		nodeAt(d, path).Alignments[col] = a
		return nil
	})
}

// MoveTableCell selects the destination cell's text for replacement, without
// history. A multi-cell text range navigates from its ordered edge; a range
// already reaching that table edge stays selected. Forward from one final cell
// creates one body row; Shift+Tab at the first cell leaves selection unchanged.
func (e *Editor) MoveTableCell(forward bool) error {
	origin := e.sel
	multiple := origin.Anchor.Node != origin.Caret.Node
	if multiple {
		_, _, start, end := ordered(e.projection, origin)
		first := e.projection.Leaves[findLeaf(e.projection, start.Node)]
		last := e.projection.Leaves[findLeaf(e.projection, end.Node)]
		if leafTable(first) == 0 || leafTable(first) != leafTable(last) {
			// A range crossing the table's boundary has no table-local target.
			return nil
		}
		edge := start
		if forward {
			edge = end
		}
		origin = Selection{edge, edge}
	}
	path, row, col, ok := tableLocationInProjection(e.projection, origin)
	if !ok {
		return ErrUnavailable
	}
	table := nodeAt(&e.doc, path)
	if forward && row == len(table.Children)-1 && col == len(table.Alignments)-1 {
		if multiple {
			return nil
		}
		return e.change(false, func(d *Document, s *Selection) error {
			if err := e.insertTableRow(d, s, true); err != nil {
				return err
			}
			// Tab wraps to column zero; explicit Insert Row keeps its column.
			n := nodeAt(d, path).Children[row+1].Children[0]
			pos := Position{Node: n.ID}
			*s = Selection{pos, pos}
			return nil
		})
	}
	index := row*len(table.Alignments) + col
	if forward {
		index++
	} else {
		index--
	}
	if index < 0 {
		return nil
	}
	n := table.Children[index/len(table.Alignments)].Children[index%len(table.Alignments)]
	pos := Position{n.ID, 0}
	return e.SetSelection(Selection{pos, Position{n.ID, len(n.Text)}})
}

// EnterTable moves down in the same column and selects the destination cell's
// contents. On the last row it continues after the table, preserving its grid.
func (e *Editor) EnterTable() error {
	path, row, col, ok := tableLocationInProjection(e.projection, e.sel)
	if !ok {
		return ErrUnavailable
	}
	table := nodeAt(&e.doc, path)
	if row+1 < len(table.Children) {
		n := table.Children[row+1].Children[col]
		return e.SetSelection(Selection{Position{n.ID, 0}, Position{n.ID, len(n.Text)}})
	}
	parent := path[:len(path)-1]
	at := path[len(path)-1] + 1
	nodes := *childrenAt(&e.doc, parent)
	if at < len(nodes) && nodes[at].Kind == Paragraph {
		pos := Position{Node: nodes[at].ID}
		return e.SetSelection(Selection{pos, pos})
	}
	return e.change(false, func(d *Document, s *Selection) error {
		n := Node{ID: e.id(), Kind: Paragraph}
		ns := childrenAt(d, parent)
		*ns = slices.Insert(*ns, at, n)
		pos := Position{Node: n.ID}
		*s = Selection{pos, pos}
		return nil
	})
}
func (e *Editor) replaceCells(d *Document, s *Selection, p Projection, li, ri int, a, b Position, text string) error {
	removed := make(map[uint64]bool)
	for _, id := range fullySelectedTables(p, *s) {
		removed[id] = true
	}
	replacingTable := text != "" && removed[leafTable(p.Leaves[li])]
	for i := li; i <= ri; i++ {
		l := p.Leaves[i]
		start, end := 0, len(l.Node.Text)
		if i == li {
			start = a.Offset
		}
		if i == ri {
			end = b.Offset
		}
		insert := ""
		if i == li && !replacingTable {
			insert = text
		}
		if start == end && insert == "" && i == ri {
			continue
		}
		if l.Node.Kind != TableCell && start == 0 && end == len(l.Node.Text) && insert == "" {
			removed[l.Node.ID] = true
			continue
		}
		n := nodeAt(d, l.Path)
		n.Text = l.Node.Text[:start] + insert + l.Node.Text[end:]
		spans := clipSpans(l.Node.Spans, 0, start, 0)
		if insert != "" && editableInline(l.Node.Kind) && e.pending.hasAnyAttrs() {
			sp := e.pending
			sp.Start, sp.End = start, start+len(insert)
			spans = append(spans, sp)
		}
		spans = append(spans, clipSpans(l.Node.Spans, end, len(l.Node.Text), start+len(insert)-end)...)
		n.Spans = NormalizeSpans(n.Text, spans)
		n.Spans = NormalizeSpans(n.Text, append(withoutRetainedHTML(n.Spans), retainedHTMLAfterEdit(l.Node.Spans, start, end, len(insert))...))
		n.Inlines = append(sliceInlines(l.Node.Inlines, 0, start, 0), sliceInlines(l.Node.Inlines, end, len(l.Node.Text), start+len(insert)-end)...)
		n.HardBreaks = breaksAfter(l.Node.HardBreaks, start, end, insert)
		if n.Kind == Rule && n.Text != "" {
			n.Kind = Paragraph
		}
		if n.Kind == Heading && strings.ContainsRune(n.Text, '\n') {
			n.Kind = Paragraph
			n.Level = 0
		}
		if n.Kind == CodeBlock || n.Kind == HTMLBlock {
			n.Spans = nil
			n.HardBreaks = nil
		}
	}
	pos := Position{a.Node, a.Offset + len(text)}
	if replacingTable {
		n := Node{ID: e.id(), Kind: Paragraph, Text: text}
		sp := e.pending
		sp.Start, sp.End = 0, len(text)
		if sp.hasAnyAttrs() {
			n.Spans = NormalizeSpans(text, []Span{sp})
		}
		n.HardBreaks = breaksAfter(nil, 0, 0, text)
		path := p.Leaves[li].Path[:len(p.Leaves[li].Path)-2]
		ns := childrenAt(d, path[:len(path)-1])
		*ns = slices.Insert(*ns, path[len(path)-1], n)
		pos = Position{n.ID, len(text)}
	}
	if len(removed) > 0 {
		d.Children = removeNodes(d.Children, removed)
	}
	if len(d.Children) == 0 {
		d.Children = []Node{{ID: e.id(), Kind: Paragraph}}
	}
	next := d.Project()
	if _, err := next.Offset(pos); err != nil {
		pos = next.Position(min(p.Leaves[li].Start+a.Offset, len(next.Text)))
	}
	*s = Selection{pos, pos}
	return nil
}

func rowAllHeaders(row Node) bool {
	for _, cell := range row.Children {
		if !cell.Header {
			return false
		}
	}
	return len(row.Children) > 0
}

package document

import "strings"

// TSV is unambiguous only when a tab is present. Plain multiline text remains
// one cell; quoted TSV fields can contain tabs, line breaks and doubled quotes.
func tableClipboardRows(text string) ([][]string, bool) {
	if !strings.ContainsRune(text, '\t') {
		return nil, false
	}
	text = strings.TrimSuffix(text, "\n")
	var rows [][]string
	var row []string
	var value strings.Builder
	quoted, closed, first := false, false, true
	flush := func() { row = append(row, value.String()); value.Reset(); closed, first = false, true }
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if quoted {
			if ch == '"' {
				if i+1 < len(text) && text[i+1] == '"' {
					value.WriteByte('"')
					i++
				} else {
					quoted, closed = false, true
				}
			} else {
				value.WriteByte(ch)
			}
			continue
		}
		if ch == '\t' || ch == '\n' {
			flush()
			if len(row) > 64 {
				return nil, false
			}
			if ch == '\n' {
				rows = append(rows, row)
				row = nil
				if len(rows) > 10000 {
					return nil, false
				}
			}
		} else if first && ch == '"' {
			quoted, first = true, false
		} else {
			if closed {
				return nil, false
			}
			value.WriteByte(ch)
			first = false
		}
	}
	if quoted {
		return nil, false
	}
	flush()
	rows = append(rows, row)
	if len(row) > 64 || len(rows) > 10000 {
		return nil, false
	}
	return rows, true
}

func (e *Editor) pasteTableClipboard(rows [][]string) (bool, error) {
	p := e.projection
	_, _, first, last := ordered(p, e.sel)
	a, b := p.Leaves[findLeaf(p, first.Node)], p.Leaves[findLeaf(p, last.Node)]
	if leafTable(a) == 0 || leafTable(a) != leafTable(b) {
		return false, nil
	}
	path, row, col, ok := tableLocationInProjection(p, Selection{first, first})
	if !ok {
		return false, nil
	}
	columns := 0
	for _, cells := range rows {
		columns = max(columns, len(cells))
	}
	if row+len(rows) > 10000 || col+columns > 64 {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		table := nodeAt(d, path)
		for len(table.Alignments) < col+columns {
			table.Alignments = append(table.Alignments, AlignDefault)
		}
		for i := range table.Children {
			r := &table.Children[i]
			header := i == 0 && rowAllHeaders(*r)
			for len(r.Children) < len(table.Alignments) {
				r.Children = append(r.Children, Node{ID: e.id(), Kind: TableCell, Header: header})
			}
		}
		for len(table.Children) < row+len(rows) {
			table.Children = append(table.Children, e.newRow(len(table.Alignments)))
		}
		for i, cells := range rows {
			for j := 0; j < columns; j++ {
				n := &table.Children[row+i].Children[col+j]
				n.Text = ""
				if j < len(cells) {
					n.Text = cells[j]
				}
				n.Spans, n.Inlines, n.HardBreaks = nil, nil, nil
				for at := range n.Text {
					if n.Text[at] == '\n' {
						n.HardBreaks = append(n.HardBreaks, at)
					}
				}
			}
		}
		last := table.Children[row+len(rows)-1].Children[col+columns-1]
		pos := Position{Node: last.ID, Offset: len(last.Text)}
		*s = Selection{pos, pos}
		return nil
	})
}

func sameTableRow(a, b Leaf) bool {
	if a.Node.Kind != TableCell || b.Node.Kind != TableCell {
		return false
	}
	for _, x := range a.Ancestors {
		if x.Kind == TableRow {
			for _, y := range b.Ancestors {
				if y.Kind == TableRow {
					return x.ID == y.ID
				}
			}
		}
	}
	return false
}

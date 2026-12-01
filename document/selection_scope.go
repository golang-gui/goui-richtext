package document

// SelectAllTextRange returns the innermost useful text selection. Literal code
// always owns its text; table cells expand to all cell text and then the whole
// document. Structural table selection is tracked by the presentation layer.
func (e *Editor) SelectAllTextRange() Selection {
	p := e.projection
	s := e.sel
	a, b := findLeaf(p, s.Anchor.Node), findLeaf(p, s.Caret.Node)
	if a == b {
		l := p.Leaves[a]
		local := Selection{Position{l.Node.ID, 0}, Position{l.Node.ID, len(l.Node.Text)}}
		if l.Node.Kind == CodeBlock {
			return local
		}
		if l.Node.Kind == TableCell && len(l.Node.Text) > 0 {
			x, y, _, _ := ordered(p, s)
			if x != l.Start || y != l.End {
				return local
			}
		}
	}
	if id := e.CurrentTable(); id != 0 {
		if table, ok := e.TableSelection(id); ok {
			x, y, _, _ := ordered(p, s)
			start, end, _, _ := ordered(p, table)
			if start < end && (x != start || y != end) {
				return table
			}
		}
	}
	first, last := p.Leaves[0], p.Leaves[len(p.Leaves)-1]
	return Selection{Position{first.Node.ID, 0}, Position{last.Node.ID, len(last.Node.Text)}}
}

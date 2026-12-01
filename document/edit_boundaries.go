package document

import "slices"

func literalBlock(k Kind) bool { return k == CodeBlock || k == HTMLBlock }

func richSuffix(n Node, offset int) bool {
	for _, in := range n.Inlines {
		if in.Offset >= offset {
			return true
		}
	}
	for _, sp := range n.Spans {
		if sp.RawHTMLOpen != "" && sp.End > offset {
			return true
		}
	}
	return false
}

// A half-open prose selection may end at the first cell of an unselected
// table. A block insertion then belongs before the table, outside its grid.
func (e *Editor) blockInsertionLeaf(d *Document, s *Selection) Leaf {
	p := d.Project()
	l := p.Leaves[findLeaf(p, s.Caret.Node)]
	if l.Node.Kind == TableCell {
		path := l.Path[:len(l.Path)-2]
		ns := childrenAt(d, path[:len(path)-1])
		n := Node{ID: e.id(), Kind: Paragraph}
		*ns = slices.Insert(*ns, path[len(path)-1], n)
		pos := Position{Node: n.ID}
		*s = Selection{pos, pos}
		p = d.Project()
		l = p.Leaves[findLeaf(p, n.ID)]
	}
	return l
}

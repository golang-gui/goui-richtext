package document

import "slices"

func leafTable(l Leaf) uint64 {
	for i := len(l.Ancestors) - 1; i >= 0; i-- {
		if l.Ancestors[i].Kind == Table {
			return l.Ancestors[i].ID
		}
	}
	return 0
}

// CurrentTable identifies the table containing both selection endpoints.
// A range spanning other blocks or different tables has no current table.
func (e *Editor) CurrentTable() uint64 {
	a, b := findLeaf(e.projection, e.sel.Anchor.Node), findLeaf(e.projection, e.sel.Caret.Node)
	if a < 0 || b < 0 {
		return 0
	}
	id := leafTable(e.projection.Leaves[a])
	if id != leafTable(e.projection.Leaves[b]) {
		return 0
	}
	return id
}

func tableLeafRange(p Projection, id uint64) (first, last int, ok bool) {
	first, last = -1, -1
	if id == 0 {
		return
	}
	for i, l := range p.Leaves {
		if leafTable(l) == id {
			if first < 0 {
				first = i
			}
			last = i
		} else if first >= 0 {
			break
		}
	}
	return first, last, first >= 0
}

// TableSelection returns the text endpoints of a table. Even a one-cell empty
// table is valid, although its text selection is empty; callers track structural
// selection separately from text selection.
func (e *Editor) TableSelection(id uint64) (Selection, bool) {
	first, last, ok := tableLeafRange(e.projection, id)
	if !ok {
		return Selection{}, false
	}
	a, b := e.projection.Leaves[first], e.projection.Leaves[last]
	return Selection{Position{a.Node.ID, 0}, Position{b.Node.ID, len(b.Node.Text)}}, true
}

// TableAtBoundary finds a whole table at an unmodified deletion boundary.
// Internal cell boundaries deliberately do not match.
func (e *Editor) TableAtBoundary(forward bool) uint64 {
	if !e.sel.Empty() {
		return 0
	}
	p := e.projection
	i := findLeaf(p, e.sel.Caret.Node)
	if i < 0 {
		return 0
	}
	l := p.Leaves[i]
	off := e.sel.Caret.Offset
	if forward && off != len(l.Node.Text) || !forward && off != 0 {
		return 0
	}
	if id := leafTable(l); id != 0 {
		first, last, _ := tableLeafRange(p, id)
		if forward && i == last || !forward && i == first {
			return id
		}
		return 0
	}
	if !forward && e.blockStartBackspace() != backspaceNone {
		return 0
	}
	if forward {
		i++
	} else {
		i--
	}
	if i < 0 || i >= len(p.Leaves) {
		return 0
	}
	return leafTable(p.Leaves[i])
}

// FullySelectedTables reports tables fully covered from outside at least one edge.
// Selecting all cell text alone still means clearing text, not removing a grid.
func (e *Editor) FullySelectedTables() []uint64 { return fullySelectedTables(e.projection, e.sel) }
func fullySelectedTables(p Projection, s Selection) []uint64 {
	if s.Empty() {
		return nil
	}
	start, end, a, b := ordered(p, s)
	li, ri := findLeaf(p, a.Node), findLeaf(p, b.Node)
	all := li != ri && li == 0 && ri == len(p.Leaves)-1 && a.Offset == 0 && b.Offset == len(p.Leaves[ri].Node.Text)
	var ids []uint64
	left, right := leafTable(p.Leaves[li]), leafTable(p.Leaves[ri])
	for i := 0; i < len(p.Leaves); {
		id := leafTable(p.Leaves[i])
		if id == 0 {
			i++
			continue
		}
		first, last := i, i
		for last+1 < len(p.Leaves) && leafTable(p.Leaves[last+1]) == id {
			last++
		}
		if (all || left != id || right != id) && start <= p.Leaves[first].Start && end >= p.Leaves[last].End && end > p.Leaves[first].Start {
			ids = append(ids, id)
		}
		i = last + 1
	}
	return ids
}

// DeleteTable removes only the named table in one history transaction. Empty
// containers keep a paragraph so nested quotes/list items remain valid.
func (e *Editor) DeleteTable(id uint64) error {
	first, _, ok := tableLeafRange(e.projection, id)
	if !ok {
		return ErrUnavailable
	}
	leaf := e.projection.Leaves[first]
	path := leaf.Path[:len(leaf.Path)-2]
	start := leaf.Start
	return e.change(false, func(d *Document, s *Selection) error {
		ns := childrenAt(d, path[:len(path)-1])
		at := path[len(path)-1]
		*ns = slices.Delete(*ns, at, at+1)
		if len(*ns) == 0 {
			*ns = []Node{{ID: e.id(), Kind: Paragraph}}
		}
		p := d.Project()
		pos := p.Position(min(start, len(p.Text)))
		*s = Selection{pos, pos}
		return nil
	})
}

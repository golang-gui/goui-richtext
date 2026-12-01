package document

import "slices"

type quoteRange struct {
	path        []int
	first, last int
}

// selectedQuoteRange finds sibling blocks that can be wrapped without also
// changing unselected descendants, or putting a quote directly in a list.
func selectedQuoteRange(p Projection, sel Selection) (quoteRange, bool) {
	leaves := selectedLeaves(p, sel)
	for _, leaf := range leaves {
		if leaf.Node.Kind == TableCell {
			return quoteRange{}, false
		}
	}
	left, right := leaves[0], leaves[len(leaves)-1]
	depth := 0
	for depth < min(len(left.Path), len(right.Path))-1 && left.Path[depth] == right.Path[depth] {
		depth++
	}
	first, last := left.Path[depth], right.Path[depth]
	if depth > 0 && left.Ancestors[depth-1].Kind.IsList() {
		list := left.Ancestors[depth-1]
		if first != 0 || last != len(list.Children)-1 {
			return quoteRange{}, false
		}
		// A complete list is a block in its parent; individual list items
		// cannot be direct children of a quote or siblings of one in a list.
		depth--
		first, last = left.Path[depth], right.Path[depth]
	}
	hasPath := func(path, prefix []int) bool {
		return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
	}
	firstLeaf := findLeaf(p, left.Node.ID)
	lastLeaf := firstLeaf + len(leaves) - 1
	if firstLeaf > 0 && hasPath(p.Leaves[firstLeaf-1].Path, left.Path[:depth+1]) ||
		lastLeaf+1 < len(p.Leaves) && hasPath(p.Leaves[lastLeaf+1].Path, right.Path[:depth+1]) {
		return quoteRange{}, false
	}
	return quoteRange{path: left.Path[:depth], first: first, last: last}, true
}

// InsertQuote wraps the selected blocks in one new quote. Repeating it adds
// nesting; unlike Wrap(Quote), it never removes an existing quote. Selection,
// block content and identities are preserved as one undoable edit.
func (e *Editor) InsertQuote() error {
	r, ok := selectedQuoteRange(e.projection, e.sel)
	if !ok {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, _ *Selection) error {
		children := childrenAt(d, r.path)
		wrapped := Node{ID: e.id(), Kind: Quote, Children: cloneNodes((*children)[r.first : r.last+1])}
		*children = slices.Replace(*children, r.first, r.last+1, wrapped)
		return nil
	})
}

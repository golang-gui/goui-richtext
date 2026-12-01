package document

import (
	"errors"
	"slices"
)

// listInsertionTarget returns the one selected item, or an empty path when
// ordinary selected blocks can be wrapped. A range spanning multiple items
// has no unambiguous parent for a new child.
func listInsertionTarget(p Projection, s Selection) (path []int, allowed bool) {
	leaves := selectedLeaves(p, s)
	for _, leaf := range leaves {
		if leaf.Node.Kind == CodeBlock || leaf.Node.Kind == TableCell {
			return nil, false
		}
	}
	if r, ok := selectedList(p, s); ok {
		if r.first != r.last {
			return nil, false
		}
		depth := len(r.path)
		id := leaves[0].Ancestors[depth].ID
		for _, leaf := range leaves {
			for i := len(leaf.Ancestors) - 1; i >= 0; i-- {
				if leaf.Ancestors[i].Kind == ListItem {
					if leaf.Ancestors[i].ID != id {
						return nil, false
					}
					break
				}
			}
		}
		return append(slices.Clone(r.path), r.first), true
	}
	if containsList(leaves) {
		return nil, false
	}
	_, ok := selectedQuoteRange(p, s)
	return nil, ok
}

// InsertList wraps ordinary selected blocks, or appends an empty child item
// to the selected list item. A task child is always initially unchecked.
func (e *Editor) InsertList(kind Kind, task bool) error {
	if !kind.IsList() {
		return errors.New("document: invalid list type")
	}
	path, ok := listInsertionTarget(e.projection, e.sel)
	if !ok {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if len(path) == 0 {
			if err := e.wrap(d, s, kind); err != nil {
				return err
			}
			if task {
				for _, leaf := range selectedLeaves(d.Project(), *s) {
					for i := len(leaf.Ancestors) - 1; i >= 0; i-- {
						if leaf.Ancestors[i].Kind == ListItem {
							nodeAt(d, leaf.Path[:i+1]).Task = TaskUnchecked
							break
						}
					}
				}
			}
			return nil
		}
		parent := nodeAt(d, path)
		paragraph := Node{ID: e.id(), Kind: Paragraph}
		child := Node{ID: e.id(), Kind: ListItem, Children: []Node{paragraph}}
		if task {
			child.Task = TaskUnchecked
		}
		last := len(parent.Children) - 1
		if last >= 0 && parent.Children[last].Kind == kind {
			list := &parent.Children[last]
			list.Children = append(list.Children, child)
		} else {
			parent.Children = append(parent.Children, Node{ID: e.id(), Kind: kind, Start: 1, Tight: true, Children: []Node{child}})
		}
		pos := Position{Node: paragraph.ID}
		*s = Selection{Anchor: pos, Caret: pos}
		return nil
	})
}

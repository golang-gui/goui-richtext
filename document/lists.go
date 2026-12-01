package document

import (
	"errors"
	"slices"
)

// ErrUnavailable means the selected structure cannot perform this command.
// Query State to present disabled controls without attempting the operation.
var ErrUnavailable = errors.New("document: command unavailable for this selection")

type listRange struct {
	path        []int
	first, last int
}

func containsList(leaves []Leaf) bool {
	for _, l := range leaves {
		for _, a := range l.Ancestors {
			if a.Kind.IsList() {
				return true
			}
		}
	}
	return false
}

// selectedList chooses the first block's nearest list. Descendant blocks are
// included with their parent item, never moved twice. Ranges leaving this list
// are unavailable instead of silently operating on the caret's item.
func selectedList(p Projection, s Selection) (listRange, bool) {
	leaves := selectedLeaves(p, s)
	first := leaves[0]
	depth := -1
	for i, a := range first.Ancestors {
		if a.Kind.IsList() {
			depth = i
		}
	}
	if depth < 0 {
		return listRange{}, false
	}
	id := first.Ancestors[depth].ID
	r := listRange{path: slices.Clone(first.Path[:depth+1]), first: first.Path[depth+1]}
	r.last = r.first
	for _, l := range leaves {
		if len(l.Ancestors) <= depth || l.Ancestors[depth].ID != id {
			return listRange{}, false
		}
		r.last = l.Path[depth+1]
	}
	return r, true
}

// A first empty item has no previous sibling to indent beneath. Treat Tab as
// creating its first child, leaving the parent marker editable and visible.
func canNestEmptyFirst(d *Document, p Projection, s Selection, r listRange) bool {
	if !s.Empty() || r.first != 0 || r.last != 0 {
		return false
	}
	i := findLeaf(p, s.Caret.Node)
	if i < 0 {
		return false
	}
	leaf := p.Leaves[i]
	if leaf.Node.Kind != Paragraph || leaf.Node.Text != "" || len(leaf.Path) != len(r.path)+2 || leaf.Path[len(leaf.Path)-1] != 0 {
		return false
	}
	item := nodeAt(d, leaf.Path[:len(leaf.Path)-1])
	return item.Kind == ListItem && len(item.Children) == 1
}

func (e *Editor) nestEmptyFirst(d *Document, s *Selection, r listRange) {
	list := nodeAt(d, r.path)
	parent := &list.Children[0]
	task := NotTask
	if parent.Task != NotTask {
		task = TaskUnchecked
	}
	paragraph := Node{ID: e.id(), Kind: Paragraph}
	child := Node{ID: e.id(), Kind: ListItem, Task: task, Children: []Node{paragraph}}
	parent.Children = append(parent.Children, Node{ID: e.id(), Kind: list.Kind, Start: 1, Tight: true, Marker: list.Marker, Children: []Node{child}})
	pos := Position{Node: paragraph.ID}
	*s = Selection{Anchor: pos, Caret: pos}
}

func (e *Editor) indentRange(d *Document, r listRange) {
	list := nodeAt(d, r.path)
	items := cloneNodes(list.Children[r.first : r.last+1])
	previous := &list.Children[r.first-1]
	if n := len(previous.Children); n > 0 && previous.Children[n-1].Kind == list.Kind {
		nested := &previous.Children[n-1]
		nested.Children = append(nested.Children, items...)
	} else {
		previous.Children = append(previous.Children, Node{ID: e.id(), Kind: list.Kind, Start: 1, Tight: list.Tight, Children: items})
	}
	list.Children = slices.Delete(list.Children, r.first, r.last+1)
}

// Two lists made adjacent by deleting their separator are still one visual
// editing flow. Tab on the latter's first item can use the preceding item.
// Only siblings in the same container participate; never cross a quote or item.
func canIndentAcrossLists(d *Document, r listRange) bool {
	if r.first != 0 || len(r.path) == 0 || r.path[len(r.path)-1] == 0 {
		return false
	}
	nodes := *childrenAt(d, r.path[:len(r.path)-1])
	at := r.path[len(r.path)-1]
	return nodes[at-1].Kind == nodes[at].Kind && nodes[at].Kind.IsList()
}

func (e *Editor) indentAcrossLists(d *Document, r listRange) {
	nodes := childrenAt(d, r.path[:len(r.path)-1])
	at := r.path[len(r.path)-1]
	previous, current := &(*nodes)[at-1], (*nodes)[at]
	parent := &previous.Children[len(previous.Children)-1]
	child := Node{ID: e.id(), Kind: current.Kind, Start: 1, Tight: current.Tight, Marker: previous.Marker, BlankBefore: true, Children: cloneNodes(current.Children[:r.last+1])}
	if last := len(parent.Children) - 1; last >= 0 && parent.Children[last].Kind == current.Kind {
		parent.Children[last].Children = append(parent.Children[last].Children, child.Children...)
	} else {
		parent.Children = append(parent.Children, child)
	}
	previous.Children = append(previous.Children, cloneNodes(current.Children[r.last+1:])...)
	*nodes = slices.Delete(*nodes, at, at+1)
}

func (e *Editor) liftRange(d *Document, r listRange) error {
	list := *nodeAt(d, r.path)
	items := cloneNodes(list.Children[r.first : r.last+1])
	parentPath := r.path[:len(r.path)-1]
	if len(parentPath) == 0 || nodeAt(d, parentPath).Kind != ListItem {
		var blocks []Node
		for _, item := range items {
			blocks = append(blocks, item.Children...)
		}
		return e.unwrap(d, r.path, r.first, r.last, blocks)
	}
	// Content after the lifted range follows the last lifted item, preserving
	// reading order even when the parent item owns blocks after this sublist.
	last := &items[len(items)-1]
	if list.BlankBefore {
		items[0].BlankBefore = true
	}
	if r.last+1 < len(list.Children) {
		tail := list
		tail.ID = e.id()
		if list.Kind == OrderedList {
			tail.Start = max(0, list.Start) + r.last + 1
		}
		tail.Children = cloneNodes(list.Children[r.last+1:])
		last.Children = append(last.Children, tail)
	}
	parent := nodeAt(d, parentPath)
	at := r.path[len(r.path)-1]
	last.Children = append(last.Children, cloneNodes(parent.Children[at+1:])...)
	remaining := cloneNodes(parent.Children[:at])
	if r.first > 0 {
		list.Children = cloneNodes(list.Children[:r.first])
		remaining = append(remaining, list)
	}
	parent.Children = remaining
	outer := childrenAt(d, parentPath[:len(parentPath)-1])
	parentAt := parentPath[len(parentPath)-1]
	if len(remaining) == 0 {
		*outer = slices.Replace(*outer, parentAt, parentAt+1, items...)
	} else {
		*outer = slices.Insert(*outer, parentAt+1, items...)
	}
	return nil
}

// Outdenting a continuation leaves its preceding parent text and sublists in
// place. Split the enclosing list around the selected sibling blocks instead
// of unwrapping the complete parent item.
func (e *Editor) liftContinuation(d *Document, s Selection, r listRange) bool {
	if r.first != r.last {
		return false
	}
	leaves := selectedLeaves(d.Project(), s)
	first, last := leaves[0], leaves[len(leaves)-1]
	depth := len(r.path) + 1
	if len(first.Path) != depth+1 || len(last.Path) != depth+1 || !slices.Equal(first.Path[:depth], last.Path[:depth]) || first.Path[depth] == 0 {
		return false
	}
	list := *nodeAt(d, r.path)
	item := list.Children[r.first]
	a, b := first.Path[depth], last.Path[depth]
	before := list
	before.Children = cloneNodes(list.Children[:r.first+1])
	before.Children[r.first].Children = cloneNodes(item.Children[:a])
	replacement := append([]Node{before}, cloneNodes(item.Children[a:b+1])...)
	var afterItems []Node
	if b+1 < len(item.Children) {
		tail := item
		tail.ID = e.id()
		tail.Children = cloneNodes(item.Children[b+1:])
		afterItems = append(afterItems, tail)
	}
	afterItems = append(afterItems, cloneNodes(list.Children[r.first+1:])...)
	if len(afterItems) > 0 {
		after := list
		after.ID, after.Children = e.id(), afterItems
		if list.Kind == OrderedList {
			after.Start += r.first + 1
		}
		replacement = append(replacement, after)
	}
	nodes := childrenAt(d, r.path[:len(r.path)-1])
	at := r.path[len(r.path)-1]
	*nodes = slices.Replace(*nodes, at, at+1, replacement...)
	return true
}

func listGapParagraph(n Node) bool {
	return n.Kind == Paragraph && n.Text == "" && n.Alignment == AlignDefault
}

func compatibleTaskLists(left, right Node) bool {
	if !left.Kind.IsList() || left.Kind != right.Kind ||
		left.Children[len(left.Children)-1].Task == NotTask || right.Children[0].Task == NotTask {
		return false
	}
	defaultMarker := byte('-')
	if left.Kind == OrderedList {
		if left.Start+len(left.Children) != right.Start {
			return false
		}
		defaultMarker = '.'
	}
	if left.Marker == 0 {
		left.Marker = defaultMarker
	}
	if right.Marker == 0 {
		right.Marker = defaultMarker
	}
	return left.Marker == right.Marker
}

func (e *Editor) deleteSelectedTaskListGap() (bool, error) {
	p := e.projection
	start, stop, a, b := ordered(p, e.sel)
	if start == 0 && stop == len(p.Text) {
		return false, nil
	}
	first, end := findLeaf(p, a.Node), findLeaf(p, b.Node)
	if a.Offset != len(p.Leaves[first].Node.Text) || b.Offset != 0 {
		return false, nil
	}
	if handled, err := e.removeTaskListGap(first, end, b); handled {
		return true, err
	}
	return e.removeTaskListGap(first+1, end, b)
}

func (e *Editor) deleteTaskListGap(forward bool) (bool, error) {
	p := e.projection
	caret := e.sel.Caret
	i := findLeaf(p, caret.Node)
	leaf := p.Leaves[i].Node
	adjacent := i + 1
	if !forward {
		adjacent = i - 1
		if caret.Offset != 0 || leaf.Kind != Paragraph || leaf.Alignment == AlignCenter || leaf.Alignment == AlignRight {
			return false, nil
		}
	} else if caret.Offset != len(leaf.Text) || leaf.Kind == Rule || leaf.Kind == TableCell {
		return false, nil
	}
	if adjacent < 0 || adjacent >= len(p.Leaves) {
		return false, nil
	}
	if listGapParagraph(leaf) {
		neighbor := p.Leaves[adjacent].Node
		pos := Position{Node: neighbor.ID}
		if !forward {
			pos.Offset = len(neighbor.Text)
		}
		if handled, err := e.removeTaskListGap(i, i+1, pos); handled {
			return true, err
		}
	}
	return e.removeTaskListGap(adjacent, adjacent+1, caret)
}

// Remove complete empty paragraphs between sibling task lists. The last
// paragraph is removed and both task groups joined in the same history entry.
func (e *Editor) removeTaskListGap(first, end int, caret Position) (bool, error) {
	p := e.projection
	if first >= end || !listGapParagraph(p.Leaves[first].Node) {
		return false, nil
	}
	path := p.Leaves[first].Path
	parentPath, start := path[:len(path)-1], path[len(path)-1]
	siblings := *childrenAt(&e.doc, parentPath)
	stop := start + end - first
	if stop >= len(siblings) {
		return false, nil
	}
	for i, n := range siblings[start:stop] {
		if n.ID != p.Leaves[first+i].Node.ID || !listGapParagraph(n) {
			return false, nil
		}
	}
	left, right := start-1, stop
	for left >= 0 && listGapParagraph(siblings[left]) {
		left--
	}
	for right < len(siblings) && listGapParagraph(siblings[right]) {
		right++
	}
	if left < 0 || right == len(siblings) || !compatibleTaskLists(siblings[left], siblings[right]) {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		nodes := childrenAt(d, parentPath)
		if start == left+1 && stop == right {
			joined := joinListGroups((*nodes)[left], (*nodes)[right])
			*nodes = slices.Replace(*nodes, left, right+1, joined)
		} else {
			*nodes = slices.Delete(*nodes, start, stop)
		}
		*s = Selection{caret, caret}
		return nil
	})
}

// A numbered item lifted to prose leaves a one-number gap between the two
// lists. Joining that prose into the preceding item closes the gap so the live
// list and its Markdown use the same subsequent numbering.
func joinOrderedListsAcrossParagraph(d *Document, previous, paragraph Leaf) bool {
	if paragraph.Node.Kind != Paragraph || paragraph.Node.Alignment != AlignDefault {
		return false
	}
	depth := len(paragraph.Path) - 1
	parentPath, at := paragraph.Path[:depth], paragraph.Path[depth]
	if at == 0 || len(previous.Path) <= depth || previous.Path[depth] != at-1 || !slices.Equal(previous.Path[:depth], parentPath) {
		return false
	}
	nodes := childrenAt(d, parentPath)
	if at+1 == len(*nodes) {
		return false
	}
	left, right := (*nodes)[at-1], (*nodes)[at+1]
	if left.Kind != OrderedList || right.Kind != OrderedList || (left.Marker == ')') != (right.Marker == ')') ||
		right.Start != left.Start+len(left.Children)+1 {
		return false
	}
	*nodes = slices.Replace(*nodes, at-1, at+2, joinListGroups(left, right))
	return true
}

func joinListGroups(left, right Node) Node {
	right.Children[0].BlankBefore = false
	left.Children = append(left.Children, right.Children...)
	left.Tight = left.Tight && right.Tight
	return left
}

// Backspace at a later bullet or task item removes its marker and retains its
// content as continuation paragraphs of the previous item. Following items
// keep their indentation.
func (e *Editor) joinPreviousListItem() error {
	return e.change(false, func(d *Document, s *Selection) error {
		r, ok := selectedList(d.Project(), *s)
		if !ok || r.first == 0 || r.first != r.last {
			return ErrUnavailable
		}
		list := nodeAt(d, r.path)
		previous := &list.Children[r.first-1]
		current := list.Children[r.first]
		if len(previous.Children) == 1 && previous.Children[0].Kind == Paragraph && previous.Children[0].Text == "" && current.Children[0].Kind == Paragraph && current.Children[0].Text == "" {
			previous.Children = append(previous.Children, current.Children[1:]...)
			pos := Position{Node: previous.Children[0].ID}
			*s = Selection{pos, pos}
			list.Children = slices.Delete(list.Children, r.first, r.first+1)
			return nil
		}
		previous.Children = append(previous.Children, current.Children...)
		// A nonempty continuation keeps a separator before the following
		// item. An empty continuation adds only its own editable paragraph.
		if current.Children[0].Text != "" {
			for i := 1; i < len(list.Children); i++ {
				list.Children[i].BlankBefore = true
			}
		} else if r.first+1 < len(list.Children) && current.BlankBefore {
			list.Children[r.first+1].BlankBefore = true
		}
		list.Children = slices.Delete(list.Children, r.first, r.first+1)
		list.Tight = false
		return nil
	})
}

func (e *Editor) removeListMarker() error {
	return e.change(false, func(d *Document, s *Selection) error {
		r, ok := selectedList(d.Project(), *s)
		if !ok {
			return ErrUnavailable
		}
		item := nodeAt(d, r.path).Children[r.first]
		return e.unwrap(d, r.path, r.first, r.last, item.Children)
	})
}

func (e *Editor) convertList(d *Document, r listRange, kind Kind) error {
	list := *nodeAt(d, r.path)
	selected := cloneNodes(list.Children[r.first : r.last+1])
	if list.Kind == kind {
		var blocks []Node
		for _, item := range selected {
			blocks = append(blocks, item.Children...)
		}
		return e.unwrap(d, r.path, r.first, r.last, blocks)
	}
	var replacement []Node
	if r.first > 0 {
		before := list
		before.Children = cloneNodes(list.Children[:r.first])
		replacement = append(replacement, before)
	}
	converted := list
	converted.Kind, converted.Start, converted.Children = kind, 1, selected
	converted.Marker = 0
	if r.first > 0 {
		converted.ID = e.id()
	}
	replacement = append(replacement, converted)
	if r.last+1 < len(list.Children) {
		after := list
		after.ID = e.id()
		if list.Kind == OrderedList {
			after.Start = max(0, list.Start) + r.last + 1
		}
		after.Children = cloneNodes(list.Children[r.last+1:])
		replacement = append(replacement, after)
	}
	parent := childrenAt(d, r.path[:len(r.path)-1])
	at := r.path[len(r.path)-1]
	*parent = slices.Replace(*parent, at, at+1, replacement...)
	return nil
}

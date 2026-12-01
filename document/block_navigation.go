package document

import "slices"

type blockBackspace uint8

const (
	backspaceNone blockBackspace = iota
	backspaceAlignment
	backspaceParagraph
	backspaceQuote
	backspaceList
	backspaceListJoin
	backspaceTask
)

// Backspace on an empty heading clears its block format in one step. Keep
// its paragraph and caret, just as deleting the last heading character does
// not also remove the paragraph boundary before it.
func (e *Editor) deleteEmptyHeading() (bool, error) {
	i := findLeaf(e.projection, e.sel.Caret.Node)
	if i < 0 {
		return false, nil
	}
	leaf := e.projection.Leaves[i]
	if leaf.Node.Kind != Heading || leaf.Node.Text != "" || len(leaf.Node.Inlines) != 0 {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		n := nodeAt(d, leaf.Path)
		n.Kind, n.Level, n.Alignment = Paragraph, 0, AlignDefault
		return nil
	})
}

// Backspace in the blank paragraph created after an empty heading removes
// that paragraph and returns to the heading. The expanded deletion range
// would otherwise look like selecting the whole empty document and clear its
// heading format. A second Backspace on the heading still clears that format.
func (e *Editor) deleteEmptyAfterHeading() (bool, error) {
	if !e.sel.Empty() || e.sel.Caret.Offset != 0 {
		return false, nil
	}
	i := findLeaf(e.projection, e.sel.Caret.Node)
	if i <= 0 {
		return false, nil
	}
	heading, blank := e.projection.Leaves[i-1], e.projection.Leaves[i]
	if heading.Node.Kind != Heading || heading.Node.Text != "" || len(heading.Node.Inlines) != 0 || blank.Node.Kind != Paragraph || blank.Node.Text != "" || len(blank.Node.Inlines) != 0 || blank.Node.Alignment == AlignCenter || blank.Node.Alignment == AlignRight {
		return false, nil
	}
	last := len(blank.Path) - 1
	if len(heading.Path) != len(blank.Path) || !slices.Equal(blank.Path[:last], heading.Path[:last]) || blank.Path[last] != heading.Path[last]+1 {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		nodes := childrenAt(d, blank.Path[:last])
		*nodes = slices.Delete(*nodes, blank.Path[last], blank.Path[last]+1)
		pos := Position{Node: heading.Node.ID}
		*s = Selection{pos, pos}
		return nil
	})
}

// Removing a real blank paragraph before a sibling heading must not merge its
// paragraph format into the heading or clear the heading's own format first.
// Keep container boundaries intact and publish the removal as one history step.
func (e *Editor) deleteEmptyBeforeHeading(forward bool) (bool, error) {
	if !e.sel.Empty() || e.sel.Caret.Offset != 0 {
		return false, nil
	}
	i := findLeaf(e.projection, e.sel.Caret.Node)
	if !forward {
		i--
	}
	if i < 0 || i+1 >= len(e.projection.Leaves) {
		return false, nil
	}
	blank, heading := e.projection.Leaves[i], e.projection.Leaves[i+1]
	if blank.Node.Kind != Paragraph || blank.Node.Text != "" || len(blank.Node.Inlines) != 0 || heading.Node.Kind != Heading {
		return false, nil
	}
	last := len(blank.Path) - 1
	if len(heading.Path) != len(blank.Path) || !slices.Equal(blank.Path[:last], heading.Path[:last]) || heading.Path[last] != blank.Path[last]+1 {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		nodes := childrenAt(d, blank.Path[:last])
		*nodes = slices.Delete(*nodes, blank.Path[last], blank.Path[last]+1)
		pos := Position{Node: heading.Node.ID}
		*s = Selection{pos, pos}
		return nil
	})
}

// blockStartBackspace describes one local formatting or structural step.
// Table boundary selection shares this decision so removing local formatting takes
// precedence over selecting an adjacent table. Cells themselves stay protected.
func (e *Editor) blockStartBackspace() blockBackspace {
	if !e.sel.Empty() || e.sel.Caret.Offset != 0 {
		return backspaceNone
	}
	i := findLeaf(e.projection, e.sel.Caret.Node)
	if i < 0 {
		return backspaceNone
	}
	leaf := e.projection.Leaves[i]
	if leaf.Node.Kind == TableCell || leaf.Node.Kind == Rule {
		return backspaceNone
	}
	// Clear visual paragraph alignment before changing structure or joining
	// another block. Explicit left alignment should not consume a silent step.
	if (leaf.Node.Kind == Paragraph || leaf.Node.Kind == Heading) &&
		(leaf.Node.Alignment == AlignCenter || leaf.Node.Alignment == AlignRight) {
		return backspaceAlignment
	}
	firstIn := func(depth int) bool {
		for _, index := range leaf.Path[depth+1:] {
			if index != 0 {
				return false
			}
		}
		return true
	}
	// Preserve the existing task-marker Backspace behavior.
	for depth := len(leaf.Ancestors) - 1; depth >= 0; depth-- {
		if a := leaf.Ancestors[depth]; a.Kind == ListItem {
			if a.Task != NotTask && firstIn(depth) {
				if leaf.Node.Text != "" && leaf.Path[depth] > 0 {
					return backspaceListJoin
				}
				if leaf.Node.Kind == Paragraph && leaf.Node.Text == "" {
					return backspaceList
				}
				return backspaceTask
			}
			break
		}
	}
	if leaf.Node.Kind == Heading || leaf.Node.Kind == CodeBlock && i == 0 {
		return backspaceParagraph
	}
	if leaf.Node.Kind != Paragraph {
		return backspaceNone
	}
	// Exit only the nearest wrapper at its beginning. Later paragraphs retain
	// normal joining behavior; nested wrappers are removed one at a time.
	for depth := len(leaf.Ancestors) - 1; depth >= 0; depth-- {
		switch leaf.Ancestors[depth].Kind {
		case Quote:
			if firstIn(depth) {
				return backspaceQuote
			}
			return backspaceNone
		case ListItem:
			if firstIn(depth) {
				// Removing a number lifts the item into the surrounding prose.
				if leaf.Path[depth] > 0 && leaf.Ancestors[depth-1].Kind != OrderedList {
					return backspaceListJoin
				}
				return backspaceList
			}
			return backspaceNone
		}
	}
	return backspaceNone
}

// ExitCode continues in a paragraph after the current code or HTML source block.
// It preserves the block's text and container. An existing following paragraph
// is reused; creating a paragraph is one undoable edit.
func (e *Editor) ExitCode() error { return e.exitCode(false) }

// InsertParagraphAfterCode is the explicit continuation command. Unlike arrow
// navigation, it creates a new paragraph even if body text already follows.
func (e *Editor) InsertParagraphAfterCode() error { return e.exitCode(true) }

func (e *Editor) exitCode(insert bool) error {
	if !e.sel.Empty() {
		return ErrUnavailable
	}
	p := e.projection
	leaf := p.Leaves[findLeaf(p, e.sel.Caret.Node)]
	if leaf.Node.Kind != CodeBlock && leaf.Node.Kind != HTMLBlock {
		return ErrUnavailable
	}
	path := leaf.Path[:len(leaf.Path)-1]
	at := leaf.Path[len(leaf.Path)-1] + 1
	siblings := *childrenAt(&e.doc, path)
	if !insert && at < len(siblings) && siblings[at].Kind == Paragraph {
		pos := Position{Node: siblings[at].ID}
		return e.SetSelection(Selection{pos, pos})
	}
	return e.change(false, func(d *Document, s *Selection) error {
		n := Node{ID: e.id(), Kind: Paragraph}
		ns := childrenAt(d, path)
		*ns = slices.Insert(*ns, at, n)
		pos := Position{Node: n.ID}
		*s = Selection{pos, pos}
		return nil
	})
}

// AppendParagraph continues at the end of the document in a root paragraph.
// An existing final root paragraph is reused at its end without adding history.
func (e *Editor) AppendParagraph() error {
	last := e.doc.Children[len(e.doc.Children)-1]
	if last.Kind == Paragraph {
		pos := Position{Node: last.ID, Offset: len(last.Text)}
		return e.SetSelection(Selection{pos, pos})
	}
	return e.change(false, func(d *Document, s *Selection) error {
		n := Node{ID: e.id(), Kind: Paragraph}
		d.Children = append(d.Children, n)
		pos := Position{Node: n.ID}
		*s = Selection{pos, pos}
		return nil
	})
}

func (e *Editor) deleteLeadingEmptyParagraph() (bool, error) {
	if !e.sel.Empty() || e.sel.Caret.Offset != 0 || len(e.doc.Children) < 2 {
		return false, nil
	}
	first := e.doc.Children[0]
	if first.ID != e.sel.Caret.Node || first.Kind != Paragraph || first.Text != "" || first.Alignment != AlignDefault {
		return false, nil
	}
	return true, e.change(false, func(d *Document, s *Selection) error {
		d.Children = slices.Delete(d.Children, 0, 1)
		p := d.Project()
		pos := Position{Node: p.Leaves[0].Node.ID}
		*s = Selection{pos, pos}
		return nil
	})
}

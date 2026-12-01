package document

import "unicode/utf8"

// LeafEdit describes a committed replacement confined to one text leaf.
// Root identifies its top-level block; Revision ties it to the current state.
// The returned nodes are detached copies and may be inspected or modified.
type LeafEdit struct {
	Revision uint64
	Root     int
	Path     []int
	Before   Node
	After    Node
}

func (e *Editor) LastLeafEdit() (LeafEdit, bool) {
	if e.lastLeafEdit == nil || e.lastLeafEdit.Revision != e.revision {
		return LeafEdit{}, false
	}
	change := *e.lastLeafEdit
	change.Path = append([]int(nil), change.Path...)
	nodes := cloneNodes([]Node{change.Before, change.After})
	change.Before, change.After = nodes[0], nodes[1]
	return change, true
}

// History lets a host share one undo timeline with another representation.
// Calls and updates of the document must remain sequential.
type History interface {
	CanUndo() bool
	CanRedo() bool
	Undo() bool
	Redo() bool
}

// SetHistory switches ownership of history, discarding the previous local stack.
// A nil value restores the normal document-owned history for subsequent edits.
func (e *Editor) SetHistory(history History) {
	e.external = history
	e.undo, e.redo, e.group = nil, nil, false
}

// ApplyDocument updates a projection without creating a user undo operation.
// It retains supplied node identities and anchors selection to surviving nodes.
// Hosts using this method own history via SetHistory; otherwise local history
// is cleared, as it no longer describes the externally supplied contents.
func (e *Editor) ApplyDocument(doc Document) error {
	next, err := New(doc.Children...)
	if err != nil {
		return err
	}
	p := next.Project()
	position := func(old Position) Position {
		for _, leaf := range p.Leaves {
			if leaf.Node.ID == old.Node {
				offset := min(old.Offset, len(leaf.Node.Text))
				for offset > 0 && offset < len(leaf.Node.Text) && !utf8.RuneStart(leaf.Node.Text[offset]) {
					offset--
				}
				return Position{Node: old.Node, Offset: offset}
			}
		}
		offset, _ := e.projection.Offset(old)
		return p.Position(offset)
	}
	sel := Selection{position(e.sel.Anchor), position(e.sel.Caret)}
	e.doc, e.projection, e.sel = next, p, sel
	e.lastLeafEdit = nil
	e.pending = e.adjacentMarks()
	var identify func([]Node)
	identify = func(nodes []Node) {
		for _, n := range nodes {
			e.seq = max(e.seq, n.ID)
			identify(n.Children)
		}
	}
	identify(next.Children)
	e.revision++
	e.group = false
	if e.external == nil {
		e.undo, e.redo = nil, nil
	}
	return nil
}

// TypingGroup reports whether the latest committed edit permits typing merges.
func (e *Editor) TypingGroup() bool { return e.group }

// HistoryBoundary reports whether the latest operation starts a new undo group.
func (e *Editor) HistoryBoundary() bool { return e.historyBoundary }

// History returns the currently installed host, or nil for local history.
func (e *Editor) History() History { return e.external }

// RestoreTypingMarks restores a host-owned history checkpoint's collapsed
// typing state. It is transient state, with no content/history revision.
func (e *Editor) RestoreTypingMarks(m Span) error {
	if !e.sel.Empty() {
		return nil
	}
	if err := validateLink(m.Link, m.LinkTitle); err != nil {
		return err
	}
	e.pending = Span{Bold: m.Bold, Italic: m.Italic, Underline: m.Underline, Strike: m.Strike, Code: m.Code, Link: m.Link, LinkTitle: m.LinkTitle, LinkPresent: m.LinkPresent, Foreground: m.Foreground, Background: m.Background}
	e.group = false
	return nil
}

// NormalizeEdit applies a host's canonical form of the latest rich edit without
// creating another history step or breaking its typing group. Node identities
// and selection offsets must describe that same operation, not a later edit.
func (e *Editor) NormalizeEdit(doc Document) error {
	if e.external == nil {
		return ErrUnavailable
	}
	group, at, boundary := e.group, e.groupAt, e.historyBoundary
	kind := e.groupKind
	pending := e.pending
	if err := e.ApplyDocument(doc); err != nil {
		return err
	}
	e.group, e.groupAt, e.historyBoundary = group, at, boundary
	e.groupKind = kind
	e.pending = pending
	return nil
}

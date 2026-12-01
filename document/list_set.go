package document

import "errors"

// SetList applies a list type without toggling an existing matching list off.
// Existing task markers and their checked states are preserved. A type change
// affects only the selected list items and is one undoable edit.
func (e *Editor) SetList(kind Kind) error {
	if !kind.IsList() {
		return errors.New("document: invalid list type")
	}
	if !e.State().CanList {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if r, ok := selectedList(d.Project(), *s); ok {
			if nodeAt(d, r.path).Kind == kind {
				return nil
			}
			return e.convertList(d, r, kind)
		}
		return e.wrap(d, s, kind)
	})
}

// ClearTaskMarkers converts selected tasks to ordinary list items, retaining
// list type, numbering, contents and unselected descendants. Undo restores the
// original checked states; this does not unwrap the list.
func (e *Editor) ClearTaskMarkers() error {
	state := e.State()
	if !state.CanSetTaskList {
		return ErrUnavailable
	}
	if state.TaskList == MarkOff {
		return nil
	}
	return e.change(false, func(d *Document, s *Selection) error {
		seen := map[uint64]bool{}
		for _, leaf := range selectedLeaves(d.Project(), *s) {
			for i := len(leaf.Ancestors) - 1; i >= 0; i-- {
				ancestor := leaf.Ancestors[i]
				if ancestor.Kind != ListItem {
					continue
				}
				if !seen[ancestor.ID] {
					nodeAt(d, leaf.Path[:i+1]).Task = NotTask
					seen[ancestor.ID] = true
				}
				break
			}
		}
		return nil
	})
}

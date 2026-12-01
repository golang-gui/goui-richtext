package document

// EditAction identifies a structural editing request. Backspace and Delete
// are offered at a block boundary, and DeleteSelection spans multiple blocks.
type EditAction uint8

const (
	EditSplit EditAction = iota
	EditBackspace
	EditDelete
	EditDeleteSelection
)

// EditRequest describes an edit before it is applied. It is valid for the
// duration of the planner call.
type EditRequest struct {
	Action    EditAction
	Selection Selection
	editor    *Editor
}

// Document returns a detached copy to use for planning the edit.
func (r EditRequest) Document() Document { return r.editor.Document() }

// CaretBlock reports the block's kind, UTF-8 byte length and ancestor count
// without copying the document.
func (r EditRequest) CaretBlock() (kind Kind, length, depth int) {
	p := r.editor.projection
	leaf := p.Leaves[findLeaf(p, r.editor.sel.Caret.Node)]
	return leaf.Node.Kind, len(leaf.Node.Text), len(leaf.Path) - 1
}

// EditPlan contains a replacement document and its selection. Keep existing
// IDs for surviving nodes. The editor assigns zero IDs. Nodes referenced by
// the selection need explicit IDs.
type EditPlan struct {
	Document  Document
	Selection Selection
}

// EditPlanner can provide one atomic edit. A nil plan and nil error select
// the editor's default operation. An error cancels the request.
type EditPlanner func(EditRequest) (*EditPlan, error)

// SetEditPlanner installs an optional planner for structural edits.
func (e *Editor) SetEditPlanner(planner EditPlanner) { e.editPlanner = planner }

func (e *Editor) planEdit(action EditAction) (bool, error) {
	if e.editPlanner == nil {
		return false, nil
	}
	plan, err := e.editPlanner(EditRequest{Action: action, Selection: e.sel, editor: e})
	if err != nil || plan == nil {
		return err != nil, err
	}
	next, seq, err := newDocument(plan.Document.Children, e.seq)
	if err != nil {
		return true, err
	}
	if err = e.publish(next, plan.Selection, e.snap(), false); err == nil {
		e.seq = seq
	}
	return true, err
}

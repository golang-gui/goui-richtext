package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui/textedit"
)

// SetEditPlanner allows the host to supply structural edits for this editor.
func (d *Editor) SetEditPlanner(planner document.EditPlanner) {
	d.editPlanner = planner
	d.model.SetEditPlanner(planner)
}

// SetHistory allows the host to share undo/redo with another editing surface.
func (d *Editor) SetHistory(history document.History) {
	d.model.SetHistory(history)
	d.notifyStateChanged()
}

// ApplyDocument installs a host projection without resetting image resources or
// recording a user edit. Selection follows surviving node identities. It also
// works while read-only; only the host, never native input, calls this method.
func (d *Editor) ApplyDocument(doc document.Document) error {
	if d.Destroyed() {
		return document.ErrUnavailable
	}
	d.cancelPreedit(true)
	if err := d.model.ApplyDocument(doc); err != nil {
		return err
	}
	d.clearTaskSelection()
	d.syncDocument(true)
	d.changeSignal.Emit()
	d.notifyStateChanged()
	return nil
}

// TypingGroup reports the latest rich edit's normal typing-history policy.
func (d *Editor) TypingGroup() bool { return d.model.TypingGroup() }

// LastLeafEdit identifies a change confined to one leaf in the current revision.
func (d *Editor) LastLeafEdit() (document.LeafEdit, bool) { return d.model.LastLeafEdit() }

// RefreshHistory updates borrowed native commands after an external timeline
// changes without changing this projection (for example an HTML head edit).
func (d *Editor) RefreshHistory() { d.notifyStateChanged() }

// HistoryBoundary lets a shared timeline respect native typing/navigation groups.
func (d *Editor) HistoryBoundary() bool { return d.model.HistoryBoundary() }

func (d *Editor) RestoreTypingMarks(m document.Span) error {
	defer d.notifyStateChanged()
	return d.model.RestoreTypingMarks(m)
}

// History returns the host of this projection's undo timeline.
func (d *Editor) History() document.History { return d.model.History() }

// HasHistory reports the document timeline even when editing is disabled.
func (d *Editor) HasHistory() bool { return d.model.CanUndo() || d.model.CanRedo() }

// SelectionOffsets uses the already-built display projection, avoiding a
// full-document copy when a host replaces a document and restores its caret.
func (d *Editor) SelectionOffsets() textedit.Selection { return d.selection }

// SetSelectionOffsets clamps display offsets to valid positions in the document.
func (d *Editor) SetSelectionOffsets(s textedit.Selection) error {
	return d.SetSelection(document.Selection{Anchor: d.projection.Position(s.Anchor), Caret: d.projection.Position(s.Caret)})
}

// NormalizeEdit lets a host complete a just-committed edit's canonical form.
// It preserves typing merges and creates no separate user history transaction.
func (d *Editor) NormalizeEdit(doc document.Document) error {
	if d.Destroyed() {
		return document.ErrUnavailable
	}
	if err := d.model.NormalizeEdit(doc); err != nil {
		return err
	}
	d.syncDocument(true)
	d.changeSignal.Emit()
	d.notifyStateChanged()
	return nil
}

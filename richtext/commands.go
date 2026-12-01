package richtext

import (
	"errors"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
)

var (
	errCommandUnavailable   = errors.New("richtext: command unavailable")
	errClipboardUnavailable = errors.New("richtext: clipboard unavailable")
)

type editCommand uint8

const (
	commandUndo editCommand = iota
	commandRedo
	commandCut
	commandCopy
	commandPaste
	commandDelete
	commandSelectAll
)

// operationState protects operations crossing IME, clipboard and focus callbacks.
type operationState struct {
	model                  *document.Editor
	revision, mount, input uint64
	selection              textedit.Selection
	table                  uint64
}

func (d *Editor) operationState() operationState {
	return operationState{d.model, d.model.Revision(), d.mountEpoch, d.inputRevision, d.selection, d.selectedTable}
}

func (s operationState) valid(d *Editor) bool {
	return s.sameSelection(d) && d.inputRevision == s.input
}

func (s operationState) sameSelection(d *Editor) bool {
	return !d.Destroyed() && !d.suspended && gui.IsEnabled(d) && d.model == s.model &&
		d.model.Revision() == s.revision && d.mountEpoch == s.mount && d.selection == s.selection && d.selectedTable == s.table
}

func (d *Editor) canCommand(c editCommand) bool {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return false
	}
	selected := d.selection.Anchor != d.selection.Caret || d.selectedTable != 0
	clipboard := gui.App != nil && gui.App.Clipboard() != nil
	switch c {
	case commandUndo:
		return !d.readOnly && d.model.CanUndo()
	case commandRedo:
		return !d.readOnly && d.model.CanRedo()
	case commandCut:
		return !d.readOnly && selected && clipboard
	case commandCopy:
		return selected && clipboard
	case commandPaste:
		return !d.readOnly && clipboard
	case commandDelete:
		return !d.readOnly && (selected || d.selectedTask != 0)
	case commandSelectAll:
		return d.textModel.Len() > 0 || d.model.CurrentTable() != 0
	}
	return false
}

func (d *Editor) runCommand(c editCommand) {
	if !d.canCommand(c) {
		return
	}
	s := d.operationState()
	if c != commandCopy {
		d.cancelPreedit(true)
	}
	if !s.sameSelection(d) || !d.canCommand(c) {
		return
	}
	switch c {
	case commandUndo:
		d.Undo()
	case commandRedo:
		d.Redo()
	case commandCut:
		d.report(d.Cut())
	case commandCopy:
		d.report(d.Copy())
	case commandPaste:
		d.report(d.Paste())
	case commandDelete:
		if d.selectedTable != 0 {
			d.report(d.DeleteTable())
			return
		}
		if d.selectedTask != 0 {
			d.run(d.model.RemoveTaskList)
			return
		}
		d.insertText(d.selection.Range(), "", true, false)
	case commandSelectAll:
		selection := d.model.SelectAllTextRange()
		p := d.model.Projection()
		a, _ := p.Offset(selection.Anchor)
		b, _ := p.Offset(selection.Caret)
		if a == b {
			if id := d.model.CurrentTable(); id != 0 && len(d.blocks) > 0 && d.blocks[0].TableID == id && d.blocks[len(d.blocks)-1].TableID == id {
				d.report(d.selectTable(id))
				return
			}
		}
		d.setSelection(textedit.Selection{Anchor: a, Caret: b}, false, true)
	}
}

// SelectAll selects the current literal region, otherwise the document including empty tables.
func (d *Editor) SelectAll() { d.runCommand(commandSelectAll) }

// Copy writes committed selected text. An empty selection is a no-op.
func (d *Editor) Copy() error {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return errCommandUnavailable
	}
	r := d.selection.Range()
	if r.Start == r.End && d.selectedTable == 0 {
		return nil
	}
	if gui.App == nil || gui.App.Clipboard() == nil {
		return errClipboardUnavailable
	}
	text, err := d.textModel.Slice(r)
	if err != nil {
		return err
	}
	text = d.projection.ClipboardText(r.Start, r.End)
	return gui.App.Clipboard().SetText(text)
}

// Cut deletes selected text only after a successful clipboard write, provided
// the document and selection are still current after any reentrant callback.
func (d *Editor) Cut() error {
	if d.readOnly || d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return errCommandUnavailable
	}
	s := d.operationState()
	d.cancelPreedit(true)
	if !s.sameSelection(d) || d.readOnly {
		return nil
	}
	s = d.operationState()
	if d.selection.Anchor == d.selection.Caret && d.selectedTable == 0 {
		return nil
	}
	if err := d.Copy(); err != nil {
		return err
	}
	if !s.valid(d) || d.readOnly {
		return nil
	}
	if d.selectedTable != 0 {
		return d.DeleteTable()
	}
	return d.InsertText("")
}

// Paste requests plain text. Failures before requesting are returned; completion
// failures use ConnectError even when the callback runs inline. Empty text is a
// no-op. A newer request,
// document/selection change, readonly transition or unmount cancels this one.
func (d *Editor) Paste() error {
	if d.readOnly || d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return errCommandUnavailable
	}
	s := d.operationState()
	d.cancelPreedit(true)
	if !s.sameSelection(d) || d.readOnly {
		return nil
	}
	if gui.App == nil || gui.App.Clipboard() == nil {
		return errClipboardUnavailable
	}
	d.cancelPaste()
	r := &pasteRequest{editor: d, state: d.operationState()}
	d.pendingPaste = r // RequestText may invoke the callback synchronously.
	gui.App.Clipboard().RequestText(r.complete)
	return nil
}

// A platform clipboard owner may retain its callback. Cancellation drops strong
// references to the editor and document without waiting for that callback.
type pasteRequest struct {
	editor *Editor
	state  operationState
}

func (d *Editor) cancelPaste() {
	if r := d.pendingPaste; r != nil {
		r.editor = nil
		r.state.model = nil
		d.pendingPaste = nil
	}
}

func (d *Editor) invalidateInput() {
	d.inputRevision++
	d.cancelPaste()
}

func (r *pasteRequest) complete(text string, err error) {
	d, state := r.editor, r.state
	r.editor, r.state.model = nil, nil
	if d == nil || d.pendingPaste != r {
		return
	}
	d.pendingPaste = nil
	if !state.valid(d) || d.readOnly {
		return
	}
	if err != nil {
		d.report(err)
		return
	}
	if text != "" {
		if d.selectedTable != 0 && !d.leaveTableSelection() {
			return
		}
		d.report(d.edit(func() error { return d.model.PasteText(text) }))
	}
}

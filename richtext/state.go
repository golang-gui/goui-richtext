package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
)

// State adds widget availability to the document's derived editing state.
// Formatting remains visible while read-only; mutating commands are disabled.
type State struct {
	document.State
	ReadOnly                       bool
	CanEdit                        bool
	TableSelected                  bool
	CanSelectTable, CanDeleteTable bool
}

// EditingState reports formatting and command availability. State reports GOUI style flags.
func (d *Editor) EditingState() State {
	s := State{State: d.model.State(), ReadOnly: d.readOnly}
	s.CanEdit = !d.Destroyed() && !d.suspended && !d.readOnly && gui.IsEnabled(d)
	s.TableSelected = d.selectedTable != 0
	s.CanSelectTable = !d.Destroyed() && !d.suspended && gui.IsEnabled(d) && d.model.CurrentTable() != 0
	s.CanDeleteTable = s.CanEdit && (s.CanSelectTable || s.TableSelected)
	if s.TableSelected {
		s.CanInsertRule, s.CanSetTextBlock, s.CanSetCodeBlock, s.CanInsertInline, s.CanLink = false, false, false, false, false
		s.CanInsertTable, s.CanInsertQuote = false, false
		s.CanInsertList = false
		s.CanFormat, s.CanList, s.CanAlign = false, false, false
		s.CanTask, s.CanSetTaskList = false, false
		s.CanIndent, s.CanOutdent = false, false
		s.CanInsertTableRowBefore, s.CanInsertTableRowAfter = false, false
		s.CanDeleteTableRow, s.CanInsertTableColumn, s.CanDeleteTableColumn = false, false, false
		s.CanAlignTableColumn = false
	}
	if !s.CanEdit {
		s.CanInsertRule, s.CanSetTextBlock, s.CanSetCodeBlock, s.CanInsertInline, s.CanLink = false, false, false, false, false
		s.CanInsertTable, s.CanInsertQuote = false, false
		s.CanInsertList = false
		s.CanFormat, s.CanList = false, false
		s.CanTask, s.CanSetTaskList = false, false
		s.CanIndent, s.CanOutdent = false, false
		s.CanUndo, s.CanRedo = false, false
		s.CanSetCodeLanguage = false
		s.CanAlign = false
		s.CanInsertTableRowBefore, s.CanInsertTableRowAfter = false, false
		s.CanDeleteTableRow, s.CanInsertTableColumn, s.CanDeleteTableColumn = false, false, false
		s.CanAlignTableColumn = false
	}
	return s
}

// ConnectStateChanged observes changes to EditingState, including pending formatting
// without a document edit. Query EditingState inside the callback for current values.
func (d *Editor) ConnectStateChanged(fn func()) signal.Handle {
	return d.stateSignal.Connect(func() {
		if !d.Destroyed() {
			fn()
		}
	})
}

func (d *Editor) notifyStateChanged() {
	if d.Destroyed() {
		return
	}
	d.syncCommands()
	if d.Destroyed() {
		return
	}
	d.refreshCodeOverlayVisibility()
	d.updateMenu()
	if d.Destroyed() {
		return
	}
	next := d.EditingState()
	if next == d.lastState {
		return
	}
	// Publish before calling external code so reentrant commands see the latest
	// notification baseline. The cache is never used to answer EditingState queries.
	d.lastState = next
	d.stateSignal.Emit()
}

func (d *Editor) SetEnabled(enabled bool) {
	if d.Enabled() != enabled {
		d.clearTableSelection()
		d.clearTaskSelection()
		d.invalidateInput()
	}
	d.WidgetBase.SetEnabled(enabled)
	d.notifyStateChanged()
}

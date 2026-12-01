package richtext

import "github.com/golang-gui/goui-richtext/document"

type tableCommand uint8

const (
	tableRowBefore tableCommand = iota
	tableRowAfter
	tableRowDelete
	tableColumnBefore
	tableColumnAfter
	tableColumnDelete
	tableAlignDefault
	tableAlignLeft
	tableAlignCenter
	tableAlignRight
	tableSelect
	tableDelete
)

func (d *Editor) canTableCommand(c tableCommand) bool {
	s := d.EditingState()
	switch c {
	case tableSelect:
		return s.CanSelectTable
	case tableDelete:
		return s.CanDeleteTable
	case tableRowBefore:
		return s.CanInsertTableRowBefore
	case tableRowAfter:
		return s.CanInsertTableRowAfter
	case tableRowDelete:
		return s.CanDeleteTableRow
	case tableColumnBefore, tableColumnAfter:
		return s.CanInsertTableColumn
	case tableColumnDelete:
		return s.CanDeleteTableColumn
	case tableAlignDefault, tableAlignLeft, tableAlignCenter, tableAlignRight:
		return s.CanAlignTableColumn
	}
	return false
}

func (d *Editor) runTableCommand(c tableCommand) {
	if !d.canTableCommand(c) {
		return
	}
	var err error
	switch c {
	case tableSelect:
		err = d.SelectTable()
	case tableDelete:
		err = d.DeleteTable()
	case tableRowBefore, tableRowAfter:
		err = d.InsertTableRow(c == tableRowAfter)
	case tableRowDelete:
		err = d.DeleteTableRow()
	case tableColumnBefore, tableColumnAfter:
		err = d.InsertTableColumn(c == tableColumnAfter)
	case tableColumnDelete:
		err = d.DeleteTableColumn()
	case tableAlignDefault, tableAlignLeft, tableAlignCenter, tableAlignRight:
		err = d.SetColumnAlignment(document.Alignment(c - tableAlignDefault))
	}
	d.report(err)
}

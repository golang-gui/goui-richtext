package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
)

// CommandID identifies an editor-owned operation, independent of its menu label.
type CommandID uint8

const (
	CommandUndo CommandID = iota
	CommandRedo
	CommandCut
	CommandCopy
	CommandPaste
	CommandDelete
	CommandSelectAll
	CommandBold
	CommandItalic
	CommandUnderline
	CommandStrike
	CommandCode
	CommandClearTextFormatting
	commandCount
)

type editorCommand struct {
	operation *gui.Command
	activate  signal.Handle
	shortcuts []*gui.Shortcut
}

// Command borrows a stable GOUI command for menus and other entry points.
// The editor owns activation, availability and shortcut associations. Its native
// input controller dispatches these operations after selection/IME preparation;
// the associated shortcuts describe that key map without adding another handler.
// Unmount disables commands; remount reuses them. Invalid IDs return nil.
func (d *Editor) Command(id CommandID) *gui.Command {
	if id >= commandCount {
		return nil
	}
	c := d.commands[id]
	if c == nil && !d.Destroyed() {
		c = &editorCommand{operation: gui.NewCommand()}
		d.commands[id] = c
	}
	if c == nil {
		return nil
	}
	d.bindCommand(id, c)
	c.operation.SetEnabled(d.commandEnabled(id))
	return c.operation
}

func (d *Editor) bindCommand(id CommandID, c *editorCommand) {
	if c.activate != nil || d.suspended || d.Destroyed() {
		return
	}
	c.activate = c.operation.ConnectActivate(func() { d.activateCommand(id) })
	epoch := d.mountEpoch
	for _, gesture := range commandGestures(id) {
		s := gui.NewShortcut(gesture)
		// Association notifications can synchronously unmount the editor.
		// Publish ownership first so that cleanup can detach this binding too.
		c.shortcuts = append(c.shortcuts, s)
		s.SetCommand(c.operation)
		if d.suspended || d.Destroyed() || d.mountEpoch != epoch {
			return
		}
	}
}

func (d *Editor) restoreCommands() {
	for id, c := range d.commands {
		if c != nil {
			d.bindCommand(CommandID(id), c)
		}
	}
	d.syncCommands()
}

func commandGestures(id CommandID) []gui.KeyGesture {
	gesture := func(key gui.Key) []gui.KeyGesture {
		return []gui.KeyGesture{{Key: key, Modifiers: gui.ModPrimary}}
	}
	switch id {
	case CommandUndo:
		return gesture(gui.KeyZ)
	case CommandRedo:
		return []gui.KeyGesture{{Key: gui.KeyZ, Modifiers: gui.ModPrimary | gui.ModShift}, {Key: gui.KeyY, Modifiers: gui.ModPrimary}}
	case CommandCut:
		return gesture(gui.KeyX)
	case CommandCopy:
		return gesture(gui.KeyC)
	case CommandPaste:
		return gesture(gui.KeyV)
	case CommandDelete:
		return []gui.KeyGesture{{Key: gui.KeyDelete}}
	case CommandSelectAll:
		return gesture(gui.KeyA)
	case CommandBold:
		return gesture(gui.KeyB)
	case CommandItalic:
		return gesture(gui.KeyI)
	case CommandUnderline:
		return gesture(gui.KeyU)
	case CommandClearTextFormatting:
		return gesture(gui.KeyBackslash)
	}
	return nil
}

func (d *Editor) commandEnabled(id CommandID) bool {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return false
	}
	if id <= CommandSelectAll {
		return d.canCommand(editCommand(id))
	}
	return d.EditingState().CanFormat
}

func (d *Editor) activateCommand(id CommandID) {
	if !d.commandEnabled(id) {
		return
	}
	if id <= CommandSelectAll {
		d.runCommand(editCommand(id))
		return
	}
	if id == CommandClearTextFormatting {
		d.run(d.model.ClearTextFormatting)
		return
	}
	attr := [...]document.Attr{document.AttrBold, document.AttrItalic, document.AttrUnderline, document.AttrStrike, document.AttrCode}[id-CommandBold]
	d.run(func() error { return d.model.Toggle(attr) })
}

func (d *Editor) syncCommands() {
	for id, c := range d.commands {
		if c != nil {
			c.operation.SetEnabled(d.commandEnabled(CommandID(id)))
		}
	}
}

func (d *Editor) releaseCommands() {
	for _, c := range d.commands {
		if c != nil {
			activate, shortcuts := c.activate, c.shortcuts
			c.activate, c.shortcuts = nil, nil
			if activate != nil {
				activate.Disconnect()
			}
			c.operation.SetEnabled(false)
			for _, s := range shortcuts {
				s.SetCommand(nil)
			}
		}
	}
}

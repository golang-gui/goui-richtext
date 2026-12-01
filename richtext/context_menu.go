package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/mlang"
)

type editMenu struct {
	popup    *gui.PopoverMenu
	items    map[editCommand]*gui.MenuItem
	links    map[linkCommand]*gui.MenuItem
	images   map[imageCommand]*gui.MenuItem
	tables   map[tableCommand]*gui.MenuItem
	state    operationState
	language signal.Handle
	commands []*editorCommand
}

// A context entry delegates to the editor's shared operation only while its
// captured target is still current. Its configured shortcuts use the same key
// map; they do not register another key handler on the popup.
func (m *editMenu) appendCommand(items *gui.Menu, label string, operation *gui.Command, action func()) *gui.MenuItem {
	c := &editorCommand{operation: gui.NewCommand()}
	c.activate = c.operation.ConnectActivate(action)
	for _, binding := range operation.Shortcuts() {
		s := gui.NewShortcut(binding.Gesture())
		s.SetCommand(c.operation)
		c.shortcuts = append(c.shortcuts, s)
	}
	m.commands = append(m.commands, c)
	item := items.Append(label, nil)
	item.SetCommand(c.operation)
	return item
}

func (m *editMenu) releaseCommands() {
	commands := m.commands
	m.commands = nil
	for _, c := range commands {
		c.activate.Disconnect()
		c.operation.SetEnabled(false)
		for _, s := range c.shortcuts {
			s.SetCommand(nil)
		}
	}
}

type linkCommand uint8

const (
	linkOpen linkCommand = iota
	linkCopy
	linkEdit
	linkRemove
)

func (d *Editor) installContextMenu() {
	c := gui.NewContextMenuEventController()
	// Interpret macOS Control-click before the target selection controller.
	c.SetPhase(gui.PhaseCapture)
	c.ConnectRequest(func(ctx gui.EventContext, info gui.ContextMenuInfo) {
		if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
			return
		}
		p, pointer := info.Position, info.HasPosition
		// Embedded controls own their pointer and keyboard context menus. Keep
		// capture for macOS Control-click on document text, but let a child
		// handle its request before changing the document's focus or caret.
		if pointer {
			if gui.Pick(d, p) != d {
				return
			}
		} else if !d.Focused() {
			return
		}
		d.report(d.showContextMenu(p, pointer))
		ctx.StopPropagation()
	})
	d.AddEventController(c)
}

func (d *Editor) showContextMenu(point geometry.Point, pointer bool) error {
	if d.Window() == nil || d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return nil
	}
	s := d.operationState()
	d.cancelPreedit(true)
	if !s.sameSelection(d) {
		return nil
	}
	d.input.Reset()
	s = d.operationState()
	d.Window().SetFocusedWidget(d)
	if !s.valid(d) {
		return nil
	}
	var target document.Link
	var picture ImageTarget
	var hasImage bool
	if pointer {
		target, _ = d.linkAtPoint(point)
		imageRange, hitImage := d.imageAt(point)
		if hitImage {
			picture, hasImage = d.ImageAt(d.projection.Position(imageRange.Start))
		}
		if !s.valid(d) {
			return nil
		}
		if hasImage && !d.imageSelected(imageRange.Start) {
			selection := document.Selection{Anchor: document.Position{Node: picture.Node, Offset: picture.Offset}, Caret: document.Position{Node: picture.Node, Offset: picture.Offset + len(document.ObjectText)}}
			if err := d.SetSelection(selection); err != nil {
				return err
			}
			if d.Selection() != selection {
				return nil
			}
		} else if !hasImage && !d.selectionContains(point) && !d.tableContainsSelectionPoint(point) {
			pos := d.hitText(point)
			if !s.valid(d) {
				return nil
			}
			expected := textedit.Selection{Anchor: pos.Offset, Caret: pos.Offset}
			d.moveTo(pos, false)
			if d.selection != expected {
				return nil
			}
		}
	} else {
		target, _ = d.LinkAt(d.Selection().Caret)
		rng := d.selection.Range()
		if rng.Start == rng.End {
			picture, hasImage = d.ImageAt(d.Selection().Caret)
		} else if rng.End-rng.Start == len(document.ObjectText) {
			picture, hasImage = d.ImageAt(d.projection.Position(rng.Start))
			hasImage = hasImage && picture.Offset == d.projection.Position(rng.Start).Offset
		}
		if hasImage {
			target, _ = d.LinkAt(document.Position{Node: picture.Node, Offset: picture.Offset})
			if target.Start > picture.Offset || target.End < picture.Offset+len(document.ObjectText) {
				target = document.Link{}
			}
		}
		if caret, ok := d.caretRect(); ok {
			point = geometry.Point{X: caret.X - d.scrollOffset.X, Y: caret.Y + caret.Height - d.scrollOffset.Y}
		}
		if !s.valid(d) {
			return nil
		}
	}
	// Selection callbacks may reload/unmount the editor during pointer placement.
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) || d.model != s.model || d.model.Revision() != s.revision || d.mountEpoch != s.mount {
		return nil
	}
	d.model.BreakGroup()
	if d.menu == nil {
		d.menu = &editMenu{popup: gui.NewPopoverMenu(d)}
	}
	m := d.menu
	m.releaseCommands()
	if m.language == nil {
		m.language = mlang.ConnectChanged(d.updateMenu)
	}
	m.state = d.operationState()
	items := gui.NewMenu()
	m.items = make(map[editCommand]*gui.MenuItem)
	m.links = make(map[linkCommand]*gui.MenuItem)
	m.images = make(map[imageCommand]*gui.MenuItem)
	m.tables = make(map[tableCommand]*gui.MenuItem)
	for c := commandUndo; c <= commandSelectAll; c++ {
		if c == commandCut || c == commandSelectAll {
			items.AppendSeparator()
		}
		operation := d.Command(CommandID(c))
		item := m.appendCommand(items, commandLabels[c](), operation, func() {
			// PopoverMenu hides before activation; hide/focus callbacks can reload
			// the document, move selection or replace this menu.
			if d.menu == m && m.popup.Menu() == items && m.state.sameSelection(d) {
				operation.Activate()
			}
		})
		item.SetEnabled(d.canCommand(c))
		item.Command().SetEnabled(d.canCommand(c))
		m.items[c] = item
	}
	if target.URL != "" {
		items.AppendSeparator()
		for c := linkOpen; c <= linkRemove; c++ {
			item := items.Append(linkLabels[c](), func() {
				if d.menu == m && m.popup.Menu() == items && m.state.sameSelection(d) {
					d.runLinkCommand(c, target)
				}
			})
			item.SetEnabled(d.canLinkCommand(c))
			m.links[c] = item
		}
	}
	if hasImage {
		items.AppendSeparator()
		for c := imageEdit; c <= imageReload; c++ {
			item := items.Append(imageLabels[c](), func() {
				if d.menu == m && m.popup.Menu() == items && m.state.sameSelection(d) {
					d.runImageCommand(c, picture)
				}
			})
			item.SetEnabled(d.canImageCommand(c))
			m.images[c] = item
		}
	}
	if d.EditingState().InTable {
		for c := tableRowBefore; c <= tableDelete; c++ {
			if c == tableRowBefore || c == tableColumnBefore || c == tableAlignDefault || c == tableSelect {
				items.AppendSeparator()
			}
			item := items.Append(tableLabels[c](), func() {
				if d.menu == m && m.popup.Menu() == items && m.state.sameSelection(d) {
					d.runTableCommand(c)
				}
			})
			item.SetEnabled(d.canTableCommand(c))
			m.tables[c] = item
		}
	}
	m.popup.SetMenu(items)
	return m.popup.ShowAt(point)
}

func (d *Editor) canLinkCommand(c linkCommand) bool {
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
		return false
	}
	switch c {
	case linkOpen:
		return true
	case linkCopy:
		return gui.App != nil && gui.App.Clipboard() != nil
	default:
		return !d.readOnly
	}
}

func (d *Editor) runLinkCommand(c linkCommand, target document.Link) {
	if !d.canLinkCommand(c) {
		return
	}
	current, ok := d.LinkAt(document.Position{Node: target.Node, Offset: target.Start})
	if !ok || current != target {
		return
	}
	switch c {
	case linkOpen:
		d.openLink(target)
	case linkCopy:
		d.report(gui.App.Clipboard().SetText(target.URL))
	case linkEdit:
		d.editLinkSignal.Emit(linkRequest{target, d.operationState()})
	case linkRemove:
		d.report(d.UpdateLink(target, "", ""))
	}
}

func (d *Editor) updateMenu() {
	m := d.menu
	if m == nil || !m.popup.Visible() {
		return
	}
	if !m.state.sameSelection(d) || d.preedit != nil {
		m.popup.Hide()
		return
	}
	for c, item := range m.items {
		item.SetLabel(commandLabels[c]())
		item.SetEnabled(d.canCommand(c))
		item.Command().SetEnabled(d.canCommand(c))
	}
	for c, item := range m.tables {
		item.SetLabel(tableLabels[c]())
		item.SetEnabled(d.canTableCommand(c))
	}
	for c, item := range m.images {
		item.SetLabel(imageLabels[c]())
		item.SetEnabled(d.canImageCommand(c))
	}
	for c, item := range m.links {
		item.SetLabel(linkLabels[c]())
		item.SetEnabled(d.canLinkCommand(c))
	}
}

func (d *Editor) releaseMenu() {
	if m := d.menu; m != nil {
		d.menu = nil
		m.releaseCommands()
		if m.language != nil {
			m.language.Disconnect()
			m.language = nil
		}
		m.popup.Hide()
	}
}

func (d *Editor) selectionContains(point geometry.Point) bool {
	point = point.Add(d.scrollOffset)
	rng := d.selection.Range()
	if rng.Start == rng.End || !d.layoutReady || d.preedit != nil {
		return false
	}
	i := d.blockAtPoint(point)
	if i < 0 {
		return false
	}
	b, cache := d.displayBlocks[i], &d.caches[i]
	local := geometry.Point{X: point.X - d.origins[i].X, Y: point.Y - d.origins[i].Y}
	start, end := max(rng.Start, b.Start), min(rng.End, b.End)
	if start < end {
		for _, rect := range cache.geom.Selection(textedit.Range{Start: start - b.Start, End: end - b.Start}) {
			if pointInRect(local, rect) {
				return true
			}
		}
	}
	return false
}

package richtext

import (
	"runtime"
	"time"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/events"
)

// docController delivers pointer and key events to an Editor. It is
// registered at PhaseTarget on the widget, mirroring gui.textEditController:
// text keys stop propagation so the native input method commits them through
// IMContext, while editing commands are consumed outright.
type docController struct {
	gui.EventControllerBase
	editor        *Editor
	dragging      bool
	gesture       *gui.GestureParticipation
	clicks        clickSequence
	linkPress     *linkPress
	taskPress     *taskPress
	imageDrag     *textedit.Range
	paragraphDrag *textedit.Range
	wordDrag      *textedit.Range
	dragPoint     geometry.Point // window-local; content moves during auto scroll
	scrollTimer   *gui.Timer
}

type taskPress struct {
	block docBlock
	state operationState
	point geometry.Point
	moved bool
}

type linkPress struct {
	link  document.Link
	state operationState
	point geometry.Point
	moved bool
}

// GOUI pointer events do not provide a click count. Keep a short sequence
// confined to the original click location; a fourth click starts a new one.
type clickSequence struct {
	last  time.Time
	point geometry.Point
	count int
}

func (s *clickSequence) reset() { *s = clickSequence{} }

func (s *clickSequence) press(now time.Time, point geometry.Point) int {
	elapsed := now.Sub(s.last)
	if !s.last.IsZero() && elapsed >= 0 && elapsed <= clickInterval && s.count < 3 && distanceMoved(point, s.point) <= clickDistance {
		s.count++
	} else {
		s.point, s.count = point, 1
	}
	s.last = now
	return s.count
}

var (
	_ gui.EventController   = (*docController)(nil)
	_ gui.GestureController = (*docController)(nil)
)

// CapturingPointer reports an active selection drag.
func (c *docController) CapturingPointer() bool { return c.dragging }

func (c *docController) Reset() {
	c.editor.clearTaskSelection()
	c.stopAutoScroll()
	gesture := c.gesture
	c.gesture = nil
	gesture.Reject()
	c.dragging = false
	c.linkPress = nil
	c.taskPress = nil
	c.imageDrag = nil
	c.paragraphDrag = nil
	c.wordDrag = nil
	c.clicks.reset()
}

func (c *docController) GestureAccepted(ctx gui.EventContext) {
	event, ok := ctx.Event().(events.PointerEvent)
	if !ok {
		return
	}
	point, ok := ctx.Position()
	if ok {
		c.beginSelection(ctx, event, point)
	}
}

func (c *docController) GestureCanceled(gui.GestureCancelReason) {
	c.stopAutoScroll()
	c.gesture = nil
	c.dragging = false
	c.linkPress = nil
	c.taskPress = nil
	c.imageDrag = nil
	c.paragraphDrag = nil
	c.wordDrag = nil
	c.clicks.reset()
}

func (c *docController) HandleEvent(ctx gui.EventContext) {
	d := c.editor
	if d.suspended || !gui.IsEnabled(d) {
		return
	}
	switch event := ctx.Event().(type) {
	case events.KeyEvent:
		if event.EventType == events.KeyDown {
			c.clicks.reset()
		}
		if event.EventType == events.KeyDown && d.editingKey(event) {
			event.PreventDefault()
			ctx.StopPropagation()
		} else if event.EventType == events.KeyDown && textInputKey(event) {
			// Reserve text for the focused editor, but let the native
			// text/IME path commit it through IMContext.
			ctx.StopPropagation()
		}
	case events.PointerEvent:
		if event.EventType == events.PointerLeave && !c.dragging {
			c.clicks.reset()
			return
		}
		point, ok := ctx.Position()
		if !ok {
			return
		}
		switch event.EventType {
		case events.PointerDown:
			if event.Button != events.PointerButtonLeft {
				c.clicks.reset()
				return
			}
			if gesture := gui.JoinGesture(ctx); gesture != nil {
				c.gesture = gesture
				gesture.Claim()
				return
			}
			c.beginSelection(ctx, event, point)
		case events.PointerMove:
			if c.clicks.count > 0 && distanceMoved(point, c.clicks.point) > clickDistance {
				c.clicks.reset()
			}
			if c.dragging {
				c.dragPoint = event.Position
				ctx.StopPropagation()
				if p := c.taskPress; p != nil {
					p.moved = p.moved || distanceMoved(point, p.point) > clickDistance
					return
				}
				if p := c.linkPress; p != nil {
					p.moved = p.moved || distanceMoved(point, p.point) > clickDistance
					return
				}
				c.updateDrag()
				c.syncAutoScroll()
			}
		case events.PointerUp:
			if event.Button == events.PointerButtonLeft && c.dragging {
				if c.clicks.count > 0 && distanceMoved(point, c.clicks.point) > clickDistance {
					c.clicks.reset()
				}
				c.stopAutoScroll()
				task := c.taskPress
				c.taskPress = nil
				press := c.linkPress
				c.linkPress = nil
				c.gesture = nil
				c.dragging = false
				c.imageDrag = nil
				c.paragraphDrag = nil
				c.wordDrag = nil
				ctx.StopPropagation()
				if task != nil && !task.moved && distanceMoved(point, task.point) <= clickDistance && task.state.valid(d) {
					if block, ok := d.taskAt(point); ok && block.ItemID == task.block.ItemID && task.state.valid(d) {
						// The checkbox leaves the text caret in place, possibly offscreen.
						d.report(d.editWithCaretReveal(false, func() error {
							return d.model.SetTask(block.ItemID, block.Task != document.TaskChecked)
						}))
					}
					return
				}
				if press != nil && !press.moved && distanceMoved(point, press.point) <= clickDistance && event.Modifiers == primaryModifier && press.state.valid(d) {
					if link, ok := d.linkAtPoint(point); ok && link == press.link && press.state.valid(d) {
						d.openLink(link)
					}
				}
			}
		}
	case events.WheelEvent:
		c.clicks.reset()
	}
}

// beginSelection places the caret, selects a word on the second click and the
// current paragraph (or literal code line) on the third click.
func (c *docController) beginSelection(ctx gui.EventContext, event events.PointerEvent, point geometry.Point) {
	d := c.editor
	d.clearTableSelection()
	d.clearTaskSelection()
	d.hasDesiredX = false
	count := 1
	if event.Modifiers == 0 {
		count = c.clicks.press(time.Now(), point)
	} else {
		c.clicks.reset()
	}
	c.dragging = true
	c.dragPoint = event.Position
	c.imageDrag = nil
	c.paragraphDrag = nil
	c.wordDrag = nil
	ctx.StopPropagation()
	state := d.operationState()
	d.cancelPreedit(true)
	if !state.sameSelection(d) {
		c.clicks.reset()
		return
	}
	state = d.operationState()
	if event.Modifiers == 0 || event.Modifiers == events.ModifierShift {
		if b, ok := d.taskMarkerAt(point, event.Modifiers == events.ModifierShift); ok {
			c.dragging = false
			c.clicks.reset()
			d.selectTask(b)
			return
		}
	}
	if event.Modifiers == 0 {
		if b, ok := d.taskAt(point); ok {
			c.taskPress = &taskPress{block: b, state: state, point: point}
			c.clicks.reset()
			return
		}
	}
	if event.Modifiers == primaryModifier {
		link, ok := d.linkAtPoint(point)
		if !state.valid(d) {
			c.clicks.reset()
			return
		}
		if ok {
			c.clicks.reset()
			c.linkPress = &linkPress{link: link, state: state, point: point}
			return
		}
	}
	if r, ok := d.imageAt(point); ok && state.valid(d) {
		c.clicks.reset()
		if event.Modifiers&events.ModifierShift != 0 {
			end := r.End
			if d.selection.Anchor > r.Start {
				end = r.Start
			}
			d.moveTo(textedit.Position{Offset: end}, true)
		} else {
			c.imageDrag = &r
			d.setSelection(textedit.Selection{Anchor: r.Start, Caret: r.End}, false, true)
		}
		return
	}
	if !state.valid(d) {
		c.clicks.reset()
		return
	}
	if event.Modifiers == 0 && d.continueAtTail(point) {
		c.clicks.reset()
		return
	}
	if count >= 2 {
		pos := d.hitText(point)
		if !state.valid(d) {
			c.clicks.reset()
			return
		}
		var rng textedit.Range
		if count == 2 {
			rng = d.wordAt(pos.Offset)
			c.wordDrag = &rng
		} else {
			rng = d.tripleClickRange(pos.Offset)
			c.paragraphDrag = &rng
			// The end of a long paragraph may be far outside the viewport.
			// The click is already visible, so do not scroll to that endpoint.
			d.revealPending = false
		}
		d.setSelection(textedit.Selection{Anchor: rng.Start, Caret: rng.End}, false, count == 2)
		return
	}
	pos := d.hitText(point)
	if state.valid(d) {
		d.moveTo(pos, event.Modifiers&events.ModifierShift != 0)
	}
}

// editingKey implements the document editor's key map. It reports whether
// the event was consumed.
func (d *Editor) editingKey(event events.KeyEvent) bool {
	// Host tab navigation must precede editing selection normalization and IME cancellation.
	if event.Key == events.KeyTab && event.Modifiers&^events.ModifierShift != 0 {
		return false
	}
	edge := keyNavigationEdge(event, runtime.GOOS == "darwin")
	if (event.Key == events.KeyHome || event.Key == events.KeyEnd) && edge == noNavigationEdge ||
		(event.Key == events.KeyPageUp || event.Key == events.KeyPageDown) && event.Modifiers&^events.ModifierShift != 0 {
		return false
	}

	if d.selectedTable != 0 {
		switch event.Key {
		case events.KeyDelete, events.KeyBackspace:
			if d.prepareEdit() {
				d.report(d.DeleteTable())
			}
			return true
		case events.KeyEscape:
			d.cancelTableSelection()
			return true
		case events.KeyArrowLeft, events.KeyHome:
			if edge == documentStart {
				break
			}
			d.collapseTableSelection(false)
			return true
		case events.KeyArrowRight, events.KeyEnd:
			if edge == documentEnd {
				break
			}
			d.collapseTableSelection(true)
			return true
		case events.KeyEnter, events.KeyTab:
			if !d.leaveTableSelection() {
				return true
			}
		}
	}
	if d.selectedTask != 0 {
		if event.Key == events.KeyDelete || event.Key == events.KeyBackspace {
			if d.prepareEdit() {
				d.run(d.model.RemoveTaskList)
			}
			return true
		}
		d.clearTaskSelection()
		if (event.Key == events.KeyArrowRight && edge != lineEnd) ||
			(event.Key == events.KeyHome && edge != documentStart) || event.Key == events.KeyEscape {
			return true
		}
		if event.Key == events.KeyArrowLeft && edge != lineStart {
			i := blockAt(d.blocks, d.selection.Caret)
			if i > 0 {
				d.moveTo(textedit.Position{Offset: d.blocks[i-1].End, Upstream: true}, false)
			}
			return true
		}
	}
	if event.Key == events.KeyEscape {
		// A document editor has no commit hook; Escape only cancels an
		// in-progress composition and otherwise bubbles.
		if d.preedit != nil {
			d.cancelPreedit(true)
			return true
		}
		return false
	}
	if d.preedit != nil && cancelsTextPreedit(event) {
		textModel, epoch := d.textModel, d.mountEpoch
		d.cancelPreedit(true)
		if d.textModel != textModel || d.mountEpoch != epoch {
			return true
		}
	}
	if d.preedit == nil && (cancelsTextPreedit(event) ||
		event.Key == events.KeyC && textCommand(event.Modifiers)) && !d.normalizeEditingSelection() {
		return true
	}
	shift := event.Modifiers&events.ModifierShift != 0
	command := textCommand(event.Modifiers)
	word := wordKeyModifier(event.Modifiers, runtime.GOOS == "darwin")
	if command {
		switch event.Key {
		case events.KeyBackslash:
			d.Command(CommandClearTextFormatting).Activate()
			return true
		case events.KeyB:
			d.Command(CommandBold).Activate()
			return true
		case events.KeyI:
			d.Command(CommandItalic).Activate()
			return true
		case events.KeyU:
			d.Command(CommandUnderline).Activate()
			return true
		case events.KeyA:
			d.Command(CommandSelectAll).Activate()
			return true
		case events.KeyC:
			d.Command(CommandCopy).Activate()
			return true
		case events.KeyX:
			d.Command(CommandCut).Activate()
			return true
		case events.KeyV:
			d.Command(CommandPaste).Activate()
			return true
		case events.KeyZ:
			if shift {
				d.Command(CommandRedo).Activate()
			} else {
				d.Command(CommandUndo).Activate()
			}
			return true
		case events.KeyY:
			d.Command(CommandRedo).Activate()
			return true
		}
	}
	switch event.Key {
	case events.KeyArrowUp, events.KeyArrowDown, events.KeyArrowLeft, events.KeyArrowRight, events.KeyHome, events.KeyEnd, events.KeyPageUp, events.KeyPageDown:
		d.ensureLayout(d.Rect().Size)
		if d.Destroyed() || !d.layoutReady {
			return true
		}
	}
	vertical := event.Key == events.KeyArrowUp || event.Key == events.KeyArrowDown || event.Key == events.KeyPageUp || event.Key == events.KeyPageDown
	if edge != noNavigationEdge || !vertical {
		d.hasDesiredX = false
	}
	if edge != noNavigationEdge {
		state := d.operationState()
		var pos textedit.Position
		switch edge {
		case lineStart, lineEnd:
			pos = d.lineEdge(edge == lineEnd)
		case documentEnd:
			pos = textedit.Position{Offset: d.textModel.Len(), Upstream: true}
		}
		if state.valid(d) {
			d.moveTo(pos, shift)
		}
		return true
	}
	switch event.Key {
	case events.KeyEnter, events.KeyNumpadEnter:
		if event.Modifiers == primaryModifier && d.model.State().CanSetCodeLanguage {
			selection := d.model.Selection()
			for _, b := range d.blocks {
				if b.ID == selection.Caret.Node && selection.Empty() && (d.selection.Caret == b.End || d.selection.Caret == b.End-1 && b.End > b.Start && d.projectedText[b.End-1] == '\n') && d.prepareEdit() {
					d.run(d.model.InsertParagraphAfterCode)
					break
				}
			}
			return true
		}
		d.enterKey(shift)
		return true
	case events.KeyTab:
		if d.model.State().InTable && !d.readOnly {
			d.run(func() error { return d.model.MoveTableCell(!shift) })
			return true
		}
		state := d.EditingState()
		if !state.CanEdit {
			return false
		}
		if state.CanOutdent && !state.CanSetCodeLanguage {
			if shift || state.CanIndent {
				d.run(func() error { return d.model.Indent(!shift) })
			}
			return true
		}
		if state.CanSetCodeLanguage && (shift || !d.model.Selection().Empty()) {
			d.run(func() error { return d.model.IndentCode(!shift) })
			return true
		}
		if !shift {
			d.insertText(d.selection.Range(), "\t", true, false)
			return true
		}
		return false
	case events.KeyBackspace, events.KeyDelete:
		d.deleteKey(event)
		return true
	case events.KeyArrowLeft, events.KeyArrowRight:
		if event.Key == events.KeyArrowLeft && event.Modifiers&^events.ModifierShift == 0 && d.model.Selection().Empty() {
			i := blockAt(d.blocks, d.selection.Caret)
			if i >= 0 {
				b := d.blocks[i]
				if b.Marker && b.Task != document.NotTask && b.Start == d.selection.Caret && !d.readOnly {
					d.selectTask(b)
					return true
				}
			}
		}
		right := event.Key == events.KeyArrowRight
		var pos textedit.Position
		if !shift && d.selection.Anchor != d.selection.Caret {
			pos = d.selectionEdge(right)
		} else if word {
			pos = textedit.Position{Offset: d.wordStep(d.selection.Caret, right), Upstream: false}
		} else {
			pos = d.horizontal(right)
		}
		d.moveTo(pos, shift)
		return true
	case events.KeyArrowUp, events.KeyArrowDown:
		if event.Key == events.KeyArrowDown && event.Modifiers == 0 && d.exitCodeDown() {
			return true
		}
		d.moveTo(d.vertical(event.Key == events.KeyArrowDown), shift)
		return true
	case events.KeyPageUp, events.KeyPageDown:
		state := d.operationState()
		pos := d.page(event.Key == events.KeyPageDown)
		if state.valid(d) {
			d.moveTo(pos, shift)
		}
		return true
	}
	return false
}

// enterKey splits the caret's block. Table cells and code blocks can contain
// line breaks; Shift+Enter in a single table cell navigates to the next row.
func (d *Editor) enterKey(shift bool) {
	if !d.prepareEdit() {
		return
	}
	state := d.model.State()
	sel := d.model.Selection()
	if shift && state.InTable && sel.Anchor.Node == sel.Caret.Node {
		d.run(d.model.EnterTable)
		return
	}
	if shift && state.Block != document.Heading {
		d.run(d.model.InsertLineBreak)
	} else {
		d.run(d.model.Split)
	}
}
func (d *Editor) deleteKey(event events.KeyEvent) {
	if !d.prepareEdit() {
		return
	}
	forward := event.Key == events.KeyDelete
	if event.Modifiers == 0 && d.tableSelectionKey(forward) {
		return
	}
	if wordKeyModifier(event.Modifiers, runtime.GOOS == "darwin") && d.selection.Range().Start == d.selection.Range().End {
		at := d.wordAdjacent(d.selection.Caret, forward)
		r := textedit.Range{Start: min(at, d.selection.Caret), End: max(at, d.selection.Caret)}
		if r.Start != r.End {
			d.insertText(r, "", true, false)
			return
		}
	}
	d.run(func() error { return d.model.Delete(forward) })
}

// logicalAdjacent steps one cluster inside the caret's block, crossing a hard
// newline byte as one step. Block edges return the edge itself: deleteKey
// treats them structurally before calling this.
func (d *Editor) logicalAdjacent(offset int, forward bool) int {
	if len(d.blocks) == 0 {
		return offset
	}
	i := blockAt(d.blocks, offset)
	if i < 0 {
		return offset
	}
	b := d.blocks[i]
	local := clampInt(offset-b.Start, 0, b.Len())
	text := d.projectedText
	if local > 0 && local < b.Len() {
		// A hard newline inside block text is one logical step, walked over
		// by one byte like a cluster edge of zero width.
		if forward && text[b.Start+local] == '\n' {
			return offset + 1
		}
		if !forward && text[b.Start+local-1] == '\n' {
			return offset - 1
		}
	}
	if !d.layoutReady || i >= len(d.caches) || !d.caches[i].built {
		return offset
	}
	return b.Start + d.caches[i].geom.Adjacent(local, forward)
}

// wordStep steps by word like wordAdjacent but crosses block boundaries at
// the block's edge so Ctrl+arrow walks the whole document.
func (d *Editor) wordStep(offset int, forward bool) int {
	next := d.wordAdjacent(offset, forward)
	if next != offset || len(d.blocks) == 0 {
		return next
	}
	i := blockAt(d.blocks, offset)
	if i < 0 {
		return offset
	}
	if forward && i+1 < len(d.blocks) {
		return d.blocks[i+1].Start
	}
	if !forward && i > 0 {
		return d.wordAdjacent(d.blocks[i-1].End, false)
	}
	return offset
}

func distanceMoved(a, b geometry.Point) float32 {
	dx, dy := a.X-b.X, a.Y-b.Y
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	return max(dx, dy)
}

// textInputKey follows GOUI's public key/modifier semantics for native text
// input, including Option, AltGraph and Windows Ctrl+Alt layouts.

func textInputKey(event events.KeyEvent) bool {
	key := event.Key
	if key != events.KeySpace && !(key >= events.KeyA && key <= events.KeyBackquote) &&
		!(key >= events.KeyNumpad0 && key <= events.KeyNumpadDecimal) {
		return false
	}
	mods := event.Modifiers &^ events.ModifierShift
	return mods == 0 || mods == events.ModifierOption || mods == events.ModifierAltGraph ||
		mods == events.ModifierControl|events.ModifierAlt
}

func textCommand(modifiers events.Modifiers) bool {
	return modifiers&^events.ModifierShift == primaryModifier
}

// editingKey implements the block editor's key map. It reports whether the
// event was consumed.

func cancelsTextPreedit(event events.KeyEvent) bool {
	switch event.Key {
	case events.KeyEscape, events.KeyArrowLeft, events.KeyArrowRight, events.KeyArrowUp, events.KeyArrowDown,
		events.KeyHome, events.KeyEnd, events.KeyPageUp, events.KeyPageDown, events.KeyBackspace, events.KeyDelete,
		events.KeyEnter, events.KeyNumpadEnter, events.KeyTab:
		return true
	case events.KeyA, events.KeyX, events.KeyV, events.KeyZ, events.KeyY:
		return textCommand(event.Modifiers)
	}
	return false
}

const clickInterval = 500 * time.Millisecond
const clickDistance = 4

var primaryModifier, _ = gui.ModPrimary.Resolve()

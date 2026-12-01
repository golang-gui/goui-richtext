package richtext

import (
	"errors"
	"reflect"
	"slices"
	"sort"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
)

type docBlock struct {
	ID                            uint64
	ListID, ItemID                uint64
	Kind                          document.Kind
	Level, Index                  int
	Info                          string
	Start, End                    int
	Indent, QuoteDepth, ListDepth int
	ListKind                      document.Kind
	Marker                        bool
	Tight                         bool
	Task                          document.TaskState
	TableID, RowID                uint64
	Column, Columns, Row          int
	Alignment                     document.Alignment
	Header                        bool
	TablePart                     string
}

func (b docBlock) Len() int { return b.End - b.Start }

type renderedDocument struct {
	Projection document.Projection
	Blocks     []docBlock
	Quotes     []quoteContainer
	Index      map[uint64]int
}

type quoteContainer struct {
	ID          uint64
	First, Last int
	Left, Right float32
}

func renderDocument(doc document.Document) renderedDocument {
	p := doc.Project()
	r := renderedDocument{Projection: p, Index: make(map[uint64]int, len(p.Leaves)), Blocks: make([]docBlock, 0, len(p.Leaves))}
	seen := map[uint64]bool{}
	quotes := map[uint64]int{}
	rowParts := make(map[uint64]string)
	for _, l := range r.Projection.Leaves {
		n := l.Node
		b := docBlock{Alignment: n.Alignment, Header: n.Header, ID: n.ID, Kind: n.Kind, Level: n.Level, Info: n.Info, Start: l.Start, End: l.End}
		for i, a := range l.Ancestors {
			if a.Kind == document.Quote {
				index, ok := quotes[a.ID]
				if !ok {
					index = len(r.Quotes)
					quotes[a.ID] = index
					r.Quotes = append(r.Quotes, quoteContainer{ID: a.ID, First: len(r.Blocks),
						Left:  float32(b.ListDepth)*docListIndent + float32(b.QuoteDepth)*docFrameInset,
						Right: float32(b.QuoteDepth) * docFrameInset})
				}
				r.Quotes[index].Last = len(r.Blocks)
				b.QuoteDepth++
			}
			if a.Kind.IsList() {
				b.ListDepth++
				b.ListID = a.ID
				b.ListKind = a.Kind
				b.Tight = a.Tight
				b.Index = max(0, a.Start) + l.Path[i+1]
			}
			if a.Kind == document.Table {
				b.TableID = a.ID
				b.Columns = len(a.Alignments)
				b.Row = l.Path[i+1]
				b.Column = l.Path[i+2]
				b.Alignment = a.Alignments[b.Column]
				if _, ok := rowParts[a.Children[0].ID]; !ok {
					body := 0
					for _, row := range a.Children {
						header := true
						for _, cell := range row.Children {
							header = header && cell.Header
						}
						part := ""
						if !header {
							if body%2 != 0 {
								part = "alternate"
							}
							body++
						}
						rowParts[row.ID] = part
					}
				}
			}
			if a.Kind == document.TableRow {
				b.RowID = a.ID
			}
			if a.Kind == document.ListItem {
				b.Task = a.Task
				b.ItemID = a.ID
				b.Marker = !seen[a.ID]
				seen[a.ID] = true
			}
		}
		b.Indent = b.ListDepth
		b.TablePart = rowParts[b.RowID]
		if b.Marker {
			b.Indent = max(0, b.Indent-1)
		}
		r.Index[b.ID] = len(r.Blocks)
		r.Blocks = append(r.Blocks, b)
	}
	return r
}

// New creates one whole-document rich-text surface with native input and focus.
func New() *Editor {
	state, _ := document.NewEditor(document.Document{})
	d := &Editor{model: state, wrapMode: gui.WrapWordChar, caretVisible: true, padding: geometry.UniformInsets(8)}
	d.textModel = textedit.NewModel("")
	d.SetName("markdoc-editor")
	d.SetFocusable(true)
	d.SetCursor(gui.CursorText)
	d.im = gui.NewIMContext()
	d.im.ConnectCommit(d.onCommit)
	d.im.ConnectPreedit(d.onPreedit)
	d.input = &docController{EventControllerBase: gui.NewEventControllerBase(gui.PhaseTarget), editor: d}
	d.AddEventController(d.input)
	d.installContextMenu()
	d.ConnectMount(d.handleMount)
	d.ConnectUnmount(d.handleUnmount)
	d.ConnectFocused(d.handleFocused)
	d.syncDocument(true)
	d.lastState = d.EditingState()
	return d
}
func (d *Editor) Document() document.Document   { return d.model.Document() }
func (d *Editor) Selection() document.Selection { return d.model.Selection() }
func (d *Editor) Revision() uint64              { return d.model.Revision() }
func (d *Editor) Text() string                  { return d.projectedText }
func (d *Editor) Marks() document.Span          { return d.model.Marks() }
func (d *Editor) ReadOnly() bool                { return d.readOnly }
func (d *Editor) SetReadOnly(v bool) {
	if d.Destroyed() || d.readOnly == v {
		return
	}
	defer d.notifyStateChanged()
	d.cancelPreedit(true)
	if d.Destroyed() {
		return
	}
	d.readOnly = v
	if d.codeHeaderDelegate != nil {
		d.RequestLayout()
	}
	d.clearTableSelection()
	d.clearTaskSelection()
	d.invalidateInput()
	d.model.BreakGroup()
	d.RequestPaint()
}
func (d *Editor) SetDocument(doc document.Document) error {
	defer d.notifyStateChanged()
	state, err := document.NewEditor(doc)
	if err != nil {
		return err
	}
	d.cancelPreedit(true)
	if d.Destroyed() {
		return errors.New("richtext: destroyed")
	}
	state.SetEditPlanner(d.editPlanner)
	d.model = state
	d.images = nil
	d.imageDimensions = nil
	d.imageVisibleSources = nil
	d.clearImageRetries()
	d.releaseAllLayouts()
	d.caches = nil
	d.rows = nil
	d.syncDocument(true)
	d.changeSignal.Emit()
	return nil
}
func (d *Editor) SetSelection(sel document.Selection) error {
	defer d.notifyStateChanged()
	d.cancelPreedit(true)
	if d.Destroyed() {
		return errors.New("richtext: destroyed")
	}
	if err := d.model.SetSelection(sel); err != nil {
		return err
	}
	d.syncDocument(true)
	d.selectSignal.Emit(d.selection)
	return nil
}

// ReplaceDocument applies a whole-document import without clearing edit history.
// SetDocument remains the explicit reload operation that starts a new history.
func (d *Editor) ReplaceDocument(doc document.Document) error {
	return d.edit(func() error {
		if err := d.model.ReplaceDocument(doc); err != nil {
			return err
		}
		d.clearTableSelection()
		d.clearTaskSelection()
		return nil
	})
}
func (d *Editor) ConnectChange(fn func()) signal.Handle { return d.changeSignal.Connect(fn) }
func (d *Editor) ConnectSelection(fn func(document.Selection)) signal.Handle {
	return d.selectSignal.Connect(func(textedit.Selection) { fn(d.Selection()) })
}
func (d *Editor) ConnectError(fn func(error)) signal.Handle { return d.errorSignal.Connect(fn) }
func (d *Editor) ConnectScrollIntoView(fn func(geometry.Rectangle)) signal.Handle {
	return d.revealSignal.Connect(fn)
}
func (d *Editor) report(err error) {
	if err != nil && !errors.Is(err, document.ErrUnavailable) && !errors.Is(err, errCommandUnavailable) && !d.Destroyed() {
		d.errorSignal.Emit(err)
	}
}
func (d *Editor) run(fn func() error) { d.report(d.edit(fn)) }
func (d *Editor) edit(fn func() error) error {
	return d.editWithCaretReveal(true, fn)
}

func (d *Editor) editWithCaretReveal(revealCaret bool, fn func() error) error {
	if d.Destroyed() || d.suspended || d.readOnly || !gui.IsEnabled(d) {
		return document.ErrUnavailable
	}
	defer d.notifyStateChanged()
	state, epoch := d.model, d.mountEpoch
	d.cancelPreedit(true)
	if state != d.model || epoch != d.mountEpoch || d.Destroyed() {
		return document.ErrUnavailable
	}
	rev := d.model.Revision()
	old := d.selection
	if err := fn(); err != nil {
		return err
	}
	d.syncDocument(revealCaret)
	if rev != d.model.Revision() {
		d.changeSignal.Emit()
	}
	if !d.Destroyed() && d.model == state && d.mountEpoch == epoch && old != d.selection {
		d.selectSignal.Emit(d.selection)
	}
	return nil
}
func (d *Editor) Toggle(a document.Attr) error {
	return d.edit(func() error { return d.model.Toggle(a) })
}
func (d *Editor) SetLink(url, title string) error {
	return d.edit(func() error { return d.model.SetLink(url, title) })
}

// SetTextColor changes the selection or pending typing foreground.
func (d *Editor) SetTextColor(c document.TextColor) error {
	return d.edit(func() error { return d.model.SetTextColor(c) })
}

// SetTextBackgroundColor changes the selection or pending typing background.
func (d *Editor) SetTextBackgroundColor(c document.TextColor) error {
	return d.edit(func() error { return d.model.SetTextBackgroundColor(c) })
}

// SetParagraphAlignment formats selected prose blocks as one undoable edit.
func (d *Editor) SetParagraphAlignment(a document.Alignment) error {
	return d.edit(func() error { return d.model.SetParagraphAlignment(a) })
}

// ClearNonLeftParagraphAlignment restores centered and right-aligned prose to
// the default, preserving existing explicit left alignment in the selection.
func (d *Editor) ClearNonLeftParagraphAlignment() error {
	return d.edit(func() error { return d.model.ClearNonLeftParagraphAlignment() })
}

func (d *Editor) SetBlock(k document.Kind, level int) error {
	return d.edit(func() error { return d.model.SetBlock(k, level) })
}

// SetCodeLanguage updates the selected code blocks through document history.
func (d *Editor) SetCodeLanguage(id string) error {
	return d.edit(func() error { return d.model.SetCodeLanguage(id) })
}

// SetCodeBlockLanguage edits a particular block while retaining the selection.
func (d *Editor) SetCodeBlockLanguage(node uint64, id string) error {
	return d.edit(func() error { return d.model.SetCodeBlockLanguage(node, id) })
}
func (d *Editor) Wrap(k document.Kind) error { return d.edit(func() error { return d.model.Wrap(k) }) }
func (d *Editor) Indent(in bool) error       { return d.edit(func() error { return d.model.Indent(in) }) }
func (d *Editor) InsertText(text string) error {
	if d.selectedTable != 0 {
		if d.readOnly || d.Destroyed() || d.suspended || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		if text == "" {
			return d.DeleteTable()
		}
		if !d.leaveTableSelection() {
			return document.ErrUnavailable
		}
	}
	return d.edit(func() error { return d.model.InsertText(text, false) })
}
func (d *Editor) Undo() bool {
	changed := false
	d.run(func() error { changed = d.model.Undo(); return nil })
	return changed
}
func (d *Editor) Redo() bool {
	changed := false
	d.run(func() error { changed = d.model.Redo(); return nil })
	return changed
}
func (d *Editor) syncDocument(revealCaret bool) {
	d.clearTableSelection()
	if d.input != nil {
		d.input.Reset()
	}
	d.invalidateInput()
	incremental := false
	if d.renderedDoc != d.model || d.renderedRev != d.model.Revision() {
		d.clearCodeLanguagePreview()
		incremental = d.updatePlainLeafProjection()
		if !incremental {
			r := renderDocument(d.model.Document())
			d.reconcileCaches(r.Blocks)
			referenced := map[string]bool{}
			for _, l := range r.Projection.Leaves {
				for _, in := range l.Node.Inlines {
					if in.Kind == document.ImageInline {
						referenced[in.Source] = true
					}
				}
			}
			for key := range d.images {
				if !referenced[key] {
					delete(d.images, key)
				}
			}
			d.projection = r.Projection
			d.projectedText = r.Projection.Text
			d.blocks = r.Blocks
			d.nodeIndex = r.Index
			d.quotes = r.Quotes
			d.textModel.SetText(d.projectedText)
		}
		d.textModel.ClearHistory()
		d.renderedDoc, d.renderedRev = d.model, d.model.Revision()
	}
	sel := d.model.Selection()
	d.selection.Anchor, _ = d.projection.Offset(sel.Anchor)
	d.selection.Caret, _ = d.projection.Offset(sel.Caret)
	d.caretUpstream = false
	d.hasDesiredX = false
	d.resetSearch()
	d.syncCacheCount()
	if incremental {
		d.prepared = false
		d.RequestLayout()
	} else {
		d.invalidate()
	}
	d.revealPending = d.revealPending || revealCaret
	d.syncBlink(true)
	d.scheduleSearchWork()
	d.notifySearchChanged()
}

// A confined text replacement changes no block structure or image references.
// Keep the existing projection and native layouts, adjusting the affected
// ancestor snapshots and the byte offsets that follow the edited leaf.
func (d *Editor) updatePlainLeafProjection() bool {
	if d.renderedDoc != d.model || d.renderedRev+1 != d.model.Revision() || d.composition != nil {
		return false
	}
	change, ok := d.model.LastLeafEdit()
	if !ok || change.Revision != d.model.Revision() || change.Before.ID != change.After.ID ||
		len(change.Before.Inlines) != len(change.After.Inlines) {
		return false
	}
	for i, old := range change.Before.Inlines {
		next := change.After.Inlines[i]
		old.Offset, next.Offset = 0, 0
		if old != next {
			return false
		}
	}
	before, after := change.Before, change.After
	before.Text = after.Text
	before.Spans, before.Inlines, before.HardBreaks = after.Spans, after.Inlines, after.HardBreaks
	if !reflect.DeepEqual(before, after) {
		return false
	}
	i, ok := d.nodeIndex[change.Before.ID]
	if !ok || i >= len(d.blocks) || i >= len(d.projection.Leaves) {
		return false
	}
	leaf := &d.projection.Leaves[i]
	if len(leaf.Path) == 0 || len(leaf.Ancestors) != len(leaf.Path)-1 || !slices.Equal(leaf.Path, change.Path) ||
		leaf.Path[0] != change.Root || !reflect.DeepEqual(leaf.Node, change.Before) || leaf.End > len(d.projectedText) {
		return false
	}
	parents := make(map[uint64]document.Node, len(leaf.Ancestors))
	child := change.After
	for depth := len(leaf.Ancestors) - 1; depth >= 0; depth-- {
		parent := leaf.Ancestors[depth]
		index := leaf.Path[depth+1]
		if index < 0 || index >= len(parent.Children) || parent.Children[index].ID != child.ID {
			return false
		}
		parent.Children = slices.Clone(parent.Children)
		parent.Children[index] = child
		parents[parent.ID], child = parent, parent
	}
	start, end := leaf.Start, leaf.End
	if err := d.textModel.ReplaceAtomic(textedit.Range{Start: start, End: end}, change.After.Text); err != nil {
		return false
	}
	delta := len(change.After.Text) - (end - start)
	d.projectedText = d.projectedText[:start] + change.After.Text + d.projectedText[end:]
	d.projection.Text = d.projectedText
	leaf.Node, leaf.End = change.After, end+delta
	d.blocks[i].End += delta
	for j := i + 1; j < len(d.blocks); j++ {
		d.blocks[j].Start += delta
		d.blocks[j].End += delta
		d.projection.Leaves[j].Start += delta
		d.projection.Leaves[j].End += delta
	}
	if len(parents) > 0 {
		for j := range d.projection.Leaves {
			for k, ancestor := range d.projection.Leaves[j].Ancestors {
				if updated, ok := parents[ancestor.ID]; ok {
					d.projection.Leaves[j].Ancestors[k] = updated
				}
			}
		}
	}
	return true
}
func (d *Editor) prepareEdit() bool {
	if d.readOnly || d.Destroyed() || d.suspended || !gui.IsEnabled(d) || d.Root() == nil {
		return false
	}
	state, epoch := d.model, d.mountEpoch
	d.cancelPreedit(true)
	return !d.Destroyed() && state == d.model && epoch == d.mountEpoch && d.normalizeEditingSelection()
}
func (d *Editor) insertText(rng textedit.Range, text string, atomic, coalesce bool) {
	if d.selectedTable != 0 {
		if text == "" {
			d.report(d.DeleteTable())
			return
		}
		if !d.leaveTableSelection() {
			return
		}
		rng = d.selection.Range()
	}
	if !d.prepareEdit() {
		return
	}
	if err := d.model.SetSelection(document.Selection{Anchor: d.projection.Position(rng.Start), Caret: d.projection.Position(rng.End)}); err != nil {
		d.report(err)
		return
	}
	d.run(func() error { return d.model.InsertText(text, coalesce && !atomic) })
}

// Preedit uses an isolated document preview. Canceling a composition, including
// one over a cross-container selection, never commits text or history.
func (d *Editor) onPreedit(text string, caret int) {
	d.clearTaskSelection()
	if d.readOnly || d.suspended || !gui.IsEnabled(d) || d.Root() == nil || d.resettingIME {
		return
	}
	if text != "" && !d.leaveTableSelection() {
		return
	}
	if text == "" {
		d.cancelPreedit(false)
		return
	}
	caret = len(textedit.Normalize(text[:textedit.ClampOffset(text, caret)]))
	text = textedit.Normalize(text)
	if d.preedit == nil {
		if !d.normalizeEditingSelection() {
			return
		}
		d.preedit = textedit.NewProjection(d.textModel, d.selection)
		d.model.BreakGroup()
	}
	d.preedit.Update(text, caret)
	preview, _, err := d.model.Preview(text)
	if err != nil {
		d.cancelPreedit(false)
		d.report(err)
		return
	}
	r := renderDocument(preview)
	d.composition = &r
	d.invalidateInput()
	d.nextCommitAtomic = true
	d.invalidate()
	d.syncBlink(true)
	d.updateMenu()
}
func (d *Editor) onCommit(commit gui.IMCommit) {
	if d.readOnly || d.suspended || !gui.IsEnabled(d) || d.Root() == nil || d.resettingIME {
		return
	}
	atomic := commit.Composed || d.preedit != nil || d.nextCommitAtomic
	d.cancelPreedit(false)
	d.nextCommitAtomic = false
	d.insertText(d.selection.Range(), commit.Text, atomic, !atomic)
}
func (d *Editor) cancelPreedit(reset bool) {
	if d.preedit == nil {
		return
	}
	d.preedit = nil
	d.composition = nil
	d.invalidateInput()
	d.invalidate()
	d.syncBlink(true)
	if reset {
		d.resetInputMethod()
	}
}
func (d *Editor) resetInputMethod() {
	if d.im == nil || d.resettingIME {
		return
	}
	d.resettingIME = true
	defer func() { d.resettingIME = false }()
	d.im.Reset()
}
func (d *Editor) displayText() string {
	if d.composition != nil {
		return d.composition.Projection.Text
	}
	return d.projectedText
}
func (d *Editor) mapDisplayBlocks() []docBlock {
	if d.composition != nil {
		return d.composition.Blocks
	}
	return d.blocks
}
func (d *Editor) displayQuotes() []quoteContainer {
	if d.composition != nil {
		return d.composition.Quotes
	}
	return d.quotes
}
func (d *Editor) displayCaret() textedit.Position {
	if p := d.preedit; p != nil {
		return textedit.Position{Offset: p.Replacement().Start + p.Caret()}
	}
	return textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
}

func blockAt(blocks []docBlock, offset int) int {
	i := sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= offset })
	return min(i, len(blocks)-1)
}

// InsertQuote wraps selected blocks in a new quote, including within a quote.
func (d *Editor) InsertQuote() error {
	return d.edit(func() error {
		if d.selectedTable != 0 || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		return d.model.InsertQuote()
	})
}

func (d *Editor) InsertRule() error { return d.edit(d.model.InsertRule) }

// InsertList wraps selected blocks or creates an empty child in a list item.
func (d *Editor) InsertList(kind document.Kind, task bool) error {
	return d.edit(func() error {
		if d.selectedTable != 0 || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		if err := d.model.InsertList(kind, task); err != nil {
			return err
		}
		d.clearTaskSelection()
		return nil
	})
}

// SetList applies the requested list type without toggling it off.
func (d *Editor) SetList(kind document.Kind) error {
	return d.edit(func() error {
		if d.selectedTable != 0 || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		return d.model.SetList(kind)
	})
}

// ClearTaskMarkers keeps selected list items and removes their task markers.
func (d *Editor) ClearTaskMarkers() error {
	return d.edit(func() error {
		if d.selectedTable != 0 || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		return d.model.ClearTaskMarkers()
	})
}

// SetTaskList converts selected blocks to tasks in one undoable operation.
func (d *Editor) SetTaskList() error {
	return d.edit(func() error {
		if d.selectedTable != 0 || !gui.IsEnabled(d) {
			return document.ErrUnavailable
		}
		return d.model.SetTaskList()
	})
}

// ToggleTaskList switches task list structure without changing completion.
func (d *Editor) ToggleTaskList() error { return d.edit(d.model.ToggleTaskList) }

// RemoveTaskList keeps selected task items' content and removes their wrappers.
func (d *Editor) RemoveTaskList() error { return d.edit(d.model.RemoveTaskList) }

func (d *Editor) ToggleTask() error { return d.edit(d.model.ToggleTask) }
func (d *Editor) InsertTable(rows, columns int) error {
	return d.edit(func() error { return d.model.InsertTable(rows, columns) })
}
func (d *Editor) InsertTableRow(after bool) error {
	return d.edit(func() error { return d.model.InsertTableRow(after) })
}
func (d *Editor) DeleteTableRow() error { return d.edit(d.model.DeleteTableRow) }
func (d *Editor) InsertTableColumn(after bool) error {
	return d.edit(func() error { return d.model.InsertTableColumn(after) })
}
func (d *Editor) DeleteTableColumn() error { return d.edit(d.model.DeleteTableColumn) }
func (d *Editor) SetColumnAlignment(a document.Alignment) error {
	return d.edit(func() error { return d.model.SetColumnAlignment(a) })
}
func (d *Editor) InsertInline(in document.Inline) error {
	return d.edit(func() error { return d.model.InsertInline(in) })
}

// ClearTextFormatting clears visual text marks without removing links or blocks.
func (d *Editor) ClearTextFormatting() error {
	return d.edit(d.model.ClearTextFormatting)
}

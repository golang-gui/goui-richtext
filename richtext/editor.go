// Package richtext provides a native rich-text widget backed by document.Editor.
package richtext

import (
	"image/color"
	"math"
	"slices"
	"sort"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
)

// Leaves are stacked vertically; container metadata controls list and quote
// insets independently of each leaf's own formatting.
const (
	docBlockGap      = 16
	docListGap       = 6
	docHeadingGap    = 24
	docListIndent    = 24
	docMarkerColumn  = 24
	docFrameInset    = 12
	docFramePadV     = 8
	docQuotePadV     = 6
	docRuleHeight    = 24
	docHeadingPadV   = 6
	docCellPadH      = 13
	docCellPadV      = 6
	docCodeFontScale = .9
)

type Editor struct {
	gui.WidgetBase

	model         *document.Editor
	editPlanner   document.EditPlanner
	projection    document.Projection
	composition   *renderedDocument
	readOnly      bool
	textModel     *textedit.Model
	projectedText string
	blocks        []docBlock
	nodeIndex     map[uint64]int
	renderedDoc   *document.Editor
	renderedRev   uint64
	quotes        []quoteContainer

	wrapMode            gui.WrapMode
	textAlign           gui.TextAlign
	padding             geometry.Insets
	contentMaxWidth     float32
	inheritedBackground bool

	selection     textedit.Selection
	caretUpstream bool
	desiredX      float32
	hasDesiredX   bool

	preedit           *textedit.Projection
	nextCommitAtomic  bool
	resettingIME      bool
	revealPending     bool
	inputRevision     uint64
	mountEpoch        uint64
	suspended         bool
	pendingPaste      *pasteRequest
	menu              *editMenu
	commands          [commandCount]*editorCommand
	openLinkSignal    signal.Signal1[linkRequest]
	editLinkSignal    signal.Signal1[linkRequest]
	editImageSignal   signal.Signal1[imageRequest]
	reloadImageSignal signal.Signal1[imageRequest]

	changeSignal signal.Signal0
	stateSignal  signal.Signal0
	lastState    State
	selectSignal signal.Signal1[textedit.Selection]
	errorSignal  signal.Signal1[error]
	revealSignal signal.Signal1[geometry.Rectangle]
	search       *editorSearch
	lastSearch   SearchState
	searchSignal signal.Signal0
	searchTimer  *gui.Timer
	searchTick   signal.Handle

	caches              []blockCache
	displayBlocks       []docBlock
	origins             []geometry.Point
	slots               []geometry.Rectangle
	quoteFrames         []geometry.Rectangle
	docHeight           float32
	docWidth            float32
	scrollOffset        geometry.Point
	scrolling           bool
	bottomScrollPending bool
	bottomScrollY       float32
	resizeAnchor        *readingAnchor
	styleEpoch          uint64
	textAppearance      textAppearance
	textAppearanceReady bool
	layoutReady         bool
	layoutWidth         float32
	rows                []layoutRow
	blockRows           []int
	heights             textedit.HeightIndex
	prepared            bool
	preparedInput       uint64
	preparedOffset      geometry.Point
	preparedSize        geometry.Size
	layoutIncomplete    bool
	layoutTimer         *gui.Timer
	cachedBlocks        map[int]struct{}
	cacheClock          uint64
	measureCache        []candidateLayout
	measureClock        uint64
	measureEntries      int
	measureBytes        int
	measureInitial      geometry.Size
	measureInitialReady bool
	layoutEpoch         uint64
	markers             map[markerKey]typography.TextLayout
	fontLines           map[typography.FontInfo]typography.TextLine
	imageLoader         ImageLoader
	images              map[string]loadedImage
	imageEpoch          uint64
	imageDimensions     map[string]geometry.Size
	imageRetries        map[imageRetryKey]*imageRetryControl
	imageLanguage       signal.Handle
	imageViewportSignal signal.Signal0
	imageVisibleSources map[string]bool
	imageViewOffset     geometry.Point
	imageClock          uint64
	imageRasters        map[imageRasterKey]*imageRaster

	selectedTable      uint64
	tableOrigin        document.Selection
	selectedTask       uint64 // transient structural selection; never part of document text
	input              *docController
	im                 gui.IMContext
	blinkTimer         *gui.Timer
	caretVisible       bool
	windowFocus        signal.Handle
	codeHeaderDelegate CodeBlockHeaderDelegate
	codeControlOverlay bool
	codeHeaders        map[uint64]gui.Widget
	codePreviewNode    uint64
	codePreviewID      string
}

// blockCache is one block's layout at a given width and style generation;
// content equality decides validity so a keystroke rebuilds only its block.
type blockCache struct {
	syntax        *codeSyntax
	syntaxApplied bool
	syntaxColors  syntaxPalette
	text          string
	spans         []document.Span
	width         float32
	epoch         uint64
	meta          docBlock
	built         bool
	layout        typography.TextLayout
	geom          textedit.Geometry
	height        float32
	textHeight    float32
	occupied      float32
	baseline      float32
	hasBaseline   bool
	markerCenterY float32
	textOffsetX   float32
	inlines       []document.Inline
	hardBreaks    []int
	objects       []inlinePaint
	used          uint64
}

type markerKey struct {
	text       string
	font       typography.FontInfo
	r, g, b, a uint32
}

var _ gui.IMClient = (*Editor)(nil)
var _ gui.ScrollIntoViewRequester = (*Editor)(nil)

// Padding returns the content insets in DIP, initially 8 on every edge.
func (d *Editor) Padding() geometry.Insets { return d.padding }

// SetPadding sets all four content insets. Negative or non-finite values become zero.
func (d *Editor) SetPadding(value geometry.Insets) {
	normalize := func(v float32) float32 {
		if v < 0 || math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return 0
		}
		return v
	}
	value = geometry.Insets{Left: normalize(value.Left), Top: normalize(value.Top), Right: normalize(value.Right), Bottom: normalize(value.Bottom)}
	if d.padding == value || d.Destroyed() {
		return
	}
	d.padding = value
	d.invalidate()
}

// ContentMaxWidth returns the centered content column's maximum width in DIP,
// including padding. Zero allows content to use the full viewport width.
func (d *Editor) ContentMaxWidth() float32 { return d.contentMaxWidth }

// SetInheritedBackground skips the editor background when the host already
// paints the same opaque color. Standalone editors paint their own by default.
func (d *Editor) SetInheritedBackground(inherited bool) {
	if d.inheritedBackground == inherited || d.Destroyed() {
		return
	}
	d.inheritedBackground = inherited
	d.RequestPaint()
}

// SetContentMaxWidth limits the content column without limiting the scroll viewport.
// Negative or non-finite values become zero (unlimited).
func (d *Editor) SetContentMaxWidth(value float32) {
	if value < 0 || math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
		value = 0
	}
	if d.contentMaxWidth == value || d.Destroyed() {
		return
	}
	d.contentMaxWidth = value
	d.invalidate()
}

// horizontalPadding keeps text, decorations and hit testing in the same coordinates.
func (d *Editor) horizontalPadding() (left, right float32) {
	return d.horizontalPaddingAt(d.layoutWidth)
}

func (d *Editor) horizontalPaddingAt(width float32) (left, right float32) {
	extra := float32(0)
	if d.contentMaxWidth > 0 {
		extra = max(0, (width-d.contentMaxWidth)/2)
	}
	return d.padding.Left + extra, d.padding.Right + extra
}

func (d *Editor) WrapMode() gui.WrapMode { return d.wrapMode }

// SetWrapMode sets the line-wrap policy; the zero value is WrapWordChar.
func (d *Editor) SetWrapMode(mode gui.WrapMode) {
	if d.wrapMode == mode {
		return
	}
	d.wrapMode = mode
	d.releaseAllLayouts()
	d.invalidate()
}

// TextAlign returns the paragraph alignment.
func (d *Editor) TextAlign() gui.TextAlign { return d.textAlign }

// SetTextAlign sets the paragraph alignment.
func (d *Editor) SetTextAlign(align gui.TextAlign) {
	if d.textAlign == align {
		return
	}
	d.textAlign = align
	d.releaseAllLayouts()
	d.invalidate()
}

// IMContext retains a stable native binding across read-only/focus callbacks.
// Commit and preedit handlers enforce editability; returning nil while read-only
// would strand native input when a host enables editing during focus delivery.
func (d *Editor) IMContext() gui.IMContext {
	if !gui.IsEnabled(d) {
		return nil
	}
	return d.im
}

func (d *Editor) handleMount() {
	d.mountEpoch++
	d.suspended = false
	d.restoreCommands()
	d.mountImageRetries()

	if w := d.Window(); w != nil && d.windowFocus == nil {
		d.windowFocus = w.ConnectFocus(func(focused bool) {
			if !focused {
				d.input.Reset()
				d.cancelPreedit(true)
				d.model.BreakGroup()
			}
			if !d.suspended {
				d.syncBlink(true)
			}
		})
	}
	d.syncBlink(true)
	d.scheduleSearchWork()
}

func (d *Editor) handleUnmount() {
	// Borrowed commands may be activated by synchronous cleanup callbacks.
	// Invalidate their target before changing selection or notifying observers.
	d.suspended = true
	d.releaseCommands()
	d.clearImageRetries()
	if d.imageLanguage != nil {
		d.imageLanguage.Disconnect()
		d.imageLanguage = nil
	}
	d.clearTableSelection()
	d.cancelLayoutWork()
	d.stopSearchWork(true)
	d.mountEpoch++
	d.cancelPaste()
	d.releaseMenu()
	d.input.Reset()
	d.input.scrollTimer = nil
	d.cancelPreedit(true)

	d.releaseAllLayouts()
	if d.windowFocus != nil {
		d.windowFocus.Disconnect()
		d.windowFocus = nil
	}
	if d.blinkTimer != nil {
		d.blinkTimer.Stop()
		d.blinkTimer = nil
	}
	d.caretVisible = true
	d.scrollOffset = geometry.Point{}
	d.scrolling = false
}

func (d *Editor) handleFocused(focused bool) {
	if !focused {
		d.cancelPreedit(false)
		d.input.Reset()
		d.model.BreakGroup()
	}
	d.syncBlink(true)
}

func (d *Editor) clampPosition(offset int) int {
	offset = min(max(0, offset), d.textModel.Len())
	for offset > 0 && !d.textModel.IsRuneBoundary(offset) {
		offset--
	}
	return offset
}

// snapPosition clamps to a rune boundary and then to the owning block's
// cluster edges; separators are never caret positions.
func (d *Editor) snapPosition(offset int) int {
	offset = d.clampPosition(offset)
	if !d.layoutReady || len(d.blocks) == 0 {
		return offset
	}
	i := blockAt(d.blocks, offset)
	if i < 0 {
		return offset
	}
	b := d.blocks[i]
	// An offset inside a separator clamps to the nearer block edge.
	local := clampInt(offset-b.Start, 0, b.Len())
	if !d.prepareBlock(i) {
		return offset
	}
	c := &d.caches[i]
	return b.Start + c.geom.Snap(local, false)
}

func (d *Editor) normalizeEditingSelection() bool {
	textModel, epoch := d.textModel, d.mountEpoch
	state := d.operationState()
	anchor := d.snapPosition(d.selection.Anchor)
	if !state.sameSelection(d) {
		return false
	}
	caret := d.snapPosition(d.selection.Caret)
	if !state.sameSelection(d) {
		return false
	}
	sel := textedit.Selection{Anchor: anchor, Caret: caret}
	if sel != d.selection {
		d.setSelection(sel, false, false)
	}
	return !d.Destroyed() && !d.suspended && gui.IsEnabled(d) && d.Root() != nil &&
		d.textModel == textModel && d.mountEpoch == epoch && d.model == state.model && d.model.Revision() == state.revision
}

func (d *Editor) setSelection(sel textedit.Selection, upstream, reveal bool) {
	d.clearTableSelection()
	d.clearTaskSelection()
	defer d.notifyStateChanged()
	defer d.notifySearchChanged()
	if err := d.model.SetSelection(document.Selection{Anchor: d.projection.Position(sel.Anchor), Caret: d.projection.Position(sel.Caret)}); err != nil {
		d.report(err)
		return
	}
	changed := d.selection != sel
	if changed || d.caretUpstream != upstream {
		if changed {
			d.model.BreakGroup()
		}
		d.invalidateInput()
		d.selection, d.caretUpstream = sel, upstream
		d.RequestPaint()
		d.syncBlink(true)
	}
	if reveal {
		d.revealPending = true
		d.RequestLayout()
	}
	if changed {
		d.selectSignal.Emit(sel)
	}
}

// moveTo places the caret at a document position, optionally extending the
// selection from its anchor.
func (d *Editor) moveTo(pos textedit.Position, extend bool) {
	sel := d.selection
	sel.Caret = pos.Offset
	if !extend {
		sel.Anchor = pos.Offset
	}
	d.setSelection(sel, pos.Upstream, true)
}

// hitText maps a widget-local point to a document position.
func (d *Editor) hitText(point geometry.Point) textedit.Position {
	d.ensureLayout(d.Rect().Size)
	point = point.Add(d.scrollOffset)
	i := d.blockAtPoint(point)
	if i < 0 {
		return textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
	}
	if !d.prepareBlock(i) {
		return textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
	}
	b := d.displayBlocks[i]
	origin := d.origins[i]
	c := &d.caches[i]
	local := c.geom.Hit(geometry.Point{X: point.X - origin.X, Y: point.Y - origin.Y})
	if b.Kind == document.CodeBlock && c.height < c.textHeight+2*docFramePadV+d.codeHeaderHeight(b) {
		// The final source LF has no passive display row. Hit the last
		// visible row instead of placing a caret below the code frame.
		last := c.geom.LineMetrics(c.geom.LineCount() - 2)
		if point.Y-origin.Y >= last.Y+last.Height {
			local = c.geom.HitLine(c.geom.LineCount()-2, point.X-origin.X)
		}
	}
	pos := textedit.Position{Offset: b.Start + local.Offset, Upstream: local.Upstream}
	if p := d.preedit; p != nil {
		pos.Offset = p.ModelOffset(pos.Offset, pos.Upstream)
	}
	return pos
}

// blockAtY picks the block whose slot contains y; gaps resolve to the nearer
// neighbour so clicking between paragraphs lands on the closer edge.
func (d *Editor) blockAtY(y float32) int {
	if len(d.displayBlocks) == 0 {
		return -1
	}
	i := sort.Search(len(d.slots), func(i int) bool { return d.slots[i].Y+d.slots[i].Height > y })
	if i == len(d.slots) {
		return i - 1
	}
	if i > 0 && y < d.slots[i].Y {
		prev := d.slots[i-1]
		if y-(prev.Y+prev.Height) <= d.slots[i].Y-y {
			return i - 1
		}
	}
	return i
}

// localPos resolves a document position to its block and block-local
// geometry position.
func (d *Editor) localPos(pos textedit.Position) (int, textedit.Position, bool) {
	if len(d.blocks) == 0 {
		return 0, pos, false
	}
	i := blockAt(d.blocks, pos.Offset)
	if !d.prepareBlock(i) {
		return 0, pos, false
	}
	b := d.blocks[i]
	local := pos.Offset - b.Start
	if local < 0 || local > b.Len() {
		local = clampInt(local, 0, b.Len())
	}
	return i, d.caches[i].breakAffinity(textedit.Position{Offset: local, Upstream: pos.Upstream}), true
}

// caretRect returns the caret rectangle in content coordinates.
func (d *Editor) caretRect() (geometry.Rectangle, bool) {
	return d.caretRectFor(d.displayCaret())
}

func (d *Editor) caretRectFor(pos textedit.Position) (geometry.Rectangle, bool) {
	d.ensureLayout(d.Rect().Size)
	target := d.displayBlocks
	if len(target) == 0 {
		return geometry.Rectangle{}, false
	}
	i := blockAt(target, pos.Offset)
	if !d.prepareBlock(i) {
		return geometry.Rectangle{}, false
	}
	b := target[i]
	origin := d.origins[i]
	local := pos.Offset - b.Start
	if local < 0 || local > b.Len() {
		local = clampInt(local, 0, b.Len())
	}
	c := &d.caches[i]
	r := c.geom.Caret(c.breakAffinity(textedit.Position{Offset: local, Upstream: pos.Upstream}))
	return geometry.Rect(r.X+origin.X, r.Y+origin.Y, r.Width, r.Height), true
}

// --- navigation ------------------------------------------------------------

// horizontal steps one cluster, crossing block boundaries at the ends.
func (d *Editor) horizontal(right bool) textedit.Position {
	pos := textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
	if !d.layoutReady || len(d.blocks) == 0 {
		return pos
	}
	i, local, _ := d.localPos(pos)
	c := &d.caches[i]
	if p, ok := c.horizontal(local, right); ok {
		return textedit.Position{Offset: d.blocks[i].Start + p.Offset, Upstream: p.Upstream}
	}
	if right && i+1 < len(d.blocks) {
		return textedit.Position{Offset: d.blocks[i+1].Start}
	}
	if !right && i > 0 {
		prev := d.blocks[i-1]
		return textedit.Position{Offset: prev.End, Upstream: true}
	}
	return pos
}

// vertical steps one visual line, continuing into the neighbouring text
// block at the stored horizontal position; rules are skipped like gaps.
func (d *Editor) vertical(down bool) textedit.Position {
	pos := textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
	if !d.layoutReady || len(d.blocks) == 0 {
		return pos
	}
	i, local, _ := d.localPos(pos)
	c := &d.caches[i]
	if !d.hasDesiredX {
		if r, ok := d.caretRectFor(pos); ok {
			d.desiredX, d.hasDesiredX = r.X, true
		}
	}
	line := c.geom.LineIndex(local)
	if down {
		line++
	} else {
		line--
	}
	if line >= 0 && line < d.navigationLines(i) {
		x := d.desiredX - d.origins[i].X
		p := c.geom.HitLine(line, x)
		return textedit.Position{Offset: d.blocks[i].Start + p.Offset, Upstream: p.Upstream}
	}
	step := 1
	if !down {
		step = -1
	}
	for j := i + step; j >= 0 && j < len(d.blocks); j += step {
		if d.blocks[j].Kind == document.Rule {
			continue
		}
		if d.blocks[i].TableID != 0 && d.blocks[j].TableID == d.blocks[i].TableID && d.blocks[j].Column != d.blocks[i].Column {
			continue
		}
		if !d.prepareBlock(j) {
			return pos
		}
		cj := &d.caches[j]
		if d.navigationLines(j) == 0 {
			continue
		}
		targetLine := 0
		if !down {
			targetLine = d.navigationLines(j) - 1
		}
		x := d.desiredX - d.origins[j].X
		p := cj.geom.HitLine(targetLine, x)
		return textedit.Position{Offset: d.blocks[j].Start + p.Offset, Upstream: p.Upstream}
	}
	return pos
}

// lineEdge moves to the start or end of the caret's visual line.
func (d *Editor) lineEdge(end bool) textedit.Position {
	if !d.layoutReady || len(d.blocks) == 0 {
		if end {
			return textedit.Position{Offset: d.textModel.Len(), Upstream: true}
		}
		return textedit.Position{}
	}
	i, local, _ := d.localPos(textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream})
	c := &d.caches[i]
	line := c.geom.LineIndex(local)
	p := c.geom.LineEdge(line, end)
	if p.Upstream && c.hardBreakAt(p.Offset-1) {
		p.Offset--
		p.Upstream = false
	}
	return textedit.Position{Offset: d.blocks[i].Start + p.Offset, Upstream: p.Upstream}
}

// wordAt returns the word range at offset, clamped to the owning block so
// separators can never join a selection.
func (d *Editor) wordAt(offset int) textedit.Range {
	if len(d.blocks) == 0 {
		return textedit.Range{}
	}
	i := blockAt(d.blocks, offset)
	b := d.blocks[i]
	rng := d.textModel.WordAt(offset)
	rng.Start = max(rng.Start, b.Start)
	rng.End = min(rng.End, b.End)
	c := &d.caches[i]
	if c.built {
		rng.Start = b.Start + c.geom.Snap(rng.Start-b.Start, false)
		rng.End = b.Start + c.geom.Snap(rng.End-b.Start, true)
	}
	return rng
}

// A visible wrap or an embedded text break does not split a paragraph.
// Literal code and retained HTML use logical lines, excluding the newline.
func (d *Editor) tripleClickRange(offset int) textedit.Range {
	if len(d.blocks) == 0 {
		return textedit.Range{}
	}
	b := d.blocks[blockAt(d.blocks, offset)]
	rng := textedit.Range{Start: b.Start, End: b.End}
	if b.Kind == document.CodeBlock || b.Kind == document.HTMLBlock {
		line, err := d.textModel.LineRange(d.textModel.LineAt(offset))
		if err == nil {
			rng.Start = max(rng.Start, line.Start)
			rng.End = min(rng.End, line.End)
		}
	}
	return rng
}

// wordAdjacent steps by word within the caret's block.
func (d *Editor) wordAdjacent(offset int, forward bool) int {
	if len(d.blocks) == 0 {
		return offset
	}
	b := d.blocks[blockAt(d.blocks, offset)]
	if !forward {
		i, local, _ := d.localPos(textedit.Position{Offset: offset})
		c := &d.caches[i]
		prev := c.geom.Adjacent(local.Offset, false)
		for prev > 0 {
			r, _ := utf8.DecodeRuneInString(d.projectedText[b.Start+prev : b.End])
			if !unicode.IsSpace(r) {
				break
			}
			next := c.geom.Adjacent(prev, false)
			if next == prev {
				break
			}
			prev = next
		}
		return d.navigationWordAt(b.Start + prev).Start
	}
	rng := d.navigationWordAt(offset)
	if rng.End == offset {
		i, local, _ := d.localPos(textedit.Position{Offset: offset})
		c := &d.caches[i]
		return b.Start + c.geom.Adjacent(local.Offset, true)
	}
	end := rng.End
	for end < b.End {
		ch, size := utf8.DecodeRuneInString(d.projectedText[end:b.End])
		if !unicode.IsSpace(ch) || ch == '\n' || ch == '\r' {
			break
		}
		end += size
	}
	i, _, _ := d.localPos(textedit.Position{Offset: end})
	c := &d.caches[i]
	if c.built {
		end = b.Start + c.geom.Snap(end-b.Start, true)
	}
	return end
}

// Word navigation uses a continuous Han run, matching Typora's Ctrl+word
// behavior, while double-click selection retains Unicode word segmentation.
func (d *Editor) navigationWordAt(offset int) textedit.Range {
	rng := d.wordAt(offset)
	b := d.blocks[blockAt(d.blocks, offset)]
	if rng.Start >= rng.End {
		return rng
	}
	r, _ := utf8.DecodeRuneInString(d.projectedText[rng.Start:rng.End])
	if !unicode.Is(unicode.Han, r) {
		return rng
	}
	for rng.Start > b.Start {
		r, size := utf8.DecodeLastRuneInString(d.projectedText[b.Start:rng.Start])
		if !unicode.Is(unicode.Han, r) {
			break
		}
		rng.Start -= size
	}
	for rng.End < b.End {
		r, size := utf8.DecodeRuneInString(d.projectedText[rng.End:b.End])
		if !unicode.Is(unicode.Han, r) {
			break
		}
		rng.End += size
	}
	return rng
}

// selectionEdge collapses toward the visual endpoint of the selection.
func (d *Editor) selectionEdge(right bool) textedit.Position {
	rng := d.selection.Range()
	first := textedit.Position{Offset: rng.Start, Upstream: false}
	last := textedit.Position{Offset: rng.End, Upstream: true}
	if !d.layoutReady {
		if right {
			return last
		}
		return first
	}
	a, okA := d.caretRectFor(first)
	b, okB := d.caretRectFor(last)
	if !okA || !okB {
		if right {
			return last
		}
		return first
	}
	if a.Y > b.Y || a.Y == b.Y && a.X > b.X {
		first, last = last, first
	}
	if right {
		return last
	}
	return first
}

// --- layout ----------------------------------------------------------------

// Measure sizes the document under the parent constraint, mirroring gui.Label
// but reporting the stack's extent.
func (d *Editor) Measure(c layout.Constraint) layout.Measurement {
	if !d.Visible() {
		return layout.Measurement{}
	}
	measured, ok := d.measureCandidate(d.measureSize(c.Max))
	if !ok {
		return layout.Measurement{}
	}
	if !d.layoutReady && (d.Rect().Width <= 0 || d.Rect().Height <= 0) {
		d.measureInitial, d.measureInitialReady = measured.Size, true
	}
	measured.Size = d.constrainSize(c, measured.Size)
	return measured
}

// Arrange stores the widget bounds and flushes a pending caret reveal.
func (d *Editor) Arrange(rect geometry.Rectangle) {
	if d.scrolling && d.Rect().Size != rect.Size && !d.input.dragging && !d.revealPending && d.resizeAnchor == nil {
		d.captureReadingAnchor()
	}
	d.WidgetBase.Arrange(rect)
	if !d.scrolling {
		d.ensureLayout(rect.Size)
		if d.Destroyed() || d.suspended {
			return
		}
		d.flushReveal()
	}
	d.arrangeCodeHeaders()
	d.arrangeImageRetries()
	d.trimImageCache()
	d.notifyImageViewport()
}

func (d *Editor) flushReveal() {
	if d.revealPending {
		state := d.operationState()
		d.revealPending = false
		d.ensureLayout(d.Rect().Size)
		if !state.sameSelection(d) || !d.layoutReady {
			return
		}
		if d.Focused() || d.search != nil && d.search.reveal {
			if caret, ok := d.selectionRevealRect(); ok {
				pad := geometry.Insets{Left: max(4, d.padding.Left), Top: max(4, d.padding.Top), Right: max(4, d.padding.Right), Bottom: max(4, d.padding.Bottom)}
				target := geometry.Rect(caret.X-pad.Left, caret.Y-pad.Top, caret.Width+pad.Horizontal(), caret.Height+pad.Vertical())
				extent := d.ContentSize()
				x := revealPosition(d.scrollOffset.X, d.Rect().Width, target.X, target.Width, extent.Width)
				y := revealPosition(d.scrollOffset.Y, d.Rect().Height, target.Y, target.Height, extent.Height)
				needsScroll := x != d.scrollOffset.X || y != d.scrollOffset.Y
				d.revealPending = needsScroll || d.layoutIncomplete
				if !d.revealPending && d.search != nil {
					d.search.reveal = false
				}
				if needsScroll {
					d.revealSignal.Emit(target)
				}
			}
		}
	}
}

// ensureLayout rebuilds stale block layouts, then the origin map. It is the
// single entry point that keeps paint, hit testing and reveal coherent.
func (d *Editor) ensureLayout(size geometry.Size) {
	d.layoutVisible(size)
}

func (d *Editor) cacheValid(c *blockCache, b docBlock, text string, spans []document.Span, width float32) bool {
	b.Start, b.End = 0, 0
	return c.built && c.meta == b && c.width == width && c.epoch == d.styleEpoch &&
		c.text == text && slices.Equal(c.spans, spans) && slices.Equal(c.inlines, d.inlineObjects(b.ID)) && slices.Equal(c.hardBreaks, d.layoutNode(b.ID).HardBreaks)
}

func (d *Editor) buildCache(c *blockCache, b docBlock, text string, spans []document.Span, width float32) {
	d.buildBlockCache(c, b, text, spans, width, false)
}

// Candidate measurement owns its temporary native resources and never starts
// image loads or syntax work. The live viewport alone publishes those effects.
func (d *Editor) buildBlockCache(c *blockCache, b docBlock, text string, spans []document.Span, width float32, candidate bool) bool {
	d.releaseObjects(c)
	c.textOffsetX = 0
	c.baseline, c.hasBaseline = 0, false
	c.markerCenterY = 0
	if c.layout != nil {
		c.layout.Destroy()
		c.layout = nil
	}
	c.built, c.text, c.spans, c.width, c.epoch = true, text, slices.Clone(spans), width, d.styleEpoch
	c.syntaxApplied = false
	c.syntaxColors = nil
	if b.Kind != document.CodeBlock {
		c.syntax = nil
	} else if info := d.codeHighlightInfo(b); !candidate && (c.syntax == nil || c.syntax.text != text || c.syntax.languageID != codeLanguage(info)) {
		c.syntax = newCodeSyntax(text, info)
	}
	c.meta = b
	c.meta.Start, c.meta.End = 0, 0
	c.inlines = slices.Clone(d.inlineObjects(b.ID))
	c.hardBreaks = slices.Clone(d.layoutNode(b.ID).HardBreaks)
	if b.Kind == document.Rule {
		c.geom = textedit.NewGeometry(nil, nil, 0, docRuleHeight)
		c.height, c.occupied = docRuleHeight, 0
		c.textHeight = c.height
		return true
	}
	format := d.blockFormat(b)
	if gui.App == nil || gui.App.Typography() == nil {
		c.geom = textedit.NewGeometry(nil, nil, len(text), pointLineHeight(format.Font.Size))
		c.textHeight = pointLineHeight(format.Font.Size)
		c.height, c.occupied = d.blockHeight(b, c.textHeight), 0
		return true
	}
	context := gui.App.Typography()
	layoutContent := layoutText(b.Kind, text, c.hardBreaks)
	l, err := context.NewTextLayout(layoutContent, format, width, measureExtent)
	if err != nil {
		c.geom = textedit.NewGeometry(nil, nil, len(text), pointLineHeight(format.Font.Size))
		c.textHeight = pointLineHeight(format.Font.Size)
		c.height, c.occupied = d.blockHeight(b, c.textHeight), 0
		d.report(err)
		return false
	}
	c.layout = l
	if len(spans) > 0 {
		codeColor, _ := gui.ResolveWidgetStyle(d, StyleInlineCode, style.PartDefault, style.Normal).ForegroundColor()
		applySpanLayout(l, text, spans, format, d.linkColor(), codeColor)
	}
	if !d.prepareObjects(c, l, width, format, candidate) {
		return false
	}
	lines, clusters := l.MeasureMetrics()
	ow, oh := l.MeasureSize()
	c.textOffsetX = alignedTextOffset(lines, width, format.TextAlign)
	if b.Marker && text == "" && (len(lines) == 0 || lines[0].Height <= 0 || lines[0].Baseline <= lines[0].Y) {
		// CoreText supplies no line for an empty layout. Use the font's
		// vertical metrics for the item's zero-length editing line.
		if line := d.fontLine(context, format.Font); line.Height > 0 {
			lines, oh = []typography.TextLine{line}, line.Height
		}
	}
	empty := pointLineHeight(format.Font.Size)
	if len(lines) > 0 {
		first := lines[0]
		c.baseline, c.hasBaseline = first.Baseline, true
		c.markerCenterY = first.Y + first.Height/2
	} else {
		c.markerCenterY = empty / 2
	}
	for i := range c.objects {
		obj := &c.objects[i]
		for _, cluster := range clusters {
			if cluster.Start == obj.object.Offset {
				line := lines[cluster.LineIndex]
				obj.rect = geometry.Rect(cluster.X, line.Baseline-obj.baseline, obj.width, obj.height)
				if b.Marker && cluster.LineIndex == 0 && obj.image != nil {
					fontLine := d.fontLine(context, format.Font)
					if fontLine.Height > 0 && obj.height > fontLine.Height {
						// Follow the text sharing the baseline with the tall image.
						c.markerCenterY = line.Baseline - fontLine.Baseline + fontLine.Y + fontLine.Height/2
					}
				}
				break
			}
		}
	}
	c.geom = textGeometry(layoutContent, lines, clusters, empty)
	if oh <= 0 {
		oh = empty
	}
	c.textHeight = oh
	c.height, c.occupied = d.blockHeight(b, oh), ow
	return true
}

// fontLine measures a space in the native font and caches only its vertical
// metrics. The probe layout is independent of the content's byte offsets.
func (d *Editor) fontLine(context typography.Context, font typography.FontInfo) typography.TextLine {
	if line, ok := d.fontLines[font]; ok {
		return line
	}
	probe, err := context.NewTextLayout(" ", typography.TextFormat{Font: font}, measureExtent, measureExtent)
	if err != nil {
		return typography.TextLine{}
	}
	defer probe.Destroy()
	lines, _ := probe.MeasureMetrics()
	if len(lines) == 0 || lines[0].Height <= 0 || lines[0].Baseline <= lines[0].Y {
		return typography.TextLine{}
	}
	line := typography.TextLine{Y: lines[0].Y, Height: lines[0].Height, Baseline: lines[0].Baseline}
	if d.fontLines == nil {
		d.fontLines = make(map[typography.FontInfo]typography.TextLine)
	}
	d.fontLines[font] = line
	return line
}

func (d *Editor) blockHeight(b docBlock, textHeight float32) float32 {
	if b.Kind == document.CodeBlock || b.Kind == document.HTMLBlock {
		return textHeight + 2*docFramePadV + d.codeHeaderHeight(b)
	}
	if b.Kind == document.Heading && b.Level <= 2 {
		return textHeight + docHeadingPadV + 1
	}
	return textHeight
}

// layoutMetric contains only geometry needed to compute an extent. It never
// owns text layouts, objects, hit-test clusters, or mutable viewport state.
type layoutMetric struct {
	height, occupied, textOffsetX float32
	baseline                      float32
	hasBaseline                   bool
}

func metricOf(c *blockCache) layoutMetric {
	return layoutMetric{c.height, c.occupied, c.textOffsetX, c.baseline, c.hasBaseline}
}

// computeOrigins publishes geometry only for the allocated viewport. Natural
// measurements use the same calculation without touching the published state.
func (d *Editor) computeOrigins(width float32) {
	d.computeGeometry(width, d.displayBlocks, func(i int) layoutMetric { return metricOf(&d.caches[i]) }, true)
}

func (d *Editor) computeGeometry(width float32, blocks []docBlock, metric func(int) layoutMetric, publish bool) (geometry.Size, float32) {
	paddingLeft, paddingRight := d.horizontalPaddingAt(width)
	if publish {
		if cap(d.origins) < len(blocks) {
			d.origins = make([]geometry.Point, len(blocks))
			d.slots = make([]geometry.Rectangle, len(blocks))
		} else {
			d.origins = d.origins[:len(blocks)]
			d.slots = d.slots[:len(blocks)]
		}
	}
	y := d.padding.Top
	maxX := float32(0)
	quotes := d.displayQuotes()
	if publish {
		d.quoteFrames = slices.Grow(d.quoteFrames[:0], len(quotes))[:len(quotes)]
	}
	nextQuote := 0
	var active []int
	firstOriginY := float32(0)
	for i, b := range blocks {
		if publish {
			row := &d.rows[d.blockRows[i]]
			if i == row.first {
				row.top = y
			}
		}
		for nextQuote < len(quotes) && quotes[nextQuote].First == i {
			q := quotes[nextQuote]
			if publish {
				d.quoteFrames[nextQuote] = geometry.Rect(paddingLeft+q.Left, y, max(0, width-paddingLeft-paddingRight-q.Left-q.Right), 0)
			}
			active = append(active, nextQuote)
			nextQuote++
			y += docQuotePadV
		}
		c := metric(i)
		origin := d.textOriginAt(b, width)
		origin.Y = y
		rowHeight := c.height
		if b.Kind == document.TableCell {
			first := i - b.Column
			for j := first; j < first+b.Columns; j++ {
				rowHeight = max(rowHeight, metric(j).height)
			}
			rowHeight += 2 * docCellPadV
			origin.X += float32(b.Column) * d.cellWidth(b, width)
			origin.Y += docCellPadV
		}
		if b.Kind == document.CodeBlock || b.Kind == document.HTMLBlock {
			origin.Y += docFramePadV + d.codeHeaderHeight(b)
		}
		if i == 0 {
			firstOriginY = origin.Y
		}
		origin.X += c.textOffsetX
		left := paddingLeft + float32(b.ListDepth)*docListIndent + float32(b.QuoteDepth)*docFrameInset
		right := paddingRight + float32(b.QuoteDepth)*docFrameInset
		slot := geometry.Rect(left, y, max(0, width-left-right), c.height)
		if b.Kind == document.TableCell {
			cellWidth := d.cellWidth(b, width)
			slot = geometry.Rect(d.textOriginAt(b, width).X-docCellPadH+float32(b.Column)*cellWidth, y, cellWidth, rowHeight)
			if b.Column == b.Columns-1 {
				y += rowHeight
			}
		} else {
			y += c.height
		}
		for len(active) > 0 && quotes[active[len(active)-1]].Last == i {
			y += docQuotePadV
			at := active[len(active)-1]
			if publish {
				d.quoteFrames[at].Height = y - d.quoteFrames[at].Y
			}
			active = active[:len(active)-1]
		}
		if i < len(blocks)-1 {
			y += blockGap(b, blocks[i+1])
		}
		maxX = max(maxX, origin.X+c.occupied+d.textRightPadAt(b, width))
		if b.Kind == document.TableCell {
			maxX = max(maxX, slot.X+slot.Width+paddingRight)
		}
		if publish {
			d.origins[i], d.slots[i] = origin, slot
			row := &d.rows[d.blockRows[i]]
			if i+1 == row.end {
				if height := y - row.top; row.height != height {
					row.height = height
					d.heights.Set(d.blockRows[i], height)
				}
			}
		}
	}
	size := geometry.Size{Width: maxX, Height: y + d.padding.Bottom}
	if publish {
		d.docWidth, d.docHeight = size.Width, size.Height
	}
	return size, firstOriginY
}

func blockGap(a, b docBlock) float32 {
	if a.TableID != 0 && a.TableID == b.TableID {
		return 0
	}
	if a.ListID != 0 && a.ListID == b.ListID && a.ItemID != b.ItemID && a.Tight && b.Tight {
		return docListGap
	}
	if b.Kind == document.Heading {
		return docHeadingGap
	}
	return docBlockGap
}

// textOrigin is the block's text inset inside the widget.
func (d *Editor) textOrigin(b docBlock) geometry.Point {
	return d.textOriginAt(b, d.layoutWidth)
}

func (d *Editor) textOriginAt(b docBlock, width float32) geometry.Point {
	left, _ := d.horizontalPaddingAt(width)
	x := left + float32(b.Indent)*docListIndent + float32(b.QuoteDepth)*docFrameInset
	if b.Marker {
		x += docMarkerColumn
	}
	if b.Kind == document.TableCell {
		x += docCellPadH
	}
	if b.Kind == document.CodeBlock || b.Kind == document.HTMLBlock {
		x += docFrameInset
	}
	return geometry.Point{X: x}
}

func (d *Editor) textRightPad(b docBlock) float32 {
	return d.textRightPadAt(b, d.layoutWidth)
}

func (d *Editor) textRightPadAt(b docBlock, width float32) float32 {
	_, right := d.horizontalPaddingAt(width)
	pad := right + float32(b.QuoteDepth)*docFrameInset
	if b.Kind == document.CodeBlock || b.Kind == document.HTMLBlock {
		pad += docFrameInset
	}
	return pad
}

// syncCacheCount grows or shrinks the per-block cache slice to the block
// count; display blocks are always 1:1 with model blocks.
func (d *Editor) syncCacheCount() {
	want := len(d.blocks)
	for len(d.caches) > want {
		last := &d.caches[len(d.caches)-1]
		if last.layout != nil {
			last.layout.Destroy()
			last.layout = nil
		}
		d.releaseObjects(last)
		last.built = false
		d.caches = d.caches[:len(d.caches)-1]
	}
	for len(d.caches) < want {
		d.caches = append(d.caches, blockCache{})
	}
}

func (d *Editor) invalidate() {
	d.layoutEpoch++
	d.layoutReady = false
	d.prepared = false
	d.RequestLayout()
}

func (d *Editor) releaseAllLayouts() {
	d.clearImageRasters()
	d.measureCache = nil
	d.measureEntries, d.measureBytes = 0, 0
	d.measureInitialReady = false
	d.layoutEpoch++
	d.cancelLayoutWork()
	d.bottomScrollPending = false
	d.resizeAnchor = nil
	for i := range d.caches {
		if d.caches[i].layout != nil {
			d.caches[i].layout.Destroy()
			d.caches[i].layout = nil
		}
		d.releaseObjects(&d.caches[i])
		d.caches[i].built = false
		d.caches[i].syntaxColors = nil
	}
	for text, l := range d.markers {
		if l != nil {
			l.Destroy()
		}
		delete(d.markers, text)
	}
	d.fontLines = nil
	d.layoutReady = false
	d.prepared = false
	d.cachedBlocks = nil
}

// StyleChanged preserves native layouts when only paint-time styling changed.
func (d *Editor) StyleChanged() {
	if !gui.IsEnabled(d) {
		d.cancelPaste()
	}
	appearance := d.resolveTextAppearance()
	changed := !d.textAppearanceReady || appearance != d.textAppearance || d.syntaxColorsChanged()
	d.textAppearance, d.textAppearanceReady = appearance, true
	if changed {
		d.styleEpoch++
		d.releaseAllLayouts()
		d.invalidate()
	}
	// Backgrounds, selection, caret and decorations resolve at paint time; the
	// host already schedules a repaint for the style notification.
	d.notifyStateChanged()
}

// blockFormat resolves the block's base font: the widget style under a
// heading's size and weight or a code block's family.
func (d *Editor) blockFormat(b docBlock) typography.TextFormat {
	base := d.baseFormat()
	font := base.Font
	textColor := base.TextColor
	if b.QuoteDepth > 0 {
		if c, ok := gui.ResolveWidgetStyle(d, StyleQuote, style.PartDefault, style.Normal).ForegroundColor(); ok {
			textColor = c
		}
	}
	switch b.Kind {
	case document.Heading:
		if size := headingSize(b.Level, font.Size); size > 0 {
			font.Size = size
		}
		font.Weight = typography.FontWeightBold
		if c, ok := gui.ResolveWidgetStyle(d, StyleHeading, "h"+itoa(b.Level), style.Normal).ForegroundColor(); ok {
			textColor = c
		}
	case document.CodeBlock, document.HTMLBlock:
		font.Family = codeFontFamily()
		font.Size *= docCodeFontScale
		font.Weight = typography.FontWeightRegular
		font.Style = typography.FontStyleNormal
		if c, ok := gui.ResolveWidgetStyle(d, StyleCodeBlock, style.PartDefault, style.Normal).ForegroundColor(); ok {
			textColor = c
		}
	}
	align := d.textAlign
	if b.Kind == document.TableCell {
		if b.Header {
			font.Weight = typography.FontWeightBold
		}
	}
	if b.Kind == document.TableCell || b.Alignment != document.AlignDefault {
		switch b.Alignment {
		case document.AlignCenter:
			align = typography.TextAlignCenter
		case document.AlignRight:
			align = typography.TextAlignEnd
		default:
			align = typography.TextAlignBegin
		}
	}
	return typography.TextFormat{
		Font:      font,
		WrapMode:  d.wrapMode,
		TextAlign: align,
		TextColor: textColor,
	}
}

// baseFormat resolves the widget style, falling back to the theme label style
// for unset font fields. Range font requests resolve zero fields to fixed
// defaults, so spans must receive this resolved base along.
func (d *Editor) baseFormat() typography.TextFormat {
	state := d.State()
	name := d.StyleName()
	if name == "" {
		name = styleEditor
	}
	s := gui.ResolveWidgetStyle(d, name, style.PartDefault, state)
	var labelStyle style.Style
	labelLoaded := false
	loadLabel := func() style.Style {
		if !labelLoaded {
			labelStyle = gui.ResolveWidgetStyle(d, "label", style.PartDefault, state)
			labelLoaded = true
		}
		return labelStyle
	}
	family, ok := s.FontFamily()
	if !ok && name != "label" {
		family, _ = loadLabel().FontFamily()
	}
	size, ok := s.FontSize()
	if !ok && name != "label" {
		size, _ = loadLabel().FontSize()
	}
	foreground, ok := s.ForegroundColor()
	if !ok && name != "label" {
		foreground, _ = loadLabel().ForegroundColor()
	}
	return typography.TextFormat{
		Font:      typography.FontInfo{Family: family, Size: size},
		WrapMode:  d.wrapMode,
		TextAlign: d.textAlign,
		TextColor: foreground,
	}
}

// --- painting --------------------------------------------------------------

// Paint draws the editor background, block chrome, inline chips, selection,
// text, markers and the blinking caret.
func (d *Editor) Paint(p gui.Painter) {
	if d.Destroyed() || !d.Visible() {
		return
	}
	if !d.inheritedBackground {
		if bg, ok := d.resolvedStyle(style.PartDefault).BackgroundColor(); ok && bg != nil {
			p.FillRect(geometry.Rectangle{Size: d.Rect().Size}, graphics.ColorOf(bg))
		}
	}
	d.ensureLayout(d.Rect().Size)
	if d.Destroyed() || !d.layoutReady {
		return
	}
	if d.scrollOffset != (geometry.Point{}) {
		p.Save()
		defer p.Restore()
		p.SetTransform(geometry.Translate(-d.scrollOffset.X, -d.scrollOffset.Y))
	}
	for _, frame := range d.quoteFrames {
		if frame.Y+frame.Height >= d.scrollOffset.Y && frame.Y <= d.scrollOffset.Y+d.Rect().Height {
			d.paintQuote(p, frame)
		}
	}
	first, last := d.paintRange()
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		switch b.Kind {
		case document.CodeBlock, document.HTMLBlock:
			d.paintFrame(p, d.slots[i], StyleCodeBlock)
		case document.Rule:
			d.paintRule(p, d.slots[i])
		case document.TableCell:
			if b.Column == 0 {
				d.paintTableRow(p, i)
			}
		case document.Heading:
			if b.Level <= 2 {
				d.paintHeadingRule(p, d.slots[i], b.Level)
			}
		}
	}
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if d.measuredBlock(i) && b.Kind != document.CodeBlock && b.Kind != document.HTMLBlock && b.Kind != document.Rule {
			d.paintCodeChips(p, i, b)
			d.paintTextBackgrounds(p, i)
		}
	}
	d.paintSearch(p, false)
	selectedTables := d.selectedTables()
	if d.preedit == nil {
		d.paintTableSelection(p, selectedTables, first, last)
		if selColor, ok := d.resolvedStyle("selection").BackgroundColor(); ok {
			brush := graphics.ColorOf(selColor)
			rng := d.selection.Range()
			for i := first; i < last; i++ {
				b := d.displayBlocks[i]
				if !d.measuredBlock(i) {
					continue
				}
				if selectedTables[b.TableID] || d.cellTextSelected(b) {
					continue
				}
				s, e := max(rng.Start, b.Start), min(rng.End, b.End)
				if s >= e {
					continue
				}
				c := &d.caches[i]
				for _, selected := range textSelectionRanges(c, textedit.Range{Start: s - b.Start, End: e - b.Start}) {
					for _, r := range c.geom.Selection(selected) {
						r = r.Translate(d.origins[i])
						p.FillRect(r, brush)
					}
				}
			}
		}
	}
	if d.preedit != nil {
		d.paintPreeditUnderline(p)
	}
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if b.Kind == document.Rule || d.caches[i].layout == nil || !d.measuredBlock(i) {
			continue
		}
		p.DrawTextLayout(d.origins[i], d.caches[i].layout)
		if !d.paintObjects(p, i) {
			return
		}
	}
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if d.measuredBlock(i) {
			d.paintMarker(p, i, b)
		}
		if d.Destroyed() || !d.layoutReady {
			return
		}
	}
	d.paintSearch(p, true)
	caretIndex := blockAt(d.displayBlocks, d.displayCaret().Offset)
	if d.Focused() && d.selectedTask == 0 && d.selectedTable == 0 && caretIndex >= first && caretIndex < last && d.measuredBlock(caretIndex) {
		if rect, ok := d.caretRect(); ok {
			if d.im != nil {
				d.im.SetCaretRect(rect.Translate(d.scrollOffset.Scale(-1)))
			}
			if c, has := d.resolvedStyle("caret").ForegroundColor(); has && d.caretVisible {
				p.FillRect(rect, graphics.ColorOf(c))
			}
		}
	}
}

func (d *Editor) paintQuote(p gui.Painter, slot geometry.Rectangle) {
	s := gui.ResolveWidgetStyle(d, StyleQuote, style.PartDefault, style.Normal)
	if c, ok := s.BackgroundColor(); ok && c != nil {
		p.FillRect(slot, graphics.ColorOf(c))
	}
	width, _ := s.BorderWidth()
	if c, ok := s.BorderColor(); ok && c != nil && width > 0 {
		p.FillRect(geometry.Rect(slot.X, slot.Y, min(width, slot.Width), slot.Height), graphics.ColorOf(c))
	}
}

func (d *Editor) paintHeadingRule(p gui.Painter, slot geometry.Rectangle, level int) {
	if c, ok := gui.ResolveWidgetStyle(d, StyleHeading, "h"+itoa(level), style.Normal).BorderColor(); ok && c != nil {
		p.FillRect(geometry.Rect(slot.X, slot.Y+slot.Height-1, slot.Width, 1), graphics.ColorOf(c))
	}
}

func (d *Editor) paintFrame(p gui.Painter, slot geometry.Rectangle, styleName string) {
	s := gui.ResolveWidgetStyle(d, styleName, style.PartDefault, style.Normal)
	gui.PaintStyledBox(p, slot, s)
}

func (d *Editor) paintRule(p gui.Painter, slot geometry.Rectangle) {
	c, ok := gui.ResolveWidgetStyle(d, StyleRule, style.PartDefault, style.Normal).BackgroundColor()
	if !ok || c == nil {
		if edge, edgeOK := gui.ResolveWidgetStyle(d, StyleCodeBlock, style.PartDefault, style.Normal).BorderColor(); edgeOK {
			c = edge
		}
	}
	if c == nil {
		return
	}
	y := slot.Y + slot.Height/2 - 0.5
	p.FillRect(geometry.Rect(slot.X, y, slot.Width, 1), graphics.ColorOf(c))
}

func (d *Editor) paintPreeditUnderline(p gui.Painter) {
	c, ok := d.resolvedStyle("caret").ForegroundColor()
	if !ok {
		return
	}
	brush := graphics.ColorOf(c)
	r := d.preedit.Replacement()
	rng := textedit.Range{Start: r.Start, End: r.Start + len(d.preedit.Text())}
	for i, b := range d.displayBlocks {
		s, e := max(rng.Start, b.Start), min(rng.End, b.End)
		if s >= e {
			continue
		}
		cache := &d.caches[i]
		for _, rect := range cache.geom.Selection(textedit.Range{Start: s - b.Start, End: e - b.Start}) {
			rect = rect.Translate(d.origins[i])
			rect.Y += rect.Height - 1
			rect.Height = 1
			p.FillRect(rect, brush)
		}
	}
}

// paintMarker draws the list marker in its column: a dot for bullets, a
// cached number layout for ordered items.
func (d *Editor) paintMarker(p gui.Painter, i int, b docBlock) {
	if !b.Marker {
		return
	}
	c := &d.caches[i]
	if c.layout == nil || c.geom.LineCount() == 0 {
		return
	}
	origin := d.origins[i]
	markerColor, ok := gui.ResolveWidgetStyle(d, styleEditor, style.PartDefault, style.Normal).ForegroundColor()
	if !ok || markerColor == nil {
		if f := d.baseFormat().TextColor; f != nil {
			markerColor = f
		}
	}
	if markerColor == nil {
		return
	}
	brush := graphics.ColorOf(markerColor)
	if b.Task != document.NotTask {
		d.paintTask(p, i, b, brush)
		return
	}
	if b.ListKind == document.BulletList {
		cx := origin.X - 14
		cy := origin.Y + c.markerCenterY
		p.FillEllipse(geometry.Point{X: cx, Y: cy}, 3, 3, brush)
		return
	}
	text := "1."
	if b.Index >= 0 {
		text = itoa(b.Index) + "."
	}
	l := d.markerLayout(text, b, markerColor)
	if l == nil {
		return
	}
	mw, mh := l.MeasureSize()
	baseline := mh * .8
	if lines, _ := l.MeasureMetrics(); len(lines) > 0 {
		baseline = lines[0].Baseline
	}
	p.DrawTextLayout(geometry.Point{X: origin.X - 6 - mw, Y: origin.Y + c.baseline - baseline}, l)
}

func (d *Editor) markerLayout(text string, b docBlock, markerColor color.Color) typography.TextLayout {
	if d.markers == nil {
		d.markers = map[markerKey]typography.TextLayout{}
	}
	format := d.blockFormat(b)
	format.TextColor = markerColor
	r, g, blue, a := markerColor.RGBA()
	key := markerKey{text: text, font: format.Font, r: r, g: g, b: blue, a: a}
	if l, ok := d.markers[key]; ok {
		return l
	}
	if gui.App == nil || gui.App.Typography() == nil {
		return nil
	}
	l, err := gui.App.Typography().NewTextLayout(text, format, measureExtent, measureExtent)
	if err != nil {
		d.markers[key] = nil
		d.report(err)
		return nil
	}
	d.markers[key] = l
	return l
}

func (d *Editor) resolvedStyle(part string) style.Style {
	name := d.StyleName()
	if name == "" {
		name = styleEditor
	}
	return gui.ResolveWidgetStyle(d, name, part, d.State())
}

// linkColor resolves the link foreground in the editor's style scope.
func (d *Editor) linkColor() color.Color {
	if c, ok := gui.ResolveWidgetStyle(d, StyleLink, style.PartDefault, style.Normal).ForegroundColor(); ok && c != nil {
		return c
	}
	return defaultLinkColor
}

// Snapshot reports bounded visible content with editing state, never a copy
// of the full model.
func (d *Editor) Snapshot() gui.WidgetInfo {
	info := d.WidgetBase.Snapshot()
	info.Role = gui.RoleTextView
	text := d.projectedText
	visible := d.visibleRange()
	visible.End = min(visible.End, visible.Start+4096)
	for visible.End > visible.Start && !d.textModel.IsRuneBoundary(visible.End) {
		visible.End--
	}
	state := &gui.TextEditingInfo{
		ReadOnly:     d.readOnly,
		Selection:    d.selection,
		Length:       d.textModel.Len(),
		VisibleRange: visible,
	}
	state.VisibleText = text[visible.Start:visible.End]
	if p := d.preedit; p != nil {
		caret := min(len(p.Text()), 4096)
		for caret > 0 && !utf8.RuneStart(p.Text()[caret]) {
			caret--
		}
		state.Preedit = &gui.TextPreeditInfo{
			Replacement: p.Replacement(),
			Text:        p.Text()[:caret],
			Caret:       p.Caret(),
			Length:      len(p.Text()),
		}
	}
	info.TextEditing = state
	search := d.SearchState()
	if search.Query.Text != "" {
		text := search.Query.Text
		if len(text) > 4096 {
			end := 4096
			for !utf8.RuneStart(text[end]) {
				end--
			}
			text = text[:end]
		}
		info.SetAttribute("markdoc.search", map[string]any{"query": text, "queryLength": len(search.Query.Text), "count": search.Count, "current": search.Current, "searching": search.Searching})
	}
	var objects []map[string]any
	var tasks []map[string]any
	selectedTables := d.selectedTables()
	var tables []map[string]any
	var cells []map[string]any
	var codeBlocks []map[string]any
	first, last := 0, len(d.blocks)
	if len(d.blocks) > layoutEagerBlocks {
		first, last = 0, 0
		if d.layoutReady {
			first, last = d.paintRange()
			if p := d.preedit; p != nil && first < last {
				start := p.ModelOffset(d.displayBlocks[first].Start, false)
				end := p.ModelOffset(d.displayBlocks[last-1].End, true)
				first, last = blockAt(d.blocks, start), blockAt(d.blocks, end)+1
			}
		}
	}
	for i := first; i < last; i++ {
		l := d.projection.Leaves[i]
		for _, in := range l.Node.Inlines {
			object := map[string]any{"node": l.Node.ID, "offset": in.Offset, "kind": in.Kind, "source": in.Source, "text": in.Text, "title": in.Title, "width": in.Width, "height": in.Height}
			if in.Kind == document.ImageInline {
				object["selected"] = d.imageSelected(l.Start + in.Offset)
			}
			if d.layoutReady && d.preedit == nil && i < len(d.caches) && d.measuredBlock(i) {
				for _, paint := range d.caches[i].objects {
					if paint.object.Offset == in.Offset {
						object["bounds"] = paint.rect.Translate(d.origins[i]).Translate(info.Bounds.Pos.Add(d.scrollOffset.Scale(-1)))
						object["failed"] = paint.failed
						object["pending"] = paint.image == nil && !paint.failed && !paint.deferred && d.imageLoader != nil
						if paint.rasterWidth > 0 {
							object["rasterWidth"], object["rasterHeight"] = paint.rasterWidth, paint.rasterHeight
						}
						if control := d.imageRetries[imageRetryKey{l.Node.ID, in.Offset}]; control != nil && control.button.Visible() {
							object["retryBounds"] = control.button.Snapshot().Bounds
						}
						break
					}
				}
			}
			objects = append(objects, object)
		}
	}
	seen := map[uint64]bool{}
	for i := first; i < last; i++ {
		b := d.blocks[i]
		if b.Kind == document.CodeBlock {
			block := map[string]any{"node": b.ID, "info": b.Info, "language": document.CodeLanguage(b.Info)}
			if d.layoutReady && d.preedit == nil && i < len(d.slots) && d.measuredBlock(i) {
				block["bounds"] = d.slots[i].Translate(info.Bounds.Pos.Add(d.scrollOffset.Scale(-1)))
			}
			codeBlocks = append(codeBlocks, block)
		}
		if b.Marker && b.Task != document.NotTask {
			task := map[string]any{"item": b.ItemID, "checked": b.Task == document.TaskChecked, "selected": d.selectedTask == b.ItemID}
			if d.layoutReady && d.preedit == nil && i < len(d.caches) && d.measuredBlock(i) {
				task["bounds"] = d.taskRect(i).Translate(info.Bounds.Pos.Add(d.scrollOffset.Scale(-1)))
			}
			tasks = append(tasks, task)
		}
		if b.TableID != 0 {
			cell := map[string]any{"node": b.ID, "table": b.TableID, "row": b.Row, "column": b.Column, "header": b.Header, "selected": selectedTables[b.TableID] || d.cellTextSelected(b)}
			if d.layoutReady && d.preedit == nil && i < len(d.slots) && d.measuredBlock(i) {
				cell["bounds"] = d.slots[i].Translate(info.Bounds.Pos.Add(d.scrollOffset.Scale(-1)))
			}
			cells = append(cells, cell)
		}
		if b.TableID != 0 && !seen[b.TableID] {
			seen[b.TableID] = true
			tables = append(tables, map[string]any{"id": b.TableID, "columns": b.Columns, "selected": selectedTables[b.TableID]})
		}
	}
	if info.Attributes == nil {
		info.Attributes = map[string]any{}
	}
	info.Attributes["markdoc.inlines"] = objects
	info.Attributes["markdoc.tasks"] = tasks
	info.Attributes["markdoc.tables"] = tables
	info.Attributes["markdoc.cells"] = cells
	info.Attributes["markdoc.codeBlocks"] = codeBlocks
	return info
}

// Visible semantic text follows the actual scroll ancestors, rather than
// reporting the document prefix while the user is reading another section.
func (d *Editor) visibleRange() textedit.Range {
	visible := d.visibleRect().Translate(d.scrollOffset)
	top, bottom := visible.Y, visible.Y+visible.Height
	if !d.layoutReady || top >= bottom {
		return textedit.Range{}
	}
	start, end := len(d.displayText()), 0
	first, last := 0, len(d.displayBlocks)
	if len(d.displayBlocks) > layoutEagerBlocks {
		first, last = d.paintRange()
	}
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if i >= len(d.caches) {
			break
		}
		c := &d.caches[i]
		if !d.measuredBlock(i) {
			continue
		}
		for line := 0; line < c.geom.LineCount(); line++ {
			m := c.geom.LineMetrics(line)
			y := d.origins[i].Y + m.Y
			if y+m.Height <= top || y >= bottom {
				continue
			}
			start = min(start, b.Start+m.Start)
			end = max(end, min(b.End, b.Start+m.Start+m.Length))
		}
	}
	if start > end {
		return textedit.Range{}
	}
	if p := d.preedit; p != nil {
		start = p.ModelOffset(start, false)
		end = p.ModelOffset(end, true)
	}
	return textedit.Range{Start: d.clampPosition(start), End: d.clampPosition(end)}
}

// --- caret blink -----------------------------------------------------------

func (d *Editor) interactive() bool {
	if d.Destroyed() || d.suspended || !d.Visible() || !gui.IsEnabled(d) || !d.Focused() || d.Root() == nil {
		return false
	}
	if w := d.Window(); w != nil {
		return w.Focused()
	}
	return true
}

func (d *Editor) syncBlink(restart bool) {
	if restart {
		d.caretVisible = true
		d.RequestPaint()
	}
	if !d.interactive() || d.preedit != nil || gui.App == nil {
		if d.blinkTimer != nil {
			d.blinkTimer.Stop()
		}
		return
	}
	if d.blinkTimer == nil {
		d.blinkTimer = gui.App.NewTimer()
		d.blinkTimer.ConnectTimeout(func() {
			if !d.interactive() || d.preedit != nil {
				d.syncBlink(true)
				return
			}
			d.caretVisible = !d.caretVisible
			d.RequestPaint()
		})
	}
	if restart || !d.blinkTimer.Active() {
		if d.blinkTimer.Start(caretInterval) != nil {
			d.caretVisible = true
		}
	}
}

// --- small helpers ---------------------------------------------------------

func (d *Editor) measureSize(s geometry.Size) geometry.Size {
	if s.Width <= 0 || s.Width >= layout.Inf {
		s.Width = measureExtent
		for _, b := range d.blocks {
			if b.TableID != 0 {
				s.Width = 640
				break
			}
		}
		if d.contentMaxWidth > 0 {
			s.Width = d.contentMaxWidth
		}
	}
	if s.Height <= 0 || s.Height >= layout.Inf {
		s.Height = measureExtent
	}
	return s
}

func (d *Editor) constrainSize(c layout.Constraint, s geometry.Size) geometry.Size {
	minSize, maxSize := d.MinSize(), d.MaxSize()
	self := layout.Constraint{
		Min: minSize,
		Max: geometry.Size{
			Width:  orInf(maxSize.Width),
			Height: orInf(maxSize.Height),
		},
	}
	return c.Clamp(self.Clamp(s))
}

// clipGlobalSpans splits model-coordinate spans at block boundaries so no
// span ever covers separator bytes.
func clampInt(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

func itoa(n int) string {
	if n < 0 {
		return "-"
	}
	var buf [20]byte
	i := len(buf)
	for {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	return string(buf[i:])
}

// applySpanLayout applies block-local spans through TextLayout range APIs;
// every styled range passes the full resolved base font so platform defaulting
// (Size 0 -> 12pt, Weight 0 -> Regular) cannot alter the base appearance.

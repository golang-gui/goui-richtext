package richtext

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
)

const (
	layoutWorkBudget  = 4 * time.Millisecond
	layoutCacheCount  = 512
	layoutCacheBytes  = 1 << 20
	layoutEagerBlocks = 128
)

// A table row is one vertical item even when its cells have different heights.
// Heights include container edges and the following gap, never fake text bytes.
type layoutRow struct {
	first, end  int
	top, height float32
}

func (d *Editor) prepareLayout(size geometry.Size) bool {
	if d.Destroyed() || d.suspended {
		return false
	}
	width := size.Width
	if width <= 0 || width >= layout.Inf {
		width = 640
		if d.contentMaxWidth > 0 {
			width = d.contentMaxWidth
		}
	}
	if d.layoutReady && d.layoutWidth == width {
		return true
	}
	d.displayBlocks = d.mapDisplayBlocks()
	d.syncCacheCount()
	if len(d.blockRows) != len(d.displayBlocks) || len(d.rows) == 0 {
		d.resetRows()
	}
	base := pointLineHeight(d.baseFormat().Font.Size)
	for i, b := range d.displayBlocks {
		if d.caches[i].height <= 0 {
			d.caches[i].height = d.estimateBlockHeight(b, base)
		}
	}
	d.layoutWidth = width
	d.computeOrigins(width)
	d.layoutReady, d.prepared = true, false
	return true
}

func (d *Editor) estimateBlockHeight(b docBlock, base float32) float32 {
	height := base
	switch b.Kind {
	case document.Heading:
		height *= headingSize(b.Level, 1)
	case document.CodeBlock, document.HTMLBlock:
		text := d.layoutNode(b.ID).Text
		lines := strings.Count(text, "\n") + 1
		if b.Kind == document.CodeBlock && strings.HasSuffix(text, "\n") {
			lines--
		}
		height *= float32(max(1, lines)) * docCodeFontScale
	case document.Rule:
		height = docRuleHeight
	}
	return d.blockHeight(b, height)
}

func (d *Editor) resetRows() {
	d.rows = nil
	d.blockRows = make([]int, len(d.displayBlocks))
	for i := 0; i < len(d.displayBlocks); {
		end := i + 1
		if b := d.displayBlocks[i]; b.Kind == document.TableCell {
			end = min(len(d.displayBlocks), i+b.Columns)
		}
		for j := i; j < end; j++ {
			d.blockRows[j] = len(d.rows)
		}
		d.rows = append(d.rows, layoutRow{first: i, end: end})
		i = end
	}
	d.heights.Reset(len(d.rows), 1)
}

func (d *Editor) blockWidth(b docBlock) float32 {
	return d.blockWidthAt(b, d.layoutWidth)
}

func (d *Editor) blockWidthAt(b docBlock, layoutWidth float32) float32 {
	width := layoutWidth - d.textOriginAt(b, layoutWidth).X - d.textRightPadAt(b, layoutWidth)
	if b.Kind == document.TableCell {
		width = d.cellWidth(b, layoutWidth) - 2*docCellPadH
	}
	return max(8, width)
}

func (d *Editor) measuredBlock(i int) bool {
	if i < 0 || i >= len(d.displayBlocks) {
		return false
	}
	b := d.displayBlocks[i]
	n := d.layoutNode(b.ID)
	return d.cacheValid(&d.caches[i], b, n.Text, n.Spans, d.blockWidth(b))
}

func (d *Editor) measureRow(row int) (changed, valid bool) {
	state, styleEpoch, imageEpoch := d.operationState(), d.styleEpoch, d.imageEpoch
	r := d.rows[row]
	for i := r.first; i < r.end; i++ {
		b, c := d.displayBlocks[i], &d.caches[i]
		if d.imageBlockVisible(b.ID) {
			for _, object := range c.objects {
				if object.deferred {
					d.releaseCache(c)
					break
				}
			}
		}
		if !d.measuredBlock(i) {
			n := d.layoutNode(b.ID)
			d.buildCache(c, b, n.Text, n.Spans, d.blockWidth(b))
			changed = true
			if d.Destroyed() || d.suspended || d.model != state.model || d.model.Revision() != state.revision || d.mountEpoch != state.mount || d.inputRevision != state.input || d.styleEpoch != styleEpoch || d.imageEpoch != imageEpoch {
				return changed, false
			}
		}
		if b.Kind == document.CodeBlock {
			if d.highlightCode(c) {
				d.scheduleLayoutWork()
			}
			if d.Destroyed() || d.suspended || d.model != state.model || d.model.Revision() != state.revision || d.mountEpoch != state.mount || d.inputRevision != state.input || d.styleEpoch != styleEpoch {
				return changed, false
			}
			h := d.blockHeight(b, codeDisplayHeight(c.text, &c.geom, c.textHeight, d.displayCaret().Offset == b.End))
			changed = changed || c.height != h
			c.height = h
		}
		d.cacheClock++
		c.used = d.cacheClock
		if d.cachedBlocks == nil {
			d.cachedBlocks = make(map[int]struct{})
		}
		d.cachedBlocks[i] = struct{}{}
	}
	return changed, true
}

// Explicit navigation and hit testing prepare their target row synchronously.
// Ordinary paints never require geometry for unrelated offscreen blocks.
func (d *Editor) prepareBlock(i int) bool {
	if i < 0 || i >= len(d.blockRows) || !d.layoutReady {
		return false
	}
	changed, valid := d.measureRow(d.blockRows[i])
	if valid && changed {
		d.computeOrigins(d.layoutWidth)
	}
	return valid
}

func (d *Editor) rowRange(top, bottom float32) (int, int) {
	if len(d.rows) == 0 {
		return 0, 0
	}
	first := d.heights.At(max(0, top-d.padding.Top))
	last := d.heights.At(max(0, bottom-d.padding.Top))
	return first, min(len(d.rows), last+1)
}

// Only an allocated viewport can update scroll anchors or issue reveal requests.
func (d *Editor) layoutVisible(size geometry.Size) {
	if !d.prepareLayout(size) {
		return
	}
	if d.prepared && d.preparedInput == d.inputRevision && d.preparedOffset == d.scrollOffset && d.preparedSize == size {
		return
	}
	d.prepared, d.preparedInput, d.preparedOffset, d.preparedSize = true, d.inputRevision, d.scrollOffset, size
	start := time.Now()
	height := size.Height
	if height <= 0 || height >= layout.Inf {
		height = 600
	}
	top := d.scrollOffset.Y
	oldExtent := d.contentExtent()
	if d.revealPending {
		d.bottomScrollPending = false
	}
	// ScrollView stores whole-DIP offsets. Do not pin the initial, unscrolled
	// viewport; only preserve an end position reached by the user.
	atBottom := d.bottomScrollPending || d.scrolling && top > 0 && size.Height > 0 && size.Height < layout.Inf &&
		top >= float32(math.Ceil(max(0, float64(oldExtent.Height)-float64(size.Height))))
	anchor := d.heights.At(max(0, top-d.padding.Top))
	anchorTop := d.rows[anchor].top
	changed := false
	caret := blockAt(d.displayBlocks, d.displayCaret().Offset)
	if d.revealPending && caret >= 0 {
		update, valid := d.measureRow(d.blockRows[caret])
		if !valid {
			return
		}
		changed = changed || update
	}
	first, last := d.rowRange(top, top+height)
	lo, hi := d.rowRange(top-height, top+2*height)
	if len(d.displayBlocks) <= layoutEagerBlocks {
		first, last, lo, hi = 0, len(d.rows), 0, len(d.rows)
	}
	pending := false
	// Visible rows take priority; overscan resumes only after those are ready.
	for _, span := range [][2]int{{first, last}, {lo, first}, {last, hi}} {
		for row := span[0]; row < span[1]; row++ {
			if len(d.displayBlocks) > layoutEagerBlocks && row != first && time.Since(start) >= layoutWorkBudget && gui.App != nil && d.Root() != nil {
				pending = true
				break
			}
			update, valid := d.measureRow(row)
			if !valid {
				return
			}
			changed = changed || update
		}
		if pending {
			break
		}
	}
	extentChanged := false
	if changed {
		d.computeOrigins(d.layoutWidth)
		extentChanged = d.contentExtent() != oldExtent
		if extentChanged {
			// A completed batch may have no timer continuation. Publish its new
			// extent even then, so the parent refreshes scrollbar ranges.
			d.RequestLayout()
		}
	}
	d.layoutIncomplete = pending
	d.trimLayouts(lo, hi, caret)
	if pending {
		d.scheduleLayoutWork()
	}
	if d.bottomScrollPending && !pending && top == d.bottomScrollY {
		d.bottomScrollPending = false
	}
	// Publish cache/work state before invoking a potentially reentrant host.
	// Explicit caret reveal wins over both the bottom and ordinary read anchor.
	if changed && !d.revealPending && d.resizeAnchor == nil && d.scrolling {
		limit := max(0, float64(d.contentExtent().Height)-float64(size.Height))
		delta := d.rows[anchor].top - anchorTop
		offset := min(float32(math.Ceil(limit)), max(0, float32(math.Round(float64(top+delta)))))
		if atBottom {
			offset = float32(math.Ceil(limit))
		}
		if offset != top || extentChanged {
			if atBottom {
				d.bottomScrollPending, d.bottomScrollY = true, offset
			}
			// Reasserting the same viewport also lets the host publish the new
			// extent before another pointer event uses its scrollbar range.
			d.revealSignal.Emit(geometry.Rect(d.scrollOffset.X, offset, size.Width, size.Height))
		} else if !pending {
			d.bottomScrollPending = false
		}
	}
}

func revealPosition(offset, viewport, start, length, extent float32) float32 {
	if start < offset {
		offset = float32(math.Floor(float64(start)))
	} else if start+length > offset+viewport {
		offset = float32(math.Ceil(float64(min(start, start+length-viewport))))
	}
	return min(float32(math.Ceil(float64(max(0, extent-viewport)))), max(0, float32(math.Round(float64(offset)))))
}

func (d *Editor) scheduleLayoutWork() {
	if gui.App == nil || d.Root() == nil || d.Destroyed() || d.suspended {
		return
	}
	if d.layoutTimer == nil {
		d.layoutTimer = gui.App.NewTimer()
		d.layoutTimer.ConnectTimeout(func() {
			if d.Destroyed() || d.suspended || d.Root() == nil {
				return
			}
			d.prepared = false
			d.RequestLayout()
			d.RequestPaint()
		})
	}
	if !d.layoutTimer.Active() {
		_ = d.layoutTimer.StartOnce(time.Millisecond)
	}
}

func (d *Editor) cancelLayoutWork() {
	if d.layoutTimer != nil {
		d.layoutTimer.Stop()
	}
}

func (d *Editor) releaseCache(c *blockCache) {
	if c.layout != nil {
		c.layout.Destroy()
		c.layout = nil
	}
	d.releaseObjects(c)
	height, used := c.height, c.used
	*c = blockCache{height: height, used: used}
}

func (d *Editor) trimLayouts(lo, hi, caret int) {
	bytes := 0
	var candidates []int
	for i := range d.cachedBlocks {
		if i >= len(d.blockRows) {
			d.releaseCache(&d.caches[i])
			delete(d.cachedBlocks, i)
			continue
		}
		bytes += len(d.caches[i].text)
		row := d.blockRows[i]
		if (row < lo || row >= hi) && i != caret {
			candidates = append(candidates, i)
		}
	}
	if len(d.cachedBlocks) <= layoutCacheCount && bytes <= layoutCacheBytes {
		return
	}
	sort.Slice(candidates, func(i, j int) bool { return d.caches[candidates[i]].used < d.caches[candidates[j]].used })
	for _, i := range candidates {
		if len(d.cachedBlocks) <= layoutCacheCount && bytes <= layoutCacheBytes {
			break
		}
		bytes -= len(d.caches[i].text)
		d.releaseCache(&d.caches[i])
		delete(d.cachedBlocks, i)
	}
}

// Stable identities preserve layouts when preceding text shifts byte offsets.
func (d *Editor) reconcileCaches(blocks []docBlock) {
	same := len(blocks) == len(d.blocks) && len(d.caches) == len(blocks)
	if same {
		for i := range blocks {
			if blocks[i].ID != d.blocks[i].ID || blocks[i].RowID != d.blocks[i].RowID || blocks[i].Columns != d.blocks[i].Columns {
				same = false
				break
			}
		}
	}
	if same {
		return
	}
	old := make(map[uint64]int, len(d.blocks))
	for i, b := range d.blocks {
		if i < len(d.caches) {
			old[b.ID] = i
		}
	}
	next := make([]blockCache, len(blocks))
	for i, b := range blocks {
		if at, ok := old[b.ID]; ok {
			next[i] = d.caches[at]
			delete(old, b.ID)
		}
	}
	for _, i := range old {
		d.releaseCache(&d.caches[i])
	}
	d.caches = next
	d.rows = nil
	d.cachedBlocks = make(map[int]struct{})
	for i := range next {
		if next[i].built {
			d.cachedBlocks[i] = struct{}{}
		}
	}
}

func (d *Editor) paintRange() (int, int) {
	first, last := d.rowRange(d.scrollOffset.Y, d.scrollOffset.Y+d.Rect().Height)
	if first == last {
		return 0, 0
	}
	return d.rows[first].first, d.rows[last-1].end
}

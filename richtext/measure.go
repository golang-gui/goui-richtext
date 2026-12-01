package richtext

import (
	"unsafe"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
)

const (
	candidateWidths  = 4
	candidateEntries = 2048
	candidateBytes   = 1 << 20
)

// A candidate retains only block inputs and scalar metrics. Native layouts,
// objects, and geometry belong exclusively to the allocated viewport.
type candidateLayout struct {
	width  float32
	used   uint64
	blocks map[uint64]candidateBlock
}

type candidateBlock struct {
	key                      blockCache
	metric                   layoutMetric
	passiveHeight, endHeight float32
	imageEpoch, used         uint64
	hasImage                 bool
	bytes                    int
}

// Count copied metadata and referenced strings as well as text. This is a
// conservative cache budget, not a measurement of native or process memory.
func candidateCost(entry *candidateBlock) int {
	key := &entry.key
	bytes := int(unsafe.Sizeof(*entry)) + len(key.text) + len(key.meta.Info) + len(key.meta.TablePart) +
		len(key.spans)*int(unsafe.Sizeof(document.Span{})) + len(key.inlines)*int(unsafe.Sizeof(document.Inline{})) + len(key.hardBreaks)*int(unsafe.Sizeof(int(0)))
	for _, span := range key.spans {
		bytes += len(span.Link) + len(span.LinkTitle) + len(span.RawHTMLOpen) + len(span.RawHTMLClose)
	}
	for _, in := range key.inlines {
		bytes += len(in.Source) + len(in.Text) + len(in.Title)
	}
	return bytes
}

func (d *Editor) candidateForWidth(width float32) *candidateLayout {
	d.measureClock++
	for i := range d.measureCache {
		if d.measureCache[i].width == width {
			d.measureCache[i].used = d.measureClock
			return &d.measureCache[i]
		}
	}
	if len(d.measureCache) < candidateWidths {
		d.measureCache = append(d.measureCache, candidateLayout{})
	} else {
		oldest := 0
		for i := 1; i < len(d.measureCache); i++ {
			if d.measureCache[i].used < d.measureCache[oldest].used {
				oldest = i
			}
		}
		for _, entry := range d.measureCache[oldest].blocks {
			d.measureEntries--
			d.measureBytes -= entry.bytes
		}
		d.measureCache[oldest] = d.measureCache[len(d.measureCache)-1]
		d.measureCache = d.measureCache[:len(d.measureCache)-1]
		d.measureCache = append(d.measureCache, candidateLayout{})
	}
	slot := &d.measureCache[len(d.measureCache)-1]
	*slot = candidateLayout{width: width, used: d.measureClock, blocks: make(map[uint64]candidateBlock)}
	return slot
}

func (d *Editor) keepCandidate(slot *candidateLayout, id uint64, entry candidateBlock) {
	if old, ok := slot.blocks[id]; ok {
		delete(slot.blocks, id)
		d.measureEntries--
		d.measureBytes -= old.bytes
	}
	bytes := candidateCost(&entry)
	if bytes > candidateBytes {
		return
	}
	for d.measureEntries >= candidateEntries || d.measureBytes+bytes > candidateBytes {
		var oldestSlot *candidateLayout
		var oldestID uint64
		var oldestUse uint64
		for i := range d.measureCache {
			for key, old := range d.measureCache[i].blocks {
				if oldestSlot == nil || old.used < oldestUse {
					oldestSlot, oldestID, oldestUse = &d.measureCache[i], key, old.used
				}
			}
		}
		if oldestSlot == nil {
			break
		}
		old := oldestSlot.blocks[oldestID]
		delete(oldestSlot.blocks, oldestID)
		d.measureEntries--
		d.measureBytes -= old.bytes
	}
	d.measureClock++
	entry.used = d.measureClock
	entry.bytes = bytes
	slot.blocks[id] = entry
	d.measureEntries++
	d.measureBytes += bytes
}

// Placeholder labels depend on the UI language even when image pixels have
// not changed. Do not keep their old measurements after a language switch.
func (d *Editor) invalidateCandidateImages() bool {
	changed := false
	for i := range d.measureCache {
		for id, entry := range d.measureCache[i].blocks {
			if entry.hasImage {
				delete(d.measureCache[i].blocks, id)
				d.measureEntries--
				d.measureBytes -= entry.bytes
				changed = true
			}
		}
	}
	return changed
}

func (d *Editor) metricForBlock(c *blockCache, b docBlock) layoutMetric {
	m := metricOf(c)
	if b.Kind == document.CodeBlock {
		m.height = d.blockHeight(b, codeDisplayHeight(c.text, &c.geom, c.textHeight, d.displayCaret().Offset == b.End))
	}
	return m
}

func (d *Editor) newCandidateBlock(b docBlock, width float32) (entry candidateBlock, cacheable bool) {
	var temporary blockCache
	defer d.releaseCache(&temporary)
	node := d.layoutNode(b.ID)
	complete := d.buildBlockCache(&temporary, b, node.Text, node.Spans, width, true)
	entry.key = temporary
	entry.key.layout = nil
	entry.key.objects = nil
	entry.key.geom = textedit.Geometry{}
	entry.key.syntax = nil
	entry.metric = metricOf(&temporary)
	entry.passiveHeight, entry.endHeight = temporary.height, temporary.height
	if b.Kind == document.CodeBlock {
		entry.passiveHeight = d.blockHeight(b, codeDisplayHeight(temporary.text, &temporary.geom, temporary.textHeight, false))
		entry.endHeight = d.blockHeight(b, codeDisplayHeight(temporary.text, &temporary.geom, temporary.textHeight, true))
	}
	entry.imageEpoch = d.imageEpoch
	cacheable = complete && (temporary.layout != nil || b.Kind == document.Rule)
	for _, in := range temporary.inlines {
		entry.hasImage = entry.hasImage || in.Kind == document.ImageInline
	}
	for _, object := range temporary.objects {
		if object.deferred {
			cacheable = false // the real viewport can start this load later
		}
	}
	return entry, cacheable
}

// measureCandidate computes the requested natural size without modifying the
// allocated viewport or issuing layout, reveal, image, or timer requests.
func (d *Editor) measureCandidate(size geometry.Size) (layout.Measurement, bool) {
	if d.Destroyed() || d.suspended {
		return layout.Measurement{}, false
	}
	state := d.operationState()
	style, images, epoch := d.styleEpoch, d.imageEpoch, d.layoutEpoch
	valid := func() bool {
		return !d.Destroyed() && !d.suspended && d.model == state.model && d.model.Revision() == state.revision &&
			d.mountEpoch == state.mount && d.inputRevision == state.input && d.styleEpoch == style && d.imageEpoch == images && d.layoutEpoch == epoch
	}
	blocks := d.mapDisplayBlocks()
	large := len(blocks) > layoutEagerBlocks
	if large && d.layoutReady && d.scrolling {
		// A large viewport already owns a bounded, progressively refined extent.
		// Parent layouts can query it repeatedly per frame; copying and walking
		// every leaf for each candidate turns an ordinary keystroke into whole-
		// document work. Its previous heights remain estimates at another width.
		extent := geometry.Size{Width: d.docWidth, Height: d.docHeight}
		if extent.Height <= 0 {
			extent.Height = pointLineHeight(d.baseFormat().Font.Size)
		}
		result := layout.Measured(extent)
		if len(d.caches) > 0 && len(d.origins) > 0 && len(d.displayBlocks) > 0 && len(blocks) > 0 && d.displayBlocks[0].ID == blocks[0].ID {
			b, c := blocks[0], &d.caches[0]
			node := d.layoutNode(b.ID)
			if c.layout != nil && c.hasBaseline && d.cacheValid(c, b, node.Text, node.Spans, d.blockWidthAt(b, size.Width)) {
				result.Baseline, result.HasBaseline = d.origins[0].Y+c.baseline, true
			}
		}
		return result, valid()
	}
	metrics := make([]layoutMetric, len(blocks))
	var slot *candidateLayout
	if !large {
		slot = d.candidateForWidth(size.Width)
	}
	base := pointLineHeight(d.baseFormat().Font.Size)
	for i, b := range blocks {
		node := d.layoutNode(b.ID)
		width := d.blockWidthAt(b, size.Width)
		if i < len(d.caches) && i < len(d.displayBlocks) && d.displayBlocks[i].ID == b.ID {
			c := &d.caches[i]
			if d.layoutReady && d.cacheValid(c, b, node.Text, node.Spans, width) &&
				(c.layout != nil || b.Kind == document.Rule || gui.App == nil || gui.App.Typography() == nil) {
				metrics[i] = d.metricForBlock(c, b)
				continue
			}
			if large && c.height > 0 {
				metrics[i] = metricOf(c)
				metrics[i].hasBaseline = false // old-width baselines are not measurements
				continue
			}
		}
		if large {
			metrics[i].height = d.estimateBlockHeight(b, base)
			continue
		}
		// Native failures may synchronously call a host error handler. Reacquire
		// the slot after such a callback, which may itself measure another width.
		slot = d.candidateForWidth(size.Width)
		entry, found := slot.blocks[b.ID]
		if found && (!entry.hasImage || entry.imageEpoch == d.imageEpoch) && d.cacheValid(&entry.key, b, node.Text, node.Spans, width) {
			d.measureClock++
			entry.used = d.measureClock
			slot.blocks[b.ID] = entry
		} else {
			if found {
				delete(slot.blocks, b.ID)
				d.measureEntries--
				d.measureBytes -= entry.bytes
			}
			var cacheable bool
			entry, cacheable = d.newCandidateBlock(b, width)
			if !valid() {
				return layout.Measurement{}, false
			}
			if cacheable {
				slot = d.candidateForWidth(size.Width)
				d.keepCandidate(slot, b.ID, entry)
			}
		}
		metrics[i] = entry.metric
		if b.Kind == document.CodeBlock {
			metrics[i].height = entry.passiveHeight
			if d.displayCaret().Offset == b.End {
				metrics[i].height = entry.endHeight
			}
		}
	}
	if !valid() {
		return layout.Measurement{}, false
	}
	extent, firstY := d.computeGeometry(size.Width, blocks, func(i int) layoutMetric { return metrics[i] }, false)
	if extent.Height <= 0 {
		extent.Height = base
	}
	result := layout.Measured(extent)
	if len(metrics) > 0 && metrics[0].hasBaseline {
		result.Baseline, result.HasBaseline = firstY+metrics[0].baseline, true
	}
	return result, true
}

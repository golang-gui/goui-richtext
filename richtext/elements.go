package richtext

import (
	"image"
	"strings"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
)

// ImageLoader is called on the editor's GUI thread. Hosts resolve paths or
// cached remote content; returned images are treated as immutable. A nil loader
// renders alternative text and leaves the original image target intact. Returning
// nil, nil means pending; call InvalidateImage on the GUI thread when ready.
type ImageLoader func(source string) (image.Image, error)
type loadedImage struct {
	image image.Image
	err   error
	used  uint64
}
type inlinePaint struct {
	object                    document.Inline
	label                     typography.TextLayout
	image                     image.Image
	painted                   graphics.Image
	rect                      geometry.Rectangle
	width, height, baseline   float32
	failed, deferred          bool
	rasterWidth, rasterHeight int
}

func (d *Editor) SetImageLoader(loader ImageLoader) { d.imageLoader = loader; d.ReloadImages() }

// InvalidateImage refreshes one host resource on the GUI thread. Unrelated
// layouts and images, selection, document revision and undo history survive.
func (d *Editor) InvalidateImage(source string) {
	if d.Destroyed() {
		return
	}
	d.imageEpoch++
	delete(d.images, source)
	for key := range d.imageRasters {
		if key.source == source {
			d.releaseImageRaster(key)
		}
	}
	for i := range d.cachedBlocks {
		if i >= len(d.caches) {
			delete(d.cachedBlocks, i)
			continue
		}
		for _, in := range d.caches[i].inlines {
			if in.Kind == document.ImageInline && in.Source == source {
				d.releaseCache(&d.caches[i])
				delete(d.cachedBlocks, i)
				break
			}
		}
	}
	d.invalidate()
}

// ReloadImages discards successes and failures after a host resource change.
func (d *Editor) ReloadImages() {
	d.imageEpoch++
	d.images = nil
	d.imageDimensions = nil
	d.imageVisibleSources = nil
	d.clearImageRetries()
	d.releaseAllLayouts()
	d.invalidate()
}
func (d *Editor) inlineObjects(id uint64) []document.Inline { return d.layoutNode(id).Inlines }
func (d *Editor) layoutNode(id uint64) document.Node {
	p := d.projection
	index := d.nodeIndex
	if d.composition != nil {
		p = d.composition.Projection
		index = d.composition.Index
	}
	if i, ok := index[id]; ok && i < len(p.Leaves) {
		return p.Leaves[i].Node
	}
	return document.Node{}
}

// Soft newlines occupy a space in prose. Both encodings use one byte, so
// cluster positions still address the original text and composition projection.
func layoutText(kind document.Kind, text string, hard []int) string {
	if kind == document.CodeBlock || kind == document.HTMLBlock || !strings.ContainsRune(text, '\n') {
		return text
	}
	bytes := []byte(text)
	at := 0
	for i, c := range bytes {
		if c != '\n' {
			continue
		}
		for at < len(hard) && hard[at] < i {
			at++
		}
		if at >= len(hard) || hard[at] != i {
			bytes[i] = ' '
		}
	}
	return string(bytes)
}

func (d *Editor) releaseObjects(c *blockCache) {
	objects := c.objects
	c.objects = nil
	for _, obj := range objects {
		if obj.label != nil {
			obj.label.Destroy()
		}
		if obj.painted != nil {
			obj.painted.Destroy()
		}
	}
}
func (d *Editor) prepareObjects(c *blockCache, l typography.TextLayout, width float32, format typography.TextFormat, candidate bool) bool {
	revision, epoch := d.inputRevision, d.mountEpoch
	imageEpoch, styleEpoch := d.imageEpoch, d.styleEpoch
	for _, in := range c.inlines {
		obj := inlinePaint{object: in}
		if in.Kind == document.LinkInline {
			obj.width = 1
			obj.height = pointLineHeight(format.Font.Size)
			obj.baseline = obj.height * .8
			c.objects = append(c.objects, obj)
			l.SetPlaceholder(in.Offset, &typography.PlaceholderMetrics{Width: obj.width, Height: obj.height, Baseline: obj.baseline})
			continue
		}
		loadFailed := false
		if in.Kind == document.ImageInline && d.imageLoader != nil {
			if d.images == nil && !candidate {
				d.images = map[string]loadedImage{}
			}
			loaded, ok := d.images[in.Source]
			if !ok && !candidate && d.imageBlockVisible(c.meta.ID) {
				img, err := d.imageLoader(in.Source)
				if d.Destroyed() || revision != d.inputRevision || epoch != d.mountEpoch || imageEpoch != d.imageEpoch || styleEpoch != d.styleEpoch || c.layout == nil {
					return false
				}
				loaded = loadedImage{image: img, err: err}
				d.images[in.Source] = loaded
			} else if !ok {
				obj.deferred = true
			}
			if !obj.deferred && !candidate {
				d.imageClock++
				loaded.used = d.imageClock
				d.images[in.Source] = loaded
			}
			obj.image = loaded.image
			loadFailed = loaded.err != nil
			if obj.image != nil && obj.image.Bounds().Empty() {
				loadFailed = true
			}
			if loadFailed {
				obj.image = nil
			}
			obj.failed = loadFailed
		}
		if obj.image != nil && !obj.image.Bounds().Empty() {
			size := obj.image.Bounds()
			if !candidate {
				if d.imageDimensions == nil {
					d.imageDimensions = make(map[string]geometry.Size)
				}
				d.imageDimensions[in.Source] = geometry.Size{Width: float32(size.Dx()), Height: float32(size.Dy())}
			}
			obj.width, obj.height = imageSize(in, size.Dx(), size.Dy(), width)
			obj.baseline = obj.height
		} else {
			label := in.Text
			if in.Kind == document.ImageInline {
				prefix := imagePlaceholderLabel()
				if loadFailed {
					prefix = imageFailedLabel()
				} else if d.imageLoader != nil && !obj.deferred {
					prefix = imageLoadingLabel()
				}
				label = prefix + label
				if strings.TrimSpace(in.Text) == "" {
					label = prefix + in.Source
				}
			} else {
				label = strings.Join(strings.Fields(label), " ")
			}
			if len(label) > 512 {
				end := 512
				for end > 0 && !utf8.RuneStart(label[end]) {
					end--
				}
				label = label[:end] + "…"
			}
			font := format
			font.WrapMode = typography.WrapWordChar
			font.Font.Family = codeFontFamily()
			font.Font.Size = max(9, font.Font.Size*.85)
			labelLayout, err := gui.App.Typography().NewTextLayout(label, font, max(8, min(width-12, 360)), measureExtent)
			if err != nil {
				d.report(err)
				return false
			}
			obj.label = labelLayout
			w, h := labelLayout.MeasureSize()
			obj.width, obj.height = w+12, h+8
			if obj.failed {
				obj.height += imageRetryHeight
			} else if size, ok := d.imageDimensions[in.Source]; ok {
				// Cached pixels can be reclaimed offscreen while lightweight
				// dimensions keep document height and scroll anchors stable.
				obj.width, obj.height = imageSize(in, int(size.Width), int(size.Height), width)
			}
			obj.baseline = obj.height - 3
			if !obj.failed && d.imageDimensions[in.Source].Width > 0 {
				obj.baseline = obj.height
			}
		}
		c.objects = append(c.objects, obj)
		l.SetPlaceholder(in.Offset, &typography.PlaceholderMetrics{Width: obj.width, Height: obj.height, Baseline: obj.baseline})
	}
	return true
}

func imageSize(in document.Inline, naturalWidth, naturalHeight int, available float32) (float32, float32) {
	w, h := float32(naturalWidth), float32(naturalHeight)
	if in.Width > 0 {
		w = float32(in.Width)
		h = w * float32(naturalHeight) / float32(naturalWidth)
	}
	if in.Height > 0 {
		h = float32(in.Height)
		if in.Width == 0 {
			w = h * float32(naturalWidth) / float32(naturalHeight)
		}
	}
	if w > max(1, available) {
		h *= max(1, available) / w
		w = max(1, available)
	}
	return w, h
}
func (d *Editor) paintObjects(p gui.Painter, index int) bool {
	c := &d.caches[index]
	for i := range c.objects {
		obj := &c.objects[i]
		if obj.object.Kind == document.LinkInline {
			continue
		}
		rect := obj.rect.Translate(d.origins[index])
		if obj.image != nil {
			if source, ok := obj.image.(ScalableImage); ok {
				if !d.paintScalableImage(p, rect, obj, source) {
					return false
				}
				if d.preedit == nil {
					d.paintImageSelection(p, rect, d.displayBlocks[index].Start+obj.object.Offset)
				}
				continue
			}
			if obj.painted == nil {
				native, err := p.NewImage(obj.image)
				if err != nil {
					d.report(err)
					return !d.Destroyed()
				}
				obj.painted = native
			}
			p.DrawImage(rect, obj.painted)
		} else {
			d.paintFrame(p, rect, StyleCodeBlock)
			if obj.label != nil {
				p.Save()
				p.SetClipRect(rect.Translate(d.scrollOffset.Scale(-1)))
				p.DrawTextLayout(geometry.Point{X: rect.X + 6, Y: rect.Y + 4}, obj.label)
				p.Restore()
			}
		}
		if obj.object.Kind == document.ImageInline && d.preedit == nil {
			d.paintImageSelection(p, rect, d.displayBlocks[index].Start+obj.object.Offset)
		}
	}
	return !d.Destroyed()
}
func (d *Editor) cellWidth(b docBlock, width float32) float32 {
	return max(24, (width-(d.textOriginAt(b, width).X-docCellPadH)-d.textRightPadAt(b, width))/float32(max(1, b.Columns)))
}
func (d *Editor) blockAtPoint(point geometry.Point) int {
	i := d.blockAtY(point.Y)
	if i < 0 || d.displayBlocks[i].Kind != document.TableCell {
		return i
	}
	first := i - d.displayBlocks[i].Column
	last := first + d.displayBlocks[i].Columns
	for j := first; j < last; j++ {
		slot := d.slots[j]
		if point.X < slot.X+slot.Width {
			return j
		}
	}
	return last - 1
}
func (d *Editor) taskRect(index int) geometry.Rectangle {
	const size = 14
	c := &d.caches[index]
	if c.geom.LineCount() == 0 {
		return geometry.Rectangle{}
	}
	origin := d.origins[index]
	return geometry.Rect(origin.X-22, origin.Y+c.markerCenterY-size/2, size, size)
}
func (d *Editor) paintTask(p gui.Painter, index int, b docBlock, brush graphics.Brush) {
	rect := d.taskRect(index)
	if d.selectedTask == b.ItemID {
		if c, ok := d.resolvedStyle("selection").BackgroundColor(); ok && c != nil {
			p.FillRoundRect(rect.Inset(-3), 3, graphics.ColorOf(c))
		}
		if c, ok := d.resolvedStyle("caret").ForegroundColor(); ok && c != nil {
			p.DrawRoundRect(rect.Inset(-2), 2, 1, graphics.ColorOf(c))
		}
	}
	part := style.PartDefault
	if b.Task == document.TaskChecked {
		part = "checked"
	}
	s := gui.ResolveWidgetStyle(d, StyleTask, part, style.Normal)
	gui.PaintStyledBox(p, rect, s)
	if b.Task == document.TaskChecked {
		if c, ok := s.ForegroundColor(); ok && c != nil {
			brush = graphics.ColorOf(c)
		}
		p.DrawLine(geometry.Point{X: rect.X + 3, Y: rect.Y + 7}, geometry.Point{X: rect.X + 6, Y: rect.Y + 10}, 1.7, brush)
		p.DrawLine(geometry.Point{X: rect.X + 6, Y: rect.Y + 10}, geometry.Point{X: rect.X + 11, Y: rect.Y + 4}, 1.7, brush)
	}
}
func (d *Editor) taskAt(point geometry.Point) (docBlock, bool) {
	point = point.Add(d.scrollOffset)
	if d.readOnly || !gui.IsEnabled(d) {
		return docBlock{}, false
	}
	d.ensureLayout(d.Rect().Size)
	for i, b := range d.displayBlocks {
		r := d.taskRect(i)
		if b.Marker && b.Task != document.NotTask && point.X >= r.X && point.Y >= r.Y && point.X < r.X+r.Width && point.Y < r.Y+r.Height {
			return b, true
		}
	}
	return docBlock{}, false
}

func (d *Editor) InlineAt(pos document.Position) (document.Inline, bool) {
	return d.model.InlineAt(pos)
}
func (d *Editor) UpdateInline(node uint64, offset int, in document.Inline) error {
	return d.edit(func() error { return d.model.UpdateInline(node, offset, in) })
}

// Native metrics can describe the occupied rectangle relative to its own
// origin (Pango/DirectWrite) or the layout origin (CoreText). Place that same
// rectangle within the available width without changing per-line alignment.
func alignedTextOffset(lines []typography.TextLine, width float32, align typography.TextAlignment) float32 {
	if len(lines) == 0 || align != typography.TextAlignCenter && align != typography.TextAlignEnd {
		return 0
	}
	left, right := lines[0].X, lines[0].X+lines[0].Width
	for _, line := range lines[1:] {
		left = min(left, line.X)
		right = max(right, line.X+line.Width)
	}
	free := max(0, width-(right-left))
	if align == typography.TextAlignCenter {
		free /= 2
	}
	return free - left
}

// taskMarkerAt reserves the leading marker margin for structural selection.
// Shift-click also selects the box itself; ordinary box clicks toggle completion.
func (d *Editor) taskMarkerAt(point geometry.Point, includeBox bool) (docBlock, bool) {
	if d.readOnly || !gui.IsEnabled(d) {
		return docBlock{}, false
	}
	d.ensureLayout(d.Rect().Size)
	if d.Destroyed() || !d.layoutReady {
		return docBlock{}, false
	}
	point = point.Add(d.scrollOffset)
	for i, b := range d.displayBlocks {
		if !b.Marker || b.Task == document.NotTask || !d.measuredBlock(i) {
			continue
		}
		r := d.taskRect(i)
		right := r.X
		if includeBox {
			right += r.Width
		}
		if point.X >= r.X-8 && point.X < right && point.Y >= r.Y-3 && point.Y < r.Y+r.Height+3 {
			return b, true
		}
	}
	return docBlock{}, false
}

func (d *Editor) clearTaskSelection() {
	if d.selectedTask != 0 {
		d.selectedTask = 0
		d.invalidateInput()
		d.RequestPaint()
	}
}

func (d *Editor) selectTask(b docBlock) {
	state := d.operationState()
	d.moveTo(textedit.Position{Offset: b.Start}, false)
	if d.Destroyed() || d.readOnly || state.model != d.model || state.revision != d.model.Revision() || state.mount != d.mountEpoch || d.selection != (textedit.Selection{Anchor: b.Start, Caret: b.Start}) {
		return
	}
	d.selectedTask = b.ItemID
	d.invalidateInput()
	d.RequestPaint()
	d.notifyStateChanged()
}

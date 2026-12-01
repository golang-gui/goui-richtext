package richtext

import (
	"fmt"
	"maps"
	"sort"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/mlang"
)

const imageRetryHeight float32 = 28

type imageRetryKey struct {
	node   uint64
	offset int
}

type imageRetryControl struct {
	button *gui.Button
	label  *gui.Label
	click  signal.Handle
	target ImageTarget
	model  *document.Editor
	mount  uint64
}

func (d *Editor) mountImageRetries() {
	if d.imageLanguage == nil {
		d.imageLanguage = mlang.ConnectChanged(func() {
			if !d.Destroyed() && !d.suspended {
				changed := d.invalidateCandidateImages()
				for i := range d.caches {
					for _, object := range d.caches[i].objects {
						if object.object.Kind == document.ImageInline && object.label != nil {
							d.releaseCache(&d.caches[i])
							changed = true
							break
						}
					}
				}
				if changed {
					d.invalidate()
				}
			}
		})
	}
}

// ImageSourceVisible reads current viewport/overscan demand without running a
// layout or calling ImageLoader. Hosts can protect these resources from eviction.
func (d *Editor) ImageSourceVisible(source string) bool {
	if d.Destroyed() || d.suspended {
		return false
	}
	if !d.layoutReady {
		return d.imageVisibleSources[source]
	}
	lo, hi := d.imageRowRange()
	for row := lo; row < hi; row++ {
		for i := d.rows[row].first; i < d.rows[row].end; i++ {
			for _, in := range d.inlineObjects(d.displayBlocks[i].ID) {
				if in.Kind == document.ImageInline && in.Source == source {
					return true
				}
			}
		}
	}
	return false
}

// ConnectImageViewportChanged observes resource demand, without notifying on
// every paint. Hosts should defer cache invalidation out of the layout callback.
func (d *Editor) ConnectImageViewportChanged(fn func()) signal.Handle {
	return d.imageViewportSignal.Connect(fn)
}

func (d *Editor) notifyImageViewport() {
	if !d.layoutReady || d.Destroyed() || d.suspended {
		return
	}
	sources := make(map[string]bool)
	lo, hi := d.imageRowRange()
	for row := lo; row < hi; row++ {
		for i := d.rows[row].first; i < d.rows[row].end; i++ {
			for _, in := range d.inlineObjects(d.displayBlocks[i].ID) {
				if in.Kind == document.ImageInline {
					sources[in.Source] = true
				}
			}
		}
	}
	if d.imageVisibleSources != nil && maps.Equal(sources, d.imageVisibleSources) && d.imageViewOffset == d.scrollOffset {
		return
	}
	d.imageVisibleSources, d.imageViewOffset = sources, d.scrollOffset
	d.imageViewportSignal.Emit()
}

// Local/data images use the same automatic offscreen reclamation. Visible
// resources remain pinned; lightweight dimensions survive pixel reclamation.
func (d *Editor) trimImageCache() {
	bytes := d.imageCachePixelBytes()
	if len(d.images) <= imageCacheEntries && bytes <= imageCacheBytes {
		return
	}
	var sources []string
	for source := range d.images {
		if !d.ImageSourceVisible(source) {
			sources = append(sources, source)
		}
	}
	sort.Slice(sources, func(i, j int) bool { return d.images[sources[i]].used < d.images[sources[j]].used })
	for _, source := range sources {
		if len(d.images) <= imageCacheEntries && bytes <= imageCacheBytes {
			break
		}
		d.InvalidateImage(source)
		bytes = d.imageCachePixelBytes()
	}
	if len(d.imageDimensions) > 1024 {
		retained := make(map[string]geometry.Size)
		for _, leaf := range d.projection.Leaves {
			for _, in := range leaf.Node.Inlines {
				if size, ok := d.imageDimensions[in.Source]; ok && in.Kind == document.ImageInline {
					retained[in.Source] = size
				}
			}
		}
		d.imageDimensions = retained
	}
}

func (d *Editor) imageRowRange() (int, int) {
	height := d.Rect().Height
	if height <= 0 || height >= layout.Inf {
		height = 600
	}
	return d.rowRange(d.scrollOffset.Y-height, d.scrollOffset.Y+2*height)
}

func (d *Editor) imageBlockVisible(id uint64) bool {
	i, ok := d.nodeIndex[id]
	if !ok || !d.layoutReady || i >= len(d.blockRows) {
		return true
	}
	lo, hi := d.imageRowRange()
	return d.blockRows[i] >= lo && d.blockRows[i] < hi
}

func (d *Editor) clearImageRetries() {
	controls := d.imageRetries
	d.imageRetries = nil
	for _, c := range controls {
		c.click.Disconnect()
		d.WidgetBase.RemoveChild(c.button)
	}
}

func (d *Editor) arrangeImageRetries() {
	if !d.layoutReady || d.Destroyed() || d.suspended {
		return
	}
	if d.imageRetries == nil {
		d.imageRetries = make(map[imageRetryKey]*imageRetryControl)
	}
	wanted := make(map[imageRetryKey]bool)
	first, last := d.paintRange()
	for i := first; i < last; i++ {
		if !d.measuredBlock(i) {
			continue
		}
		for _, object := range d.caches[i].objects {
			if !object.failed || object.object.Kind != document.ImageInline || d.preedit != nil {
				continue
			}
			r := object.rect.Translate(d.origins[i]).Translate(d.scrollOffset.Scale(-1))
			rect := geometry.Rect(r.X+6, r.Y+r.Height-imageRetryHeight, max(0, r.Width-12), imageRetryHeight-2)
			if rect.Y < 0 || rect.Y+rect.Height > d.Rect().Height {
				continue
			}
			key := imageRetryKey{d.displayBlocks[i].ID, object.object.Offset}
			wanted[key] = true
			c := d.imageRetries[key]
			if c == nil {
				c = &imageRetryControl{button: gui.NewButton(), label: gui.NewLabel("")}
				c.button.SetID(fmt.Sprintf("image-retry-%d-%d", key.node, key.offset))
				c.button.SetStyleName(StyleImageRetry)
				c.button.SetPadding(geometry.Insets{Left: 6, Right: 6, Top: 2, Bottom: 2})
				c.label.SetStyleName("markdoc-image-retry-label")
				c.button.SetChild(c.label)
				c.click = c.button.ConnectClicked(func() {
					if c.model != d.model || c.mount != d.mountEpoch || !d.currentImage(c.target) {
						return
					}
					offset := d.scrollOffset
					d.report(d.ReloadImage(c.target))
					if d.Destroyed() || d.suspended || c.model != d.model || c.mount != d.mountEpoch {
						return
					}
					c.button.SetVisible(false)
					// Restore typing without revealing a distant document caret.
					if win := d.Window(); win != nil {
						win.SetFocusedWidget(d)
						for parent := d.Parent(); parent != nil; parent = parent.Parent() {
							if scroll, ok := parent.(*gui.ScrollView); ok {
								scroll.SetScrollX(offset.X)
								scroll.SetScrollY(offset.Y)
								break
							}
						}
					}
				})
				d.imageRetries[key] = c
				d.WidgetBase.AddChild(d, c.button)
			}
			c.target, c.model, c.mount = ImageTarget{key.node, object.object}, d.model, d.mountEpoch
			c.label.SetText(imageRetryLabel())
			c.button.SetName(imageRetryLabel())
			c.button.SetEnabled(gui.IsEnabled(d))
			c.button.SetVisible(true)
			size := c.button.Measure(layout.Loose(rect.Size)).Size
			c.button.Arrange(geometry.Rect(rect.X, rect.Y, min(rect.Width, size.Width), rect.Height))
		}
	}
	for key, c := range d.imageRetries {
		if !wanted[key] {
			c.click.Disconnect()
			d.WidgetBase.RemoveChild(c.button)
			delete(d.imageRetries, key)
		}
	}
}

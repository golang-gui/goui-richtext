package richtext

import (
	"errors"
	"image"
	"math"
	"sort"

	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/platform/graphics"
)

// ScalableImage optionally preserves resolution-independent content returned
// by ImageLoader. Bounds reports natural layout dimensions, independent of DPI.
// Rasterize runs on the GUI thread and returns immutable pixels at exactly the
// requested physical size (1..4096 on either axis). It must preserve the source
// viewport while applying the document's requested stretching. The editor owns
// the returned pixels and painter resources; the source should not retain them.
// Ordinary image.Image loaders remain supported without implementing this API.
type ScalableImage interface {
	image.Image
	Rasterize(width, height int) (image.Image, error)
}

const (
	imageCacheEntries = 256
	imageCacheBytes   = 128 << 20
	imageRasterEdge   = 4096
)

type imageRasterKey struct {
	source        string
	width, height int
}

type imageRaster struct {
	pixels image.Image
	native graphics.Image
	err    error
	used   uint64
}

func imagePixelBytes(pixels image.Image) int64 {
	if pixels == nil {
		return 0
	}
	if _, scalable := pixels.(ScalableImage); scalable {
		return 0 // Bounds describes logical geometry, not allocated pixel storage.
	}
	bounds := pixels.Bounds()
	return int64(bounds.Dx()) * int64(bounds.Dy()) * 4
}

func imageRasterSize(size geometry.Size, scale float32) (int, int, bool) {
	w, h := math.Ceil(float64(size.Width)*float64(scale)), math.Ceil(float64(size.Height)*float64(scale))
	if scale <= 0 || w <= 0 || h <= 0 || math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		return 0, 0, false
	}
	ratio := math.Min(1, imageRasterEdge/math.Max(w, h))
	return min(imageRasterEdge, max(1, int(math.Ceil(w*ratio)))), min(imageRasterEdge, max(1, int(math.Ceil(h*ratio)))), true
}

func (d *Editor) imageCachePixelBytes() int64 {
	var bytes int64
	for _, loaded := range d.images {
		bytes += imagePixelBytes(loaded.image)
	}
	for _, raster := range d.imageRasters {
		bytes += imagePixelBytes(raster.pixels)
	}
	return bytes
}

func (d *Editor) releaseImageRaster(key imageRasterKey) {
	if raster := d.imageRasters[key]; raster != nil {
		delete(d.imageRasters, key)
		if raster.native != nil {
			raster.native.Destroy()
		}
	}
}

func (d *Editor) clearImageRasters() {
	for key := range d.imageRasters {
		d.releaseImageRaster(key)
	}
	d.imageRasters = nil
}

func (d *Editor) imageRasterVisible(key imageRasterKey, scale float32) bool {
	if !d.layoutReady {
		return d.ImageSourceVisible(key.source)
	}
	first, last := d.paintRange()
	for i := first; i < last; i++ {
		for _, object := range d.caches[i].objects {
			if object.object.Source == key.source {
				width, height, ok := imageRasterSize(object.rect.Size, scale)
				if ok && width == key.width && height == key.height {
					return true
				}
			}
		}
	}
	return false
}

// Reclaim old sizes independently of text layout, including obsolete sizes of
// a still-visible source after a resize/DPI change. Current visible variants are
// pinned, like ordinary image resources, to avoid regeneration loops.
func (d *Editor) trimImageRasters(extraBytes int64, extraEntries int, scale float32) {
	bytes := d.imageCachePixelBytes()
	if len(d.imageRasters)+extraEntries <= imageCacheEntries && bytes+extraBytes <= imageCacheBytes {
		return
	}
	var candidates []imageRasterKey
	for key := range d.imageRasters {
		if !d.imageRasterVisible(key, scale) {
			candidates = append(candidates, key)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return d.imageRasters[candidates[i]].used < d.imageRasters[candidates[j]].used })
	for _, key := range candidates {
		if len(d.imageRasters)+extraEntries <= imageCacheEntries && bytes+extraBytes <= imageCacheBytes {
			break
		}
		bytes -= imagePixelBytes(d.imageRasters[key].pixels)
		d.releaseImageRaster(key)
	}
}

func (d *Editor) paintScalableImage(p gui.Painter, rect geometry.Rectangle, object *inlinePaint, source ScalableImage) bool {
	width, height, ok := imageRasterSize(rect.Size, p.PixelScale())
	if !ok {
		return true
	}
	key := imageRasterKey{object.object.Source, width, height}
	raster := d.imageRasters[key]
	if raster == nil {
		d.trimImageRasters(int64(width)*int64(height)*4, 1, p.PixelScale())
		input, mount, images, styles := d.inputRevision, d.mountEpoch, d.imageEpoch, d.styleEpoch
		pixels, err := source.Rasterize(width, height)
		if d.Destroyed() || d.suspended || d.inputRevision != input || d.mountEpoch != mount || d.imageEpoch != images || d.styleEpoch != styles {
			return false
		}
		if err == nil && (pixels == nil || pixels.Bounds().Dx() != width || pixels.Bounds().Dy() != height) {
			err = errors.New("richtext: scalable image returned invalid raster dimensions")
		}
		if _, recursive := pixels.(ScalableImage); recursive && err == nil {
			err = errors.New("richtext: scalable image returned a source instead of pixels")
		}
		if err != nil {
			pixels = nil
		}
		raster = &imageRaster{pixels: pixels, err: err}
		if err == nil {
			raster.native, raster.err = p.NewImage(pixels)
		}
		if d.imageRasters == nil {
			d.imageRasters = make(map[imageRasterKey]*imageRaster)
		}
		d.imageRasters[key] = raster
		if raster.err != nil {
			d.report(raster.err)
			if d.Destroyed() || d.inputRevision != input || d.mountEpoch != mount || d.imageEpoch != images || d.styleEpoch != styles {
				return false
			}
		}
		if d.imageCachePixelBytes() > imageCacheBytes {
			d.RequestLayout() // Reclaim offscreen ordinary images outside this paint.
		}
	}
	d.imageClock++
	raster.used = d.imageClock
	if raster.native != nil {
		object.rasterWidth, object.rasterHeight = width, height
		p.DrawImage(rect, raster.native)
	} else {
		object.rasterWidth, object.rasterHeight = 0, 0
		d.paintFrame(p, rect, StyleCodeBlock)
	}
	return !d.Destroyed()
}

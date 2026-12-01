package richtext

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/platform/graphics"
)

type rasterPixels struct{ bounds image.Rectangle }

func (p rasterPixels) Bounds() image.Rectangle { return p.bounds }
func (rasterPixels) ColorModel() color.Model   { return color.RGBAModel }
func (rasterPixels) At(int, int) color.Color   { return color.Black }

type scalableFixture struct {
	rasterPixels
	requests []image.Point
	result   func(int, int) (image.Image, error)
}

func (s *scalableFixture) Rasterize(w, h int) (image.Image, error) {
	s.requests = append(s.requests, image.Pt(w, h))
	if s.result != nil {
		return s.result(w, h)
	}
	return rasterPixels{image.Rect(0, 0, w, h)}, nil
}

type rasterNative struct {
	width, height int
	destroyed     int
}

func (r *rasterNative) Size() (int, int)       { return r.width, r.height }
func (*rasterNative) Update(image.Image) error { return nil }
func (r *rasterNative) Destroy()               { r.destroyed++ }

type rasterPainter struct {
	framePainter
	scale   float32
	uploads []*rasterNative
	draws   []geometry.Rectangle
}

func (p *rasterPainter) PixelScale() float32 { return p.scale }
func (p *rasterPainter) NewImage(pixels image.Image) (graphics.Image, error) {
	native := &rasterNative{width: pixels.Bounds().Dx(), height: pixels.Bounds().Dy()}
	p.uploads = append(p.uploads, native)
	return native, nil
}
func (p *rasterPainter) DrawImage(rect geometry.Rectangle, _ graphics.Image) {
	p.draws = append(p.draws, rect)
}

func TestScalableImageSharesTargetPixelsWithoutChangingLayoutOrHistory(t *testing.T) {
	w := New()
	defer w.handleUnmount()
	source := &scalableFixture{rasterPixels: rasterPixels{image.Rect(0, 0, 24, 12)}}
	object := inlinePaint{object: document.Inline{Source: "vector"}, image: source}
	p := &rasterPainter{scale: 2}
	selection, revision, doc := w.Selection(), w.Revision(), w.Document()
	for _, size := range []geometry.Size{{Width: 192, Height: 96}, {Width: 192, Height: 96}, {Width: 96, Height: 48}, {Width: 192, Height: 96}} {
		if !w.paintScalableImage(p, geometry.Rectangle{Size: size}, &object, source) {
			t.Fatal("paint aborted")
		}
	}
	if !reflect.DeepEqual(source.requests, []image.Point{image.Pt(384, 192), image.Pt(192, 96)}) || len(p.uploads) != 2 {
		t.Fatal("duplicate source/size regenerated pixels", source.requests, len(p.uploads))
	}
	p.scale = 1.5
	if !w.paintScalableImage(p, geometry.Rect(5, 7, 192, 96), &object, source) || object.rasterWidth != 288 || object.rasterHeight != 144 {
		t.Fatal("DPI change did not request physical pixels")
	}
	if source.Bounds() != image.Rect(0, 0, 24, 12) || p.draws[len(p.draws)-1] != geometry.Rect(5, 7, 192, 96) || w.Revision() != revision || w.Selection() != selection || !reflect.DeepEqual(w.Document(), doc) {
		t.Fatal("raster density changed natural geometry, placement or document state")
	}
	w.InvalidateImage("vector")
	for _, native := range p.uploads {
		if native.destroyed != 1 {
			t.Fatal("single-source invalidation retained a native size variant")
		}
	}
	if len(w.imageRasters) != 0 {
		t.Fatal("single-source invalidation retained CPU rasters")
	}
}

func TestImageRasterCacheReclaimsObsoleteSizesAndCountsPhysicalPixels(t *testing.T) {
	w := New()
	defer w.handleUnmount()
	w.WidgetBase.Arrange(geometry.Rect(0, 0, 300, 200))
	w.layoutReady = true
	w.rows = []layoutRow{{first: 0, end: 1, height: 100}}
	w.heights.Reset(1, 100)
	w.caches = []blockCache{{objects: []inlinePaint{{object: document.Inline{Source: "visible"}, rect: geometry.Rect(0, 0, 100, 100)}}}}
	current, obsolete := imageRasterKey{"visible", 100, 100}, imageRasterKey{"visible", 50, 50}
	w.imageRasters = map[imageRasterKey]*imageRaster{
		current:  {pixels: rasterPixels{image.Rect(0, 0, 100, 100)}, native: &rasterNative{}, used: 100},
		obsolete: {pixels: rasterPixels{image.Rect(0, 0, 50, 50)}, native: &rasterNative{}},
	}
	old := w.imageRasters[obsolete].native.(*rasterNative)
	for i := 0; i < imageCacheEntries-1; i++ {
		w.imageRasters[imageRasterKey{fmt.Sprint(i), 10, 10}] = &imageRaster{pixels: rasterPixels{image.Rect(0, 0, 10, 10)}, used: uint64(i + 1)}
	}
	w.trimImageRasters(0, 0, 1)
	if len(w.imageRasters) != imageCacheEntries || w.imageRasters[obsolete] != nil || old.destroyed != 1 || w.imageRasters[current] == nil {
		t.Fatal("obsolete size remained pinned by its visible source")
	}
	w.clearImageRasters()
	w.imageRasters = map[imageRasterKey]*imageRaster{current: {pixels: rasterPixels{image.Rect(0, 0, 100, 100)}, used: 100}}
	for i := 0; i < 10; i++ {
		w.imageRasters[imageRasterKey{fmt.Sprint(i), 2048, 2048}] = &imageRaster{pixels: rasterPixels{image.Rect(0, 0, 2048, 2048)}, used: uint64(i)}
	}
	w.trimImageRasters(0, 0, 1)
	if w.imageCachePixelBytes() > imageCacheBytes || w.imageRasters[current] == nil || len(w.imageRasters) >= 11 {
		t.Fatal("physical rasters escaped the pixel budget or a visible raster was evicted")
	}
	w.clearImageRasters()
	if w.imageCachePixelBytes() != 0 {
		t.Fatal("CPU rasters survived cleanup")
	}
}

func TestScalableImageRasterizationRejectsStaleCallbacksAndCachesFailures(t *testing.T) {
	t.Run("replace document", func(t *testing.T) {
		w := New()
		p := &rasterPainter{scale: 1}
		source := &scalableFixture{rasterPixels: rasterPixels{image.Rect(0, 0, 24, 24)}}
		source.result = func(width, height int) (image.Image, error) {
			doc, _ := document.New(document.Node{Text: "replacement"})
			_ = w.SetDocument(doc)
			return rasterPixels{image.Rect(0, 0, width, height)}, nil
		}
		if w.paintScalableImage(p, geometry.Rect(0, 0, 100, 100), &inlinePaint{}, source) || len(p.uploads) != 0 || len(w.imageRasters) != 0 || w.Text() != "replacement" {
			t.Fatal("stale host rasterization uploaded pixels into another document")
		}
	})
	t.Run("bad raster", func(t *testing.T) {
		w := New()
		defer w.handleUnmount()
		p := &rasterPainter{scale: 1}
		source := &scalableFixture{rasterPixels: rasterPixels{image.Rect(0, 0, 24, 24)}}
		source.result = func(width, height int) (image.Image, error) {
			return rasterPixels{image.Rect(0, 0, width+1, height)}, nil
		}
		errors := 0
		w.ConnectError(func(error) { errors++ })
		for i := 0; i < 2; i++ {
			if !w.paintScalableImage(p, geometry.Rect(0, 0, 100, 100), &inlinePaint{}, source) {
				t.Fatal("resource failure aborted an otherwise valid editor")
			}
		}
		if errors != 1 || len(source.requests) != 1 || len(p.uploads) != 0 || w.imageCachePixelBytes() != 0 {
			t.Fatal("bad raster was repeatedly generated, uploaded or retained")
		}
	})
}

func TestImageRasterSizeIsBoundedAndRejectsInvalidTransforms(t *testing.T) {
	for _, scale := range []float32{0, -1, float32(math.NaN()), float32(math.Inf(1))} {
		if _, _, ok := imageRasterSize(geometry.Size{Width: 10, Height: 20}, scale); ok {
			t.Fatal("invalid transform allocated pixels", scale)
		}
	}
	w, h, ok := imageRasterSize(geometry.Size{Width: 100000, Height: 50000}, 2)
	if !ok || w != 4096 || h != 2048 {
		t.Fatal("oversized SVG did not preserve its ratio within the raster limit", w, h)
	}
}

func TestScalableImageResourcesFollowEditorLifecycle(t *testing.T) {
	for _, name := range []string{"reload", "unmount", "replace document"} {
		t.Run(name, func(t *testing.T) {
			w := New()
			defer w.handleUnmount()
			p := &rasterPainter{scale: 1}
			source := &scalableFixture{rasterPixels: rasterPixels{image.Rect(0, 0, 24, 24)}}
			w.paintScalableImage(p, geometry.Rect(0, 0, 100, 100), &inlinePaint{}, source)
			switch name {
			case "reload":
				w.ReloadImages()
			case "unmount":
				w.handleUnmount()
			case "replace document":
				doc, _ := document.New(document.Node{Text: "replacement"})
				if err := w.SetDocument(doc); err != nil {
					t.Fatal(err)
				}
			}
			if len(w.imageRasters) != 0 || len(p.uploads) != 1 || p.uploads[0].destroyed != 1 {
				t.Fatal("editor lifecycle retained shared pixels or a native raster")
			}
		})
	}
}

package richtext

import (
	"errors"
	"fmt"
	"image"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
)

func TestImageSizingUsesHTMLDimensionsAndAvailableWidth(t *testing.T) {
	for _, tc := range []struct {
		in              document.Inline
		nw, nh          int
		available, w, h float32
	}{
		{document.Inline{}, 600, 900, 600, 600, 900},
		{document.Inline{Width: 400}, 1200, 500, 900, 400, 400 * 500 / float32(1200)},
		{document.Inline{Height: 100}, 200, 80, 900, 250, 100},
		{document.Inline{Width: 400, Height: 100}, 100, 100, 200, 200, 50},
		{document.Inline{Width: 400, Height: 100}, 100, 100, 900, 400, 100},
	} {
		w, h := imageSize(tc.in, tc.nw, tc.nh, tc.available)
		if w != tc.w || h != tc.h {
			t.Fatal(tc, w, h)
		}
	}
}

func imageCommandFixture(t *testing.T) (*Editor, ImageTarget) {
	t.Helper()
	doc, err := document.New(document.Node{Text: document.ObjectText + document.ObjectText + "tail", Inlines: []document.Inline{{Source: "one"}, {Offset: 3, Source: "two", Width: 400}}, Spans: []document.Span{{Start: 3, End: 6, Link: "url"}}})
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	target, ok := w.ImageAt(document.Position{Node: w.Selection().Caret.Node, Offset: 3})
	if !ok || target.Source != "two" {
		t.Fatal("adjacent image resolved to left", target)
	}
	return w, target
}

func TestImageReloadRefreshesOnlyItsSourceWithoutEditingReadonlyDocument(t *testing.T) {
	w, target := imageCommandFixture(t)
	w.SetImageLoader(func(string) (image.Image, error) { return nil, errors.New("missing") })
	w.images = map[string]loadedImage{"one": {err: errors.New("keep")}, "two": {err: errors.New("retry")}}
	w.imageDimensions = map[string]geometry.Size{"two": {Width: 80, Height: 40}}
	sel, rev, doc := w.Selection(), w.Revision(), w.Document()
	calls := 0
	w.ConnectReloadImage(func(got ImageTarget) {
		calls++
		if got != target || w.Selection() != sel {
			t.Fatal("reload requested another image or moved the caret")
		}
	})
	w.SetReadOnly(true)
	if err := w.ReloadImage(target); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || w.images["one"].err == nil || w.images["two"].err != nil || w.imageDimensions["two"].Height != 40 || w.Selection() != sel || w.Revision() != rev || !reflect.DeepEqual(w.Document(), doc) {
		t.Fatal("resource refresh edited the document or invalidated unrelated resources")
	}
	if w.canImageCommand(imageEdit) || w.canImageCommand(imageDelete) || !w.canImageCommand(imageReload) {
		t.Fatal("readonly image availability")
	}
}

func TestImageReloadStopsAfterHostReplacesTheDocument(t *testing.T) {
	w, target := imageCommandFixture(t)
	w.SetImageLoader(func(string) (image.Image, error) { return nil, nil })
	doc := w.Document()
	calls := 0
	w.ConnectReloadImage(func(ImageTarget) { calls++; _ = w.SetDocument(doc) })
	w.ConnectReloadImage(func(ImageTarget) { t.Fatal("stale reload delivered after host replaced document") })
	if err := w.ReloadImage(target); err != nil || calls != 1 {
		t.Fatal("reload notification missing", err, calls)
	}
	w.SetEnabled(false)
	if err := w.ReloadImage(target); !errors.Is(err, document.ErrUnavailable) {
		t.Fatal("disabled image can reload", err)
	}
}

func TestImageCacheReclaimsOldOffscreenPixelsButKeepsDimensionsAndSelection(t *testing.T) {
	w, _ := imageCommandFixture(t)
	selection, revision, doc := w.Selection(), w.Revision(), w.Document()
	pixels := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	w.images = map[string]loadedImage{"visible": {image: pixels}}
	w.imageVisibleSources = map[string]bool{"visible": true}
	w.imageDimensions = map[string]geometry.Size{"offscreen-0": {Width: 80, Height: 40}}
	for i := 0; i < 256; i++ {
		w.images[fmt.Sprintf("offscreen-%d", i)] = loadedImage{image: pixels, used: uint64(i)}
	}
	w.trimImageCache()
	if len(w.images) != 256 || w.images["visible"].image == nil || w.images["offscreen-0"].image != nil || w.imageDimensions["offscreen-0"].Height != 40 {
		t.Fatal("cache reclamation dropped visible data or intrinsic geometry")
	}
	if w.Selection() != selection || w.Revision() != revision || !reflect.DeepEqual(w.Document(), doc) {
		t.Fatal("cache reclamation edited document state")
	}
}
func TestImageCommandsTargetSnapshotAndRejectStaleOrReadonly(t *testing.T) {
	w, target := imageCommandFixture(t)
	sel := document.Selection{Anchor: document.Position{Node: target.Node, Offset: 10}, Caret: document.Position{Node: target.Node}}
	_ = w.SetSelection(sel)
	before := w.Document()
	calls := 0
	w.ConnectEditImage(func(got ImageTarget) {
		calls++
		if got != target || w.Selection() != sel {
			t.Fatal("edit request changed selection or target")
		}
	})
	w.runImageCommand(imageEdit, target)
	if calls != 1 || w.Revision() != 0 {
		t.Fatal("edit mutated content")
	}
	for _, readonly := range []bool{true, false} {
		w.SetReadOnly(readonly)
		w.SetEnabled(readonly)
		w.runImageCommand(imageEdit, target)
		w.runImageCommand(imageDelete, target)
		if calls != 1 || w.Revision() != 0 {
			t.Fatal("uneditable mutation")
		}
	}
	w.SetEnabled(true)
	w.runImageCommand(imageDelete, target)
	if w.Text() != document.ObjectText+"tail" || w.Document().Children[0].Inlines[0].Source != "one" {
		t.Fatal("deleted selection instead of target")
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), before) || w.Selection() != sel {
		t.Fatal("undo lost image/selection")
	}
	next := target.Inline
	next.Width = 200
	_ = w.UpdateInline(target.Node, target.Offset, next)
	if err := w.DeleteImage(target); !errors.Is(err, document.ErrUnavailable) {
		t.Fatal("stale deletion", err)
	}
	w.runImageCommand(imageEdit, target)
	if calls != 1 {
		t.Fatal("stale edit")
	}
}
func TestImageEditRequestStopsAfterReload(t *testing.T) {
	w, target := imageCommandFixture(t)
	doc := w.Document()
	calls := 0
	w.ConnectEditImage(func(ImageTarget) { calls++; _ = w.SetDocument(doc) })
	w.ConnectEditImage(func(ImageTarget) { t.Fatal("delivered stale request after reload") })
	w.runImageCommand(imageEdit, target)
	if calls != 1 {
		t.Fatal("missing request")
	}
}

// 单张资源完成只能释放引用它的排版，不能清空其他图片或编辑历史。
func TestImageInvalidationIsScoped(t *testing.T) {
	w := New()
	doc, _ := document.New(document.Node{Text: "first"}, document.Node{Text: "second"})
	_ = w.SetDocument(doc)
	w.images = map[string]loadedImage{"one": {}, "two": {}}
	w.caches = []blockCache{{inlines: []document.Inline{{Source: "one"}}, built: true, width: 17}, {inlines: []document.Inline{{Source: "two"}}, built: true, width: 31}}
	w.cachedBlocks = map[int]struct{}{0: {}, 1: {}}
	before, sel, rev := w.Document(), w.Selection(), w.Revision()
	w.InvalidateImage("one")
	if _, ok := w.images["one"]; ok {
		t.Fatal("旧图片缓存未失效")
	}
	if _, ok := w.images["two"]; !ok || !w.caches[1].built || w.caches[1].width != 31 {
		t.Fatal("无关缓存被清除")
	}
	if w.caches[0].built || !reflect.DeepEqual(before, w.Document()) || sel != w.Selection() || rev != w.Revision() {
		t.Fatal("缓存失效改动文档或未释放目标")
	}
}

type imageSelectionPainter struct {
	gui.Painter
	fills, borders []geometry.Rectangle
}

func TestImageSelectionDoesNotPaintNativeLinePadding(t *testing.T) {
	c := &blockCache{inlines: []document.Inline{{Offset: 2}, {Offset: 6, Kind: document.RawInline}, {Offset: 10}}}
	if got := textSelectionRanges(c, textedit.Range{Start: 2, End: 5}); len(got) != 0 {
		t.Fatal(got)
	}
	want := []textedit.Range{{Start: 0, End: 2}, {Start: 5, End: 10}, {Start: 13, End: 15}}
	if got := textSelectionRanges(c, textedit.Range{Start: 0, End: 15}); !reflect.DeepEqual(got, want) {
		t.Fatal(got, want)
	}
}

func (p *imageSelectionPainter) FillRect(r geometry.Rectangle, _ graphics.Brush) {
	p.fills = append(p.fills, r)
}
func (p *imageSelectionPainter) DrawRect(r geometry.Rectangle, _ float32, _ graphics.Brush) {
	p.borders = append(p.borders, r)
}

func TestImageSelectionUsesActualObjectRangeInBothDirections(t *testing.T) {
	w := New()
	for _, tc := range []struct {
		sel  textedit.Selection
		want bool
	}{
		{textedit.Selection{Anchor: 2, Caret: 5}, true}, {textedit.Selection{Anchor: 5, Caret: 2}, true},
		{textedit.Selection{Anchor: 0, Caret: 8}, true}, {textedit.Selection{Anchor: 2, Caret: 2}, false},
		{textedit.Selection{Anchor: 5, Caret: 8}, false}, {textedit.Selection{Anchor: 0, Caret: 2}, false},
	} {
		w.selection = tc.sel
		p := &imageSelectionPainter{}
		w.paintImageSelection(p, geometry.Rect(10, 20, 40, 50), 2)
		if w.imageSelected(2) != tc.want || (len(p.fills) == 1 && len(p.borders) == 1) != tc.want {
			t.Fatal(tc, p.fills, p.borders)
		}
		if tc.want && p.borders[0] != geometry.Rect(11, 21, 38, 48) {
			t.Fatal("outline does not stay inside image", p.borders)
		}
	}
}

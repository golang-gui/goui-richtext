package richtext

import (
	"errors"
	"fmt"
	"image"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/typography"
)

// Width-dependent metrics expose incorrect reuse of an allocated width. The
// native-window tests exercise actual Pango wrapping and interaction geometry.
type wrappingTypography struct{ *viewportTypography }
type wrappingLayout struct {
	*viewportLayout
	width, objectHeight float32
}

type firstFailureTypography struct {
	*viewportTypography
	fail bool
}

func (c *firstFailureTypography) NewTextLayout(s string, f typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	if c.fail {
		c.fail = false
		return nil, errors.New("injected first measurement failure")
	}
	return c.viewportTypography.NewTextLayout(s, f, width, height)
}

func (c wrappingTypography) NewTextLayout(s string, f typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	l, err := c.viewportTypography.NewTextLayout(s, f, width, height)
	if err != nil {
		return nil, err
	}
	return &wrappingLayout{viewportLayout: l.(*viewportLayout), width: width}, nil
}
func (l *wrappingLayout) SetPlaceholder(_ int, m *typography.PlaceholderMetrics) {
	if m != nil {
		l.objectHeight = max(l.objectHeight, m.Height)
	}
}
func (l *wrappingLayout) MeasureSize() (float32, float32) {
	textWidth := float32(len(l.text) * 8)
	lines := max(1, float32(math.Ceil(float64(textWidth/max(1, l.width)))))
	return min(textWidth, l.width), max(lines*24, l.objectHeight)
}
func (l *wrappingLayout) MeasureMetrics() ([]typography.TextLine, []typography.TextCluster) {
	l.owner.metricCalls++
	w, h := l.MeasureSize()
	return []typography.TextLine{{Length: len(l.text), Height: h, Baseline: h - 4, Width: w}}, nil
}

// A split can ask for multiple widths before arranging its actual viewport.
// Such queries must not replace the geometry or native layouts used by input
// and painting, and repeated queries must not keep rebuilding text layouts.
func TestCandidateMeasurementsAreIsolated(t *testing.T) {
	for _, count := range []int{1, 61, 127, 128, 129, 1600} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			w, context := viewportEditor(t, count)
			size := geometry.Size{Width: 465, Height: 400}
			w.Arrange(geometry.Rectangle{Size: size})
			w.LayoutVisible(size, geometry.Point{})
			width, extent := w.layoutWidth, w.ContentSize()
			origins := append([]geometry.Point(nil), w.origins...)
			first := w.caches[0].layout
			live := context.live

			for round := 0; round < 3; round++ {
				before := context.created
				for _, candidate := range []float32{1168, 577.5} {
					w.Measure(layout.Loose(geometry.Size{Width: candidate, Height: 400}))
					if w.layoutWidth != width || w.ContentSize() != extent || !reflect.DeepEqual(w.origins, origins) || w.caches[0].layout != first {
						t.Fatalf("candidate width %g replaced allocated viewport geometry", candidate)
					}
				}
				if round > 0 && context.created != before {
					t.Fatalf("stable candidate widths recreated %d native layouts", context.created-before)
				}
				if context.live != live {
					t.Fatal("candidate measurement retained native layouts", live, context.live)
				}
			}
		})
	}
}

func TestCandidateErrorCallbackCanMeasureAnotherWidth(t *testing.T) {
	w, context := viewportEditor(t, 3)
	failing := &firstFailureTypography{viewportTypography: context, fail: true}
	gui.App = typographyApplication{context: failing}
	calls := 0
	w.ConnectError(func(error) {
		calls++
		w.Measure(layout.Loose(geometry.Size{Width: 200, Height: 400}))
	})
	w.Measure(layout.Loose(geometry.Size{Width: 100, Height: 400}))
	entries, bytes := 0, 0
	for _, slot := range w.measureCache {
		for _, entry := range slot.blocks {
			entries++
			bytes += entry.bytes
		}
	}
	if calls != 1 || entries != w.measureEntries || bytes != w.measureBytes || context.live != 0 {
		t.Fatal("reentrant candidate measurement corrupted cache ownership", calls, entries, w.measureEntries, bytes, w.measureBytes, context.live)
	}
}

// A completed real viewport refinement must still invalidate the parent, but
// a prospective measurement alone cannot invalidate its measurement cache.
func TestCandidateMeasurementDoesNotInvalidateScrollParent(t *testing.T) {
	w, context := viewportEditor(t, 61)
	gui.App = typographyApplication{context: wrappingTypography{context}}
	probe := &measuredEditor{Editor: w}
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(probe)
	size := geometry.Size{Width: 465, Height: 400}
	scroll.Arrange(geometry.Rectangle{Size: size})
	constraint := layout.Tight(size)
	scroll.Measure(constraint)
	scroll.Measure(constraint)
	before := probe.measurements
	probe.Measure(layout.Loose(geometry.Size{Width: 55, Height: 400}))
	scroll.Measure(constraint)
	if probe.measurements != before+1 {
		t.Fatalf("candidate measurement invalidated the scroll parent: before=%d after=%d", before, probe.measurements)
	}
}

func TestCandidateSizeMatchesActualWrappingAndBaseline(t *testing.T) {
	w, context := viewportEditor(t, 1)
	gui.App = typographyApplication{context: wrappingTypography{context}}
	doc := mustDocument(t,
		document.Node{Kind: document.Quote, Children: []document.Node{{Text: "a paragraph long enough to wrap at a narrow width"}}},
		testTable(nil, []string{"first", "second"}, []string{"longer text", "value"}),
		document.Node{Kind: document.CodeBlock, Text: "code\n"},
	)
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	var previous layout.Measurement
	for _, width := range []float32{120, 480} {
		constraint := layout.Loose(geometry.Size{Width: width, Height: 10000})
		measured := w.Measure(constraint)
		if width == 480 && measured.Height >= previous.Height {
			t.Fatal("candidate width did not affect wrapping", previous, measured)
		}
		w.Arrange(geometry.Rect(0, 0, width, 800))
		w.ensureLayout(w.Rect().Size)
		want := w.constrainSize(constraint, geometry.Size{Width: w.docWidth, Height: w.docHeight})
		baseline := w.origins[0].Y + w.caches[0].baseline
		if measured.Size != want || !measured.HasBaseline || measured.Baseline != baseline {
			t.Fatal("candidate measurement differs from allocated geometry", width, measured, want, baseline)
		}
		previous = measured
	}
}

func TestLargeNonScrollableCandidateUsesItsOwnWidth(t *testing.T) {
	w, _ := viewportEditor(t, 1)
	nodes := []document.Node{testTable(nil, []string{"first", "second"})}
	for range 127 {
		nodes = append(nodes, document.Node{Text: "paragraph"})
	}
	if err := w.SetDocument(mustDocument(t, nodes...)); err != nil {
		t.Fatal(err)
	}
	if len(w.blocks) <= layoutEagerBlocks {
		t.Fatal("fixture did not reach the estimated-measurement path", len(w.blocks))
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	if w.scrolling || !w.layoutReady {
		t.Fatal("fixture is not an allocated non-scrollable editor")
	}
	measurement := w.Measure(layout.Loose(geometry.Size{Width: 900, Height: 10000}))
	if measurement.Width < 850 || w.layoutWidth != 600 {
		t.Fatal("non-scrollable parent did not receive candidate-width table geometry", measurement, w.layoutWidth)
	}
}

func TestCandidateCacheKeepsUnchangedBlocksAfterEdit(t *testing.T) {
	w, context := viewportEditor(t, 12)
	w.Arrange(geometry.Rect(0, 0, 465, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	widths := []float32{320, 640}
	for _, width := range widths {
		w.Measure(layout.Loose(geometry.Size{Width: width, Height: 400}))
	}
	pos := document.Position{Node: w.blocks[3].ID, Offset: 2}
	if err := w.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
		t.Fatal(err)
	}
	if err := w.InsertText("X"); err != nil {
		t.Fatal(err)
	}
	before := context.created
	for _, width := range widths {
		w.Measure(layout.Loose(geometry.Size{Width: width, Height: 400}))
	}
	if context.created-before != len(widths) {
		t.Fatal("editing one block invalidated unrelated candidate metrics", context.created-before)
	}
	for _, width := range []float32{200, 250, 300, 350, 400, 450} {
		w.Measure(layout.Loose(geometry.Size{Width: width, Height: 400}))
	}
	if len(w.measureCache) > candidateWidths || w.measureEntries > candidateEntries || w.measureBytes > candidateBytes {
		t.Fatal("candidate cache exceeded its limits", len(w.measureCache), w.measureEntries, w.measureBytes)
	}
}

func TestCandidateDoesNotStartImageLoadingAndRefreshesAfterCompletion(t *testing.T) {
	w, context := viewportEditor(t, 1)
	gui.App = typographyApplication{context: wrappingTypography{context}}
	doc, err := document.New(document.Node{Text: document.ObjectText, Inlines: []document.Inline{{Source: "picture"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	ready, calls := false, 0
	w.SetImageLoader(func(string) (image.Image, error) {
		calls++
		if ready {
			return image.NewRGBA(image.Rect(0, 0, 100, 200)), nil
		}
		return nil, nil
	})
	constraint := layout.Loose(geometry.Size{Width: 400, Height: 1000})
	w.Measure(constraint)
	if calls != 0 || len(w.images) != 0 {
		t.Fatal("candidate measurement started an image request", calls)
	}
	w.Arrange(geometry.Rect(0, 0, 400, 500))
	if calls != 1 {
		t.Fatal("the actual viewport did not request its image", calls)
	}
	before := w.Measure(constraint)
	ready = true
	w.InvalidateImage("picture")
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	after := w.Measure(constraint)
	if calls != 2 || after.Height <= before.Height {
		t.Fatal("loaded image did not invalidate candidate dimensions", calls, before, after)
	}
}

func TestCandidateMeasuresIMEPreviewWithoutPublishingIt(t *testing.T) {
	w, context := viewportEditor(t, 1)
	gui.App = typographyApplication{context: wrappingTypography{context}}
	pos := document.Position{Node: w.blocks[0].ID, Offset: len(w.layoutNode(w.blocks[0].ID).Text)}
	if err := w.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
		t.Fatal(err)
	}
	viewport := geometry.Size{Width: 110, Height: 400}
	w.Arrange(geometry.Rectangle{Size: viewport})
	w.LayoutVisible(viewport, geometry.Point{})
	constraint := layout.Loose(geometry.Size{Width: viewport.Width, Height: 1000})
	before := w.Measure(constraint)
	text, origins, native := w.Text(), append([]geometry.Point(nil), w.origins...), w.caches[0].layout
	preview, _, err := w.model.Preview(strings.Repeat("preview", 10))
	if err != nil {
		t.Fatal(err)
	}
	rendered := renderDocument(preview)
	w.preedit = textedit.NewProjection(w.textModel, w.selection)
	w.preedit.Update(strings.Repeat("preview", 10), 70)
	w.composition = &rendered
	w.invalidateInput()
	w.invalidate()
	measured := w.Measure(constraint)
	if measured.Height <= before.Height || w.Text() != text || !reflect.DeepEqual(w.origins, origins) || w.caches[0].layout != native {
		t.Fatal("IME candidate did not measure preview independently", before, measured)
	}
	w.LayoutVisible(viewport, geometry.Point{})
	if measured.Height != w.docHeight || w.Text() != text {
		t.Fatal("allocated IME preview differs from its measurement", measured.Height, w.docHeight)
	}
	w.cancelPreedit(false)
	if restored := w.Measure(constraint); restored != before || w.Text() != text {
		t.Fatal("canceling IME preview did not restore natural measurement", before, restored)
	}
}

func TestCandidateCacheDoesNotRetainOversizedText(t *testing.T) {
	w, context := viewportEditor(t, 1)
	doc, err := document.New(document.Node{Text: strings.Repeat("a", candidateBytes+1)})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Measure(layout.Loose(geometry.Size{Width: 400, Height: 1000}))
	if w.measureBytes > candidateBytes || w.measureEntries != 0 || context.live != 0 {
		t.Fatal("oversized candidate retained text or native layouts", w.measureBytes, w.measureEntries, context.live)
	}
}

// Repeated parent queries after allocation must stay independent of the number
// of offscreen leaves. Run with -benchmem to expose accidental whole-document
// scratch allocations as well as elapsed time.
func BenchmarkAllocatedLargeCandidateMeasurement(b *testing.B) {
	for _, count := range []int{129, 1600, 48800} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			context := &viewportTypography{}
			previous := gui.App
			gui.App = typographyApplication{context: context}
			w := New()
			b.Cleanup(func() { w.releaseAllLayouts(); gui.App = previous })
			nodes := make([]document.Node, count)
			for i := range nodes {
				nodes[i].Text = "a representative paragraph"
			}
			doc, err := document.New(nodes...)
			if err != nil {
				b.Fatal(err)
			}
			if err = w.SetDocument(doc); err != nil {
				b.Fatal(err)
			}
			w.Arrange(geometry.Rect(0, 0, 465, 400))
			w.LayoutVisible(w.Rect().Size, geometry.Point{})
			constraints := []layout.Constraint{
				layout.Loose(geometry.Size{Width: 1168, Height: 400}),
				layout.Loose(geometry.Size{Width: 577.5, Height: 400}),
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w.Measure(constraints[i%len(constraints)])
			}
		})
	}
}

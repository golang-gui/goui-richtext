package richtext

import (
	"image"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/platform/typography"
)

func TestElementReadonlyCommandAvailability(t *testing.T) {
	doc := mustDocument(t, testTaskList(document.TaskUnchecked, document.Node{Text: "task"}))
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	if !w.EditingState().CanTask {
		t.Fatal("task command unavailable")
	}
	w.SetReadOnly(true)
	if w.EditingState().CanTask || w.EditingState().CanSetTaskList || w.EditingState().CanInsertQuote || w.EditingState().CanInsertList || w.InsertQuote() == nil || w.InsertList(document.BulletList, false) == nil || w.SetList(document.BulletList) == nil || w.ClearTaskMarkers() == nil || w.SetTaskList() == nil || w.ToggleTaskList() == nil || w.RemoveTaskList() == nil || w.ToggleTask() == nil || w.InsertTable(2, 2) == nil || w.InsertInline(document.Inline{Source: "a"}) == nil {
		t.Fatal("readonly element commands allowed")
	}
	w.SetReadOnly(false)
	w.SetEnabled(false)
	if w.EditingState().CanInsertQuote || w.EditingState().CanInsertList || w.InsertQuote() == nil || w.InsertList(document.BulletList, false) == nil || w.SetList(document.BulletList) == nil || w.SetTaskList() == nil || w.ClearTaskMarkers() == nil {
		t.Fatal("disabled editor accepted a structural command")
	}
}

func TestInsertListClearsSelectedTaskMarker(t *testing.T) {
	doc := mustDocument(t, testTaskList(document.TaskChecked, document.Node{Text: "parent"}))
	w := New()
	defer w.handleUnmount()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.selectTask(w.blocks[0])
	if w.selectedTask == 0 {
		t.Fatal("task marker was not selected")
	}
	if err := w.InsertList(document.BulletList, true); err != nil {
		t.Fatal(err)
	}
	parent := w.Document().Children[0].Children[0]
	child := parent.Children[1].Children[0]
	if w.selectedTask != 0 || parent.Task != document.TaskChecked || child.Task != document.TaskUnchecked || w.Selection().Caret.Node != child.Children[0].ID {
		t.Fatal("insertion retained a selected marker or lost the child caret")
	}
}

func TestProseSoftBreakLayoutKeepsBytePositions(t *testing.T) {
	text := "中\nsoft\nhard"
	if got := layoutText(document.Paragraph, text, []int{8}); got != "中 soft\nhard" || len(got) != len(text) {
		t.Fatalf("soft break mapping changed byte positions: %q", got)
	}
	for _, kind := range []document.Kind{document.CodeBlock, document.HTMLBlock} {
		if layoutText(kind, text, nil) != text {
			t.Fatal("literal newline changed", kind)
		}
	}
}

func TestTaskMarkerSelectionLifetime(t *testing.T) {
	doc := mustDocument(t, testTaskList(document.TaskUnchecked, document.Node{Text: "task"}))
	w := New()
	defer w.handleUnmount()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	selectMarker := func() {
		t.Helper()
		w.selectTask(w.blocks[0])
		if w.selectedTask == 0 {
			t.Fatal("未选中任务标记")
		}
	}
	selectMarker()
	if err := w.SetSelection(w.Selection()); err != nil {
		t.Fatal(err)
	}
	if w.selectedTask != 0 {
		t.Fatal("外部选区操作未清除标记选择")
	}
	selectMarker()
	w.SetReadOnly(true)
	if w.selectedTask != 0 {
		t.Fatal("只读未清除标记选择")
	}
	w.SetReadOnly(false)
	selectMarker()
	w.SetEnabled(false)
	if w.selectedTask != 0 {
		t.Fatal("禁用未清除标记选择")
	}
	w.SetEnabled(true)
	selectMarker()
	w.handleFocused(false)
	if w.selectedTask != 0 {
		t.Fatal("失焦未清除标记选择")
	}
	selectMarker()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	if w.selectedTask != 0 {
		t.Fatal("替换文档未清除标记选择")
	}
	// 选区回调重入更换模型时不能把旧标记写回新文档，即便节点 ID 相同。
	id := doc.Project().Leaves[0].Node.ID
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: id, Offset: 4}, Caret: document.Position{Node: id, Offset: 4}}); err != nil {
		t.Fatal(err)
	}
	h := w.ConnectSelection(func(document.Selection) {
		if err := w.SetDocument(doc); err != nil {
			t.Fatal(err)
		}
	})
	w.selectTask(w.blocks[0])
	h.Disconnect()
	if w.selectedTask != 0 {
		t.Fatal("重入后恢复了旧任务标记")
	}
}

// Model a backend that supplies no metrics for an empty layout, like CoreText.
type listMarkerTypography struct {
	viewportTypography
	probes int
}

type listMarkerLayout struct {
	*viewportLayout
	placeholder       *typography.PlaceholderMetrics
	placeholderOffset int
}

func (c *listMarkerTypography) NewTextLayout(text string, f typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	if text == " " {
		c.probes++
	}
	l, err := c.viewportTypography.NewTextLayout(text, f, width, height)
	return &listMarkerLayout{viewportLayout: l.(*viewportLayout)}, err
}

func (l *listMarkerLayout) SetPlaceholder(offset int, metrics *typography.PlaceholderMetrics) {
	l.placeholderOffset, l.placeholder = offset, metrics
}

func (l *listMarkerLayout) MeasureSize() (float32, float32) {
	if l.text == "" {
		return 0, 0
	}
	width, height := l.viewportLayout.MeasureSize()
	if l.placeholder != nil {
		height = max(height, l.placeholder.Height+4)
	}
	return width, height
}

func (l *listMarkerLayout) MeasureMetrics() ([]typography.TextLine, []typography.TextCluster) {
	if l.text == "" {
		return nil, nil
	}
	lines, _ := l.viewportLayout.MeasureMetrics()
	lines[0].Y = -1
	if l.placeholder != nil {
		lines[0].Baseline = max(lines[0].Baseline, l.placeholder.Baseline)
		_, lines[0].Height = l.MeasureSize()
		return lines, []typography.TextCluster{{Start: l.placeholderOffset, Length: len(document.ObjectText)}}
	}
	return lines, nil
}

type markerPainter struct {
	gui.Painter
	dot, number geometry.Point
}

func (p *markerPainter) FillEllipse(center geometry.Point, _, _ float32, _ graphics.Brush) {
	p.dot = center
}

func (p *markerPainter) DrawTextLayout(origin geometry.Point, _ typography.TextLayout) {
	p.number = origin
}

func listMarkerEditor(t *testing.T) (*Editor, *listMarkerTypography) {
	t.Helper()
	w, context := New(), &listMarkerTypography{}
	previous := gui.App
	gui.App = typographyApplication{context: context}
	t.Cleanup(func() {
		w.releaseAllLayouts()
		gui.App = previous
		if context.live != 0 {
			t.Fatalf("retained %d native layouts", context.live)
		}
	})
	return w, context
}

func TestEmptyListMarkersUseFontLineMetrics(t *testing.T) {
	w, context := listMarkerEditor(t)
	w.caches = make([]blockCache, 1)
	w.origins = []geometry.Point{{X: 40, Y: 10}}
	c := &w.caches[0]
	b := docBlock{Kind: document.Paragraph, Marker: true, Index: 1}

	for _, text := range []string{"", "Item", ""} {
		w.buildBlockCache(c, b, text, nil, 200, false)
		line := c.geom.LineMetrics(0)
		if c.textHeight != 24 || line.Height != 24 || line.Baseline != 20 {
			t.Fatalf("line metrics for %q: height %g, line %+v", text, c.textHeight, line)
		}
		if text == "" && (line.Start != 0 || line.Length != 0 || line.Width != 0 || c.occupied != 0) {
			t.Fatalf("measurement space leaked into empty layout: %+v", line)
		}
		b.ListKind = document.BulletList
		painter := &markerPainter{}
		w.paintMarker(painter, 0, b)
		if painter.dot.Y != 21 || w.taskRect(0).Center().Y != 21 {
			t.Fatalf("first-line center for %q: dot %+v, task %+v", text, painter.dot, w.taskRect(0))
		}
		b.ListKind = document.OrderedList
		w.paintMarker(painter, 0, b)
		if painter.number.Y != w.origins[0].Y {
			t.Fatalf("number for %q does not share the text baseline: %+v", text, painter.number)
		}
	}
	if context.probes != 1 || context.live != 2 {
		t.Fatalf("expected one temporary font probe and two retained layouts: %d probes, %d live", context.probes, context.live)
	}
	b.Kind, b.Level = document.Heading, 2
	w.buildBlockCache(c, b, "", nil, 200, false)
	if context.probes != 2 {
		t.Fatalf("heading font reused paragraph metrics: %d probes", context.probes)
	}
}

func TestTaskAlignsToTextBaselineOnTallImageLine(t *testing.T) {
	w, _ := listMarkerEditor(t)
	doc := mustDocument(t, testTaskList(document.TaskUnchecked, document.Node{
		Text:    "text " + document.ObjectText,
		Inlines: []document.Inline{{Offset: 5, Kind: document.ImageInline, Text: "image", Source: "picture.png"}},
	}))
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.SetImageLoader(func(string) (image.Image, error) {
		return image.NewRGBA(image.Rect(0, 0, 100, 200)), nil
	})
	w.ensureLayout(geometry.Size{Width: 400, Height: 500})
	if got := w.taskRect(0).Center().Y - w.origins[0].Y; got != 191 {
		t.Fatalf("task box center relative to text origin = %g, want 191", got)
	}
}

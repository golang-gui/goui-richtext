package richtext

import (
	"fmt"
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

// 固定测量值只验证缓存/可见区决策，原生字体、换行与输入另由窗口场景验证。
type viewportTypography struct {
	typography.Context
	live, created, released int
	metricCalls             int
	baseline                float32
}
type viewportLayout struct {
	typography.TextLayout
	owner     *viewportTypography
	text      string
	destroyed bool
}

func (c *viewportTypography) NewTextLayout(s string, _ typography.TextFormat, _, _ float32) (typography.TextLayout, error) {
	c.live++
	c.created++
	return &viewportLayout{owner: c, text: s}, nil
}
func (l *viewportLayout) Destroy() {
	if !l.destroyed {
		l.destroyed = true
		l.owner.live--
		l.owner.released++
	}
}
func (l *viewportLayout) MeasureMetrics() ([]typography.TextLine, []typography.TextCluster) {
	l.owner.metricCalls++
	baseline := l.owner.baseline
	if baseline == 0 {
		baseline = 20
	}
	return []typography.TextLine{{Length: len(l.text), Height: 24, Baseline: baseline, Width: float32(len(l.text)) * 8}}, nil
}
func (l *viewportLayout) MeasureSize() (float32, float32) { return float32(len(l.text)) * 8, 24 }

func TestMeasureReusesCachedBaseline(t *testing.T) {
	w, typography := viewportEditor(t, 1)
	constraint := layout.Loose(geometry.Size{Width: 600, Height: 400})
	first := w.Measure(constraint)
	calls := typography.metricCalls
	if !first.HasBaseline {
		t.Fatal("missing native baseline")
	}
	for range 25 {
		m := w.Measure(constraint)
		if !m.HasBaseline || m.Baseline != first.Baseline {
			t.Fatal("baseline changed", m, first)
		}
	}
	if typography.metricCalls != calls {
		t.Fatal("repeated native metrics", calls, typography.metricCalls)
	}
	typography.baseline = 22
	w.SetPadding(geometry.UniformInsets(16))
	after := w.Measure(constraint)
	if !after.HasBaseline || after.Baseline != first.Baseline+10 || typography.metricCalls <= calls {
		t.Fatal("layout invalidation did not refresh baseline", first, after)
	}
	rule, err := document.New(document.Node{Kind: document.Rule})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(rule); err != nil {
		t.Fatal(err)
	}
	if m := w.Measure(constraint); m.HasBaseline {
		t.Fatal("rule inherited a stale baseline", m)
	}
}

func viewportEditor(t *testing.T, count int) (*Editor, *viewportTypography) {
	t.Helper()
	w, c := New(), &viewportTypography{}
	before := gui.App
	gui.App = typographyApplication{context: c}
	t.Cleanup(func() {
		w.releaseAllLayouts()
		if c.live != 0 {
			t.Fatal("卸载仍保留原生资源", c.live)
		}
		gui.App = before
	})
	ns := make([]document.Node, count)
	for i := range ns {
		ns[i] = document.Node{Text: fmt.Sprintf("paragraph %d", i)}
	}
	doc, err := document.New(ns...)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	return w, c
}

func TestLargeMeasureDoesNotShapeWholeDocument(t *testing.T) {
	w, c := viewportEditor(t, 1600)
	w.Measure(layout.Loose(geometry.Size{Width: 600, Height: 400}))
	if c.created != 0 {
		t.Fatal("自然测量不应排版大文档", c.created)
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if c.created == 0 || c.created > 100 {
		t.Fatal("可见区域排版范围失控", c.created)
	}
	if len(w.blocks) != 1600 || w.ContentSize().Height < 1600*24 {
		t.Fatal("可见区优化截断了文档")
	}
	count := c.created
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if c.created != count {
		t.Fatal("同一视口重复创建布局")
	}
	for i := 80; i < 1600; i += 80 {
		w.LayoutVisible(w.Rect().Size, geometry.Point{Y: w.origins[i].Y})
	}
	if c.live > layoutCacheCount || c.released == 0 {
		t.Fatal("浏览后未释放远处布局", c.live, c.released)
	}
	count = c.created
	w.Arrange(geometry.Rect(0, 0, 350, 400))
	w.LayoutVisible(w.Rect().Size, w.scrollOffset)
	if c.created == count || c.created-count > 100 {
		t.Fatal("宽度变化没有按视口重排", c.created-count)
	}
}

func TestLargeNaturalMeasureKeepsAllocatedViewportGeometry(t *testing.T) {
	w, c := viewportEditor(t, 1600)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	width, extent, layouts := w.layoutWidth, w.ContentSize(), c.created
	for _, candidate := range []float32{1200, 450, 900, 600} {
		w.Measure(layout.Loose(geometry.Size{Width: candidate, Height: 400}))
		if w.layoutWidth != width || w.ContentSize() != extent || c.created != layouts {
			t.Fatal("prospective measurement replaced allocated viewport geometry", candidate, w.layoutWidth, width)
		}
	}
	w.Arrange(geometry.Rect(0, 0, 350, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if w.layoutWidth != 350 || c.created == layouts {
		t.Fatal("actual resize did not reflow the viewport", w.layoutWidth, c.created, layouts)
	}
}

func TestLeafEditsAndSelectionPreserveOtherLayouts(t *testing.T) {
	w, c := viewportEditor(t, 12)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.ensureLayout(w.Rect().Size)
	kept, projection := w.caches[4].layout, &w.projection.Leaves[0]
	oldStart := w.blocks[4].Start
	count := c.created
	pos := document.Position{Node: w.blocks[3].ID, Offset: 2}
	if err := w.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
		t.Fatal(err)
	}
	w.ensureLayout(w.Rect().Size)
	if &w.projection.Leaves[0] != projection || c.created != count {
		t.Fatal("只移动选区却重建投影或布局")
	}
	if err := w.InsertText("X"); err != nil {
		t.Fatal(err)
	}
	w.ensureLayout(w.Rect().Size)
	if c.created-count != 1 || w.caches[4].layout != kept || w.blocks[4].Start != oldStart+1 {
		t.Fatal("前面的插入使无关布局失效", c.created-count)
	}
	if err := w.edit(w.model.Split); err != nil {
		t.Fatal(err)
	}
	w.ensureLayout(w.Rect().Size)
	if w.caches[5].layout != kept {
		t.Fatal("结构插入未按稳定身份移动布局")
	}
	if !w.Undo() || !w.Undo() {
		t.Fatal("缓存移位后撤销失败")
	}
	w.ensureLayout(w.Rect().Size)
	if w.caches[4].layout != kept || w.blocks[4].Start != oldStart {
		t.Fatal("撤销丢失未改块的缓存")
	}
}

func TestPlainLeafProjectionMatchesFullRebuild(t *testing.T) {
	w, _ := viewportEditor(t, 1600)
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	pos := document.Position{Node: w.blocks[3].ID, Offset: 2}
	if err := w.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
		t.Fatal(err)
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	leaves := &w.projection.Leaves[0]
	if err := w.InsertText("中文"); err != nil {
		t.Fatal(err)
	}
	want := renderDocument(w.Document())
	if &w.projection.Leaves[0] != leaves || !reflect.DeepEqual(w.projection, want.Projection) ||
		!reflect.DeepEqual(w.blocks, want.Blocks) || w.textModel.Text() != want.Projection.Text {
		t.Fatal("incremental projection differs from a full rebuild")
	}
	if !w.layoutReady {
		t.Fatal("plain edit discarded the allocated viewport")
	}
	if !w.Undo() || w.Text() != renderDocument(w.Document()).Projection.Text {
		t.Fatal("undo after incremental projection lost the document")
	}
}

func TestNestedLeafProjectionMatchesFullRebuild(t *testing.T) {
	w, _ := viewportEditor(t, 200)
	list := document.Node{Kind: document.BulletList, Tight: true, Marker: '-', Children: []document.Node{
		{Kind: document.ListItem, Children: []document.Node{{
			Text:    "one " + document.ObjectText,
			Spans:   []document.Span{{Start: 0, End: 3, Bold: true}},
			Inlines: []document.Inline{{Offset: 4, Kind: document.ImageInline, Text: "alt", Source: "image.png"}},
		}}},
		{Kind: document.ListItem, Children: []document.Node{{Text: "two"}}},
	}}
	doc := mustDocument(t,
		document.Node{Kind: document.Quote, Children: []document.Node{list}},
		testTable(nil, []string{"H1", "H2"}, []string{"C1", "C2"}),
	)
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"one", "C1"} {
		var target document.Leaf
		for _, leaf := range w.projection.Leaves {
			if strings.HasPrefix(leaf.Node.Text, prefix) {
				target = leaf
				break
			}
		}
		if target.Node.ID == 0 {
			t.Fatal("missing nested leaf", prefix)
		}
		pos := document.Position{Node: target.Node.ID, Offset: 1}
		_ = w.SetSelection(document.Selection{Anchor: pos, Caret: pos})
		leaves := &w.projection.Leaves[0]
		if err := w.InsertText("Z"); err != nil {
			t.Fatal(err)
		}
		want := renderDocument(w.Document())
		if &w.projection.Leaves[0] != leaves || !reflect.DeepEqual(w.projection, want.Projection) ||
			!reflect.DeepEqual(w.blocks, want.Blocks) || w.textModel.Text() != want.Projection.Text {
			t.Fatal("nested incremental projection differs from full rebuild", prefix)
		}
	}
}

func TestTableRowsShareHeightIndexItems(t *testing.T) {
	w, _ := viewportEditor(t, 1)
	doc, err := document.New(document.Node{Kind: document.Table, Alignments: []document.Alignment{document.AlignLeft, document.AlignRight}, Children: []document.Node{
		{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "A", Header: true}, {Kind: document.TableCell, Text: "B", Header: true}}},
		{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "one"}, {Kind: document.TableCell, Text: "two"}}},
		{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "three"}, {Kind: document.TableCell, Text: "four"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.ensureLayout(w.Rect().Size)
	if len(w.rows) != 3 || w.blockRows[0] != w.blockRows[1] || w.blockRows[2] != w.blockRows[3] {
		t.Fatal("表格单元格被当作独立竖直项目")
	}
	for i := range w.rows {
		r := w.slots[2*i]
		if r.Y != w.slots[2*i+1].Y || r.Height != 36 || w.heights.At(r.Y+1-w.padding.Top) != i {
			t.Fatal("表格行高或定位错误", i, r)
		}
	}
	if w.blocks[2].TablePart != "" || w.blocks[4].TablePart != "alternate" {
		t.Fatal("可见区表格丢失正确条纹顺序")
	}
}

func TestEditorFillsScrollViewportWithoutAddingDocumentNodes(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.CodeBlock, Text: "code"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(w)
	scroll.Arrange(geometry.Rect(20, 30, 360, 500))
	if w.Rect() != geometry.Rect(0, 0, 360, 500) || w.ContentSize().Height >= 500 || w.scrollOffset != (geometry.Point{}) {
		t.Fatal("短文档应占满视口，内容尺寸仍独立", w.Rect(), w.ContentSize())
	}
	if !reflect.DeepEqual(w.Document(), doc) || w.Revision() != 0 || w.EditingState().CanUndo {
		t.Fatal("视口留白不应向模型补充空段落")
	}
	scroll.Arrange(geometry.Rect(20, 30, 260, 200))
	if w.Rect() != geometry.Rect(0, 0, 260, 200) || !reflect.DeepEqual(w.Document(), doc) {
		t.Fatal("窗口变化未更新编辑区域，或污染了模型", w.Rect())
	}
}

func TestScrolledHitAndSemanticRangeUseContentCoordinates(t *testing.T) {
	w := New()
	doc, _ := document.New(document.Node{Text: "first"}, document.Node{Text: "second"}, document.Node{Text: "third"})
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 200, 25))
	w.LayoutVisible(w.Rect().Size, geometry.Point{Y: 34})
	// 固定几何独立于原生字体，第二段起点位于内容 Y=34，视口 Y=0。
	for i := range w.caches {
		w.caches[i].geom = textedit.NewGeometry([]typography.TextLine{{Length: w.blocks[i].Len(), Height: 20}}, nil, w.blocks[i].Len(), 20)
		w.caches[i].height = 20
	}
	w.origins = []geometry.Point{{}, {Y: 34}, {Y: 68}}
	w.slots = []geometry.Rectangle{geometry.Rect(0, 0, 200, 20), geometry.Rect(0, 34, 200, 20), geometry.Rect(0, 68, 200, 20)}
	if got := w.visibleRange(); got != (textedit.Range{Start: 6, End: 12}) {
		t.Fatal("语义快照未定位实际可见正文", got)
	}
	w.selection = textedit.Selection{Anchor: 6, Caret: 12}
	// selectionContains 不触发重新排版，可用固定字簇精确核对滚动转换。
	w.caches[1].geom = textedit.NewGeometry([]typography.TextLine{{Length: 6, Height: 20, Width: 60}}, []typography.TextCluster{{Length: 6, Width: 60, Height: 20}}, 6, 20)
	if !w.selectionContains(geometry.Point{X: 10, Y: 5}) || w.selectionContains(geometry.Point{X: 10, Y: 24}) {
		t.Fatal("滚动后选区命中坐标错误")
	}
	// hitText 使用真实布局入口，点击滚动后的第二段顶部应命中第二段。
	w.ensureLayout(w.Rect().Size)
	w.LayoutVisible(w.Rect().Size, geometry.Point{Y: w.origins[1].Y})
	if got := w.hitText(geometry.Point{X: w.padding.Left, Y: 1}); got.Offset < 6 || got.Offset > 12 {
		t.Fatal("滚动后点击错段", got)
	}
}

func TestCodeNavigationUsesVisibleTerminalRows(t *testing.T) {
	w := New()
	w.blocks = []docBlock{{Kind: document.CodeBlock}}
	w.caches = []blockCache{{geom: textedit.NewGeometry([]typography.TextLine{{Length: 2, Height: 20}, {Start: 2, Y: 20, Height: 20}}, nil, 2, 20), textHeight: 40, height: 36}}
	if w.navigationLines(0) != 1 {
		t.Fatal("方向键不应被被动隐藏的源文件终止 LF 行困住")
	}
	w.caches[0].height = 56
	if w.navigationLines(0) != 2 {
		t.Fatal("显式进入的空行必须仍可导航")
	}
}

// 首次进入尾部才发现最后一段的真实高度；其它段落恰好等于估值，
// 排除上方阅读锚点变化顺带刷新滚动范围的情况。
type tailTypography struct {
	viewportTypography
	tailHeight float32
}
type tailLayout struct {
	viewportLayout
	height float32
}

func (c *tailTypography) NewTextLayout(s string, f typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	l, err := c.viewportTypography.NewTextLayout(s, f, width, height)
	if err != nil {
		return nil, err
	}
	h := pointLineHeight(f.Font.Size)
	if strings.Contains(s, "tail") {
		h = c.tailHeight
		if h == 0 {
			h = 500.25
		}
	}
	return &tailLayout{viewportLayout: *l.(*viewportLayout), height: h}, nil
}
func (l *tailLayout) MeasureSize() (float32, float32) { return 40, l.height }
func (l *tailLayout) MeasureMetrics() ([]typography.TextLine, []typography.TextCluster) {
	return []typography.TextLine{{Length: len(l.text), Height: l.height, Baseline: l.height - 4, Width: 40}}, nil
}

type measuredEditor struct {
	*Editor
	measurements int
}

func (w *measuredEditor) Measure(c layout.Constraint) layout.Measurement {
	w.measurements++
	return w.Editor.Measure(c)
}

func TestRefinementInvalidatesMeasurementWithoutMovingReader(t *testing.T) {
	w, c := New(), &tailTypography{}
	previous := gui.App
	gui.App = typographyApplication{context: c}
	t.Cleanup(func() { w.releaseAllLayouts(); gui.App = previous })
	nodes := make([]document.Node, 1600)
	for i := range nodes {
		nodes[i].Text = "row"
	}
	nodes[len(nodes)-1].Text = "tail"
	doc, err := document.New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	probe := &measuredEditor{Editor: w}
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(probe)
	size := geometry.Size{Width: 300, Height: 120}
	constraint := layout.Tight(size)
	scroll.Arrange(geometry.Rectangle{Size: size})
	scroll.Measure(constraint)
	count := probe.measurements
	scroll.Measure(constraint)
	if probe.measurements != count {
		t.Fatal("用例没有建立父级测量缓存")
	}
	// 进入尾部邻近区域，但仍离旧底部 40 DIP；只更新范围，不吸附到底。
	read := float32(math.Floor(float64(scroll.Snapshot().MaxScrollY))) - 40
	w.LayoutVisible(w.Rect().Size, geometry.Point{Y: read})
	if w.scrollOffset.Y != read {
		t.Fatal("中途阅读被强制跳到底部", read, w.scrollOffset)
	}
	scroll.Measure(constraint)
	if probe.measurements != count+1 {
		t.Fatal("测量完成但未通知父布局，导致父级继续复用旧测量")
	}
	count = probe.measurements
	w.LayoutVisible(w.Rect().Size, geometry.Point{Y: read})
	scroll.Measure(constraint)
	if probe.measurements != count {
		t.Fatal("稳定内容重复请求布局，无法收敛")
	}
}
func TestScrollToEstimatedBottomReachesMeasuredTail(t *testing.T) {
	for _, tail := range []document.Node{
		{Text: "tail paragraph"},
		{Kind: document.CodeBlock, Text: "tail code"},
		{Kind: document.Quote, Children: []document.Node{{Text: "tail quote"}}},
	} {
		t.Run(fmt.Sprint(tail.Kind), func(t *testing.T) {
			w, c := New(), &tailTypography{}
			previous := gui.App
			gui.App = typographyApplication{context: c}
			t.Cleanup(func() {
				w.releaseAllLayouts()
				gui.App = previous
				if c.live != 0 {
					t.Fatal("滚到底仍泄漏原生布局", c.live)
				}
			})
			nodes := make([]document.Node, 1600)
			for i := range nodes {
				nodes[i].Text = "row"
			}
			nodes[len(nodes)-1] = tail
			doc, err := document.New(nodes...)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.SetDocument(doc); err != nil {
				t.Fatal(err)
			}
			selected := w.Selection()
			scroll := gui.NewScrollView()
			scroll.SetDirection(gui.ScrollVertical)
			scroll.SetChild(w)
			scroll.Arrange(geometry.Rect(0, 0, 300, 120))
			estimated := scroll.Snapshot().MaxScrollY
			created := c.created
			scroll.SetScrollY(estimated)
			actual := w.ContentSize().Height - w.Rect().Height
			// The host rounds the extent up to keep a fractional end reachable.
			endOffset := float32(math.Ceil(float64(actual)))
			if actual <= estimated+400 {
				t.Fatal("用例没有在尾部发现额外高度", estimated, actual)
			}
			if got := scroll.Snapshot().MaxScrollY; got != endOffset || scroll.ScrollY() != endOffset {
				t.Fatalf("滚动条仍使用旧范围或丢失底部锚点：offset=%g max=%g actual=%g", scroll.ScrollY(), got, actual)
			}
			// 需要精确进入尾部的可见正文，不能只刷新比例但仍绘制旧偏移。
			if w.scrollOffset.Y != endOffset || w.visibleRange().End != w.textModel.Len() {
				t.Fatal("滚动范围已更新，但最后的正文仍未显示", w.scrollOffset, w.visibleRange())
			}
			if c.created-created > 100 || w.Selection() != selected || w.Revision() != 0 {
				t.Fatal("底部修正不得测量全文或修改文档、选区")
			}
			for range 3 {
				scroll.Arrange(scroll.Rect())
				if scroll.ScrollY() != endOffset || scroll.Snapshot().MaxScrollY != endOffset {
					t.Fatal("稳定布局后底部范围仍变化")
				}
			}
			// 已在底部时真实高度收缩，也应停在新的底部并保留正文末尾。
			c.tailHeight = 80.25
			scroll.Arrange(geometry.Rect(0, 0, 250, 120))
			endOffset = float32(math.Ceil(float64(w.ContentSize().Height) - float64(w.Rect().Height)))
			if scroll.ScrollY() != endOffset || w.visibleRange().End != w.textModel.Len() {
				t.Fatal("收缩后底部偏移或尾部正文不正确", scroll.ScrollY(), endOffset)
			}
		})
	}
}

func TestRevealPositionReachesFractionalContentEnd(t *testing.T) {
	if got := revealPosition(0, 100, 110.25, 10, 120.25); got != 21 {
		t.Fatalf("reveal stopped short of the fractional content edge: %g", got)
	}
}

// 父容器测量时的候选宽度和无限高度都不代表已分配视口，不得移动阅读位置。
func TestMeasurementDoesNotIssueViewportScrollRequests(t *testing.T) {
	w, _ := viewportEditor(t, 12)
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(w)
	scroll.Arrange(geometry.Rect(0, 0, 300, 120))
	scroll.SetScrollY(80)
	before := scroll.ScrollY()
	requests := 0
	w.ConnectScrollIntoView(func(geometry.Rectangle) { requests++ })
	for _, width := range []float32{320, 280, 300} {
		w.Measure(layout.Loose(geometry.Size{Width: width, Height: layout.Inf}))
		if requests != 0 || scroll.ScrollY() != before || w.bottomScrollPending {
			t.Fatal("候选尺寸测量改变了视口滚动", width, requests, scroll.ScrollY(), before)
		}
	}
}

// 一次输入会话中可能紧接着拖动滚动条；精测改变范围时不能只等下一帧布局。
func TestExtentRefinementRefreshesHostBeforeNextInput(t *testing.T) {
	w, c := New(), &tailTypography{}
	previous := gui.App
	gui.App = typographyApplication{context: c}
	t.Cleanup(func() { w.releaseAllLayouts(); gui.App = previous })
	nodes := make([]document.Node, 1600)
	for i := range nodes {
		nodes[i].Text = "row"
	}
	nodes[0].Text = "tail top"
	doc, err := document.New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	scroll := gui.NewScrollView()
	scroll.SetDirection(gui.ScrollVertical)
	scroll.SetChild(w)
	scroll.Arrange(geometry.Rect(0, 0, 300, 120))
	scroll.SetScrollY(1000)
	before := scroll.Snapshot().MaxScrollY
	c.tailHeight = 900.25
	w.caches[0].built = false
	scroll.SetScrollY(0)
	actual := w.ContentSize().Height - w.Rect().Height
	if actual <= before+300 {
		t.Fatal("用例没有精测出范围增长", before, actual)
	}
	if scroll.ScrollY() != 0 || scroll.Snapshot().MaxScrollY != float32(math.Ceil(float64(actual))) {
		t.Fatal("下一次输入仍会读取旧滚动范围", scroll.ScrollY(), scroll.Snapshot().MaxScrollY, actual)
	}
	scroll.SetScrollY(scroll.Snapshot().MaxScrollY)
	if w.visibleRange().End != w.textModel.Len() {
		t.Fatal("紧接着拖到底仍丢失正文末尾")
	}
}

func TestBottomAnchorSurvivesDeferredHostRequest(t *testing.T) {
	w, c := New(), &tailTypography{}
	previous := gui.App
	gui.App = typographyApplication{context: c}
	t.Cleanup(func() { w.releaseAllLayouts(); gui.App = previous })
	nodes := make([]document.Node, 1600)
	for i := range nodes {
		nodes[i].Text = "row"
	}
	nodes[len(nodes)-1].Text = "tail"
	doc, err := document.New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	size := geometry.Size{Width: 300, Height: 120}
	w.Arrange(geometry.Rectangle{Size: size})
	w.LayoutVisible(size, geometry.Point{})
	oldBottom := float32(math.Ceil(float64(w.ContentSize().Height) - float64(size.Height)))
	var requests []geometry.Rectangle
	w.ConnectScrollIntoView(func(r geometry.Rectangle) { requests = append(requests, r) })
	w.LayoutVisible(size, geometry.Point{Y: oldBottom})
	// 先用宿主新视口覆盖旧请求，再发布高度细化后的底部锚点。
	if len(requests) != 2 || requests[0].Y != oldBottom || requests[1].Y <= oldBottom+400 {
		t.Fatal("没有产生底部请求", requests)
	}
	// 宿主尚未消费请求，就再次进行测量／分配；最后一个请求会覆盖先前请求。
	// 用换宽触发第二批测量，不依赖机器速度或计时器碰巧超时。
	c.tailHeight = 800.25
	size.Width = 250
	w.Arrange(geometry.Rectangle{Size: size})
	w.LayoutVisible(size, geometry.Point{Y: oldBottom})
	end := float32(math.Ceil(float64(w.ContentSize().Height) - float64(size.Height)))
	if got := requests[len(requests)-1].Y; got != end {
		t.Fatalf("后一次请求覆盖了待完成的底部目标：got=%g want=%g", got, end)
	}
	w.LayoutVisible(size, geometry.Point{Y: end})
	if w.visibleRange().End != w.textModel.Len() || w.bottomScrollPending {
		t.Fatal("宿主消费最新请求后仍未显示末尾")
	}
	// 再产生一个尚未消费的目标，再主动滚离；必须取消底部意图。
	c.tailHeight = 900.25
	size.Width = 245
	w.Arrange(geometry.Rectangle{Size: size})
	w.LayoutVisible(size, geometry.Point{Y: end})
	if !w.bottomScrollPending {
		t.Fatal("用例没有产生尚未完成的底部请求")
	}
	requests = nil
	c.tailHeight = 1000.25
	size.Width = 240
	w.Arrange(geometry.Rectangle{Size: size})
	w.LayoutVisible(size, geometry.Point{Y: oldBottom - 40})
	// 范围变化可以重申当前视口以同步宿主，但不能请求旧的底部目标。
	for _, request := range requests {
		if request.Y != oldBottom-40 || request.Height != size.Height {
			t.Fatal("主动滚离后仍请求恢复底部", request, oldBottom-40)
		}
	}
	if w.scrollOffset.Y != oldBottom-40 || w.bottomScrollPending {
		t.Fatal("主动滚离后仍被拉回底部", requests, w.scrollOffset)
	}
}

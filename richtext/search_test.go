package richtext

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
	"github.com/golang-gui/goui/theme/basic"
)

func searchEditor(t *testing.T, nodes ...document.Node) *Editor {
	t.Helper()
	doc, err := document.New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	return w
}
func finishSearch(t *testing.T, w *Editor) {
	t.Helper()
	for step := 0; w.SearchState().Searching && step < 10000; step++ {
		w.advanceSearch()
	}
	if w.SearchState().Searching {
		t.Fatal("查找没有收敛")
	}
}

// 固定 byte 预期独立于匹配实现；大小写折叠不能修改原文位置或格式。
func TestSearchUnicodeAndLiteralRanges(t *testing.T) {
	for _, tc := range []struct {
		text, query string
		matchCase   bool
		want        []textedit.Range
	}{
		{"世界 世界", "世界", false, []textedit.Range{{Start: 0, End: 6}, {Start: 7, End: 13}}},
		{"K K k", "k", false, []textedit.Range{{Start: 0, End: 1}, {Start: 2, End: 5}, {Start: 6, End: 7}}},
		{"Σ σ ς", "σ", false, []textedit.Range{{Start: 0, End: 2}, {Start: 3, End: 5}, {Start: 6, End: 8}}},
		{"Hello hello", "hello", true, []textedit.Range{{Start: 6, End: 11}}},
		{"aaaaa", "aa", false, []textedit.Range{{Start: 0, End: 2}, {Start: 2, End: 4}}},
		{"a.*b aXXb", ".*", false, []textedit.Range{{Start: 1, End: 3}}},
		{"e\u0301 é", "é", false, []textedit.Range{{Start: 4, End: 6}}},
		{"a\ufffcb", "a\ufffcb", false, []textedit.Range{{Start: 0, End: 5}}},
	} {
		w := searchEditor(t, document.Node{Text: tc.text})
		before, rev := w.Document(), w.Revision()
		if err := w.SetSearchQuery(SearchQuery{Text: tc.query, MatchCase: tc.matchCase}); err != nil {
			t.Fatal(err)
		}
		finishSearch(t, w)
		if !reflect.DeepEqual(w.search.matches, tc.want) {
			t.Fatalf("%q/%q: %v want %v", tc.text, tc.query, w.search.matches, tc.want)
		}
		if !reflect.DeepEqual(w.Document(), before) || w.Revision() != rev || w.EditingState().CanUndo {
			t.Fatal("查找修改了正文或历史")
		}
	}
}

func TestSearchRichTextBoundariesAndBreaks(t *testing.T) {
	w := searchEditor(t,
		document.Node{Text: "hello\nworld", Spans: []document.Span{{Start: 0, End: 5, Bold: true}}},
		document.Node{Text: "hello\nworld", HardBreaks: []int{5}},
		document.Node{Kind: document.CodeBlock, Text: "hello\nworld"},
		document.Node{Text: "left" + document.ObjectText + "right", Inlines: []document.Inline{{Offset: 4, Kind: document.ImageInline, Source: "image.png", Text: "hidden"}}},
		document.Node{Text: "split"},
		document.Node{Text: "word"},
	)
	for _, tc := range []struct {
		query string
		count int
	}{
		{"hello world", 1}, {"hello\nworld", 2}, {"lo", 3}, {"leftright", 0}, {"hidden", 0}, {"split\nword", 0},
	} {
		if err := w.SetSearchQuery(SearchQuery{Text: tc.query}); err != nil {
			t.Fatal(err)
		}
		finishSearch(t, w)
		if got := w.SearchState().Count; got != tc.count {
			t.Fatalf("%q: %d want %d", tc.query, got, tc.count)
		}
	}
}

func TestSearchNavigationClearReadonlyAndInvalidation(t *testing.T) {
	w := searchEditor(t, document.Node{Text: "one one one"})
	w.SetReadOnly(true)
	if err := w.SetSearchQuery(SearchQuery{Text: "one"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if s := w.SearchState(); s.Current != 1 || s.Count != 3 {
		t.Fatal(s)
	}
	if !w.FindPrevious() || w.SearchState().Current != 3 || !w.FindNext() || w.SearchState().Current != 1 {
		t.Fatal("回绕失败", w.SearchState())
	}
	if !w.FindNext() || w.SearchState().Current != 2 {
		t.Fatal("下一处失败")
	}
	w.SetReadOnly(false)
	if err := w.InsertText("changed"); err != nil {
		t.Fatal(err)
	}
	if len(w.search.matches) != 0 {
		t.Fatal("编辑后保留了旧结果")
	}
	finishSearch(t, w)
	if w.SearchState().Count != 2 || w.SearchState().Current != 0 {
		t.Fatal("编辑后计数或光标被旧匹配覆盖", w.SearchState())
	}
	if !w.Undo() {
		t.Fatal("撤销失败")
	}
	finishSearch(t, w)
	if w.SearchState().Count != 3 {
		t.Fatal("撤销后结果未恢复")
	}
	if err := w.SetSearchQuery(SearchQuery{Text: string([]byte{0xff})}); err == nil {
		t.Fatal("接受非法 UTF-8")
	}
	if w.SearchState().Query.Text != "one" {
		t.Fatal("错误查询覆盖了正常查询")
	}
	if err := w.SetSearchQuery(SearchQuery{}); err != nil {
		t.Fatal(err)
	}
	if w.search != nil || w.SearchState() != (SearchState{}) || w.FindNext() || w.FindPrevious() {
		t.Fatal("关闭后仍有查找状态")
	}
}

func TestSearchBudgetIsolationAndReentrantCallbacks(t *testing.T) {
	a := searchEditor(t, document.Node{Text: strings.Repeat("a", 200000) + "target"})
	b := searchEditor(t, document.Node{Text: "target target"})
	if err := a.SetSearchQuery(SearchQuery{Text: "target"}); err != nil {
		t.Fatal(err)
	}
	if !a.SearchState().Searching || a.search.offset > 32768 {
		t.Fatal("首次扫描没有遵守预算", a.SearchState(), a.search.offset)
	}
	if err := b.SetSearchQuery(SearchQuery{Text: "target"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, a)
	finishSearch(t, b)
	if a.SearchState().Count != 1 || b.SearchState().Count != 2 {
		t.Fatal("视图之间污染")
	}
	a.ConnectSearchChanged(func() {
		if a.SearchState().Query.Text == "missing" {
			_ = a.SetSearchQuery(SearchQuery{})
		}
	})
	if err := a.SetSearchQuery(SearchQuery{Text: "missing"}); err != nil {
		t.Fatal(err)
	}
	if a.search != nil {
		t.Fatal("回调清除查询后发布了旧结果")
	}
	c := searchEditor(t, document.Node{Text: "one"})
	replacement, err := document.New(document.Node{Text: "replacement"})
	if err != nil {
		t.Fatal(err)
	}
	c.ConnectSelection(func(document.Selection) {
		if err := c.SetDocument(replacement); err != nil {
			t.Fatal(err)
		}
	})
	if err := c.SetSearchQuery(SearchQuery{Text: "one"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, c)
	if c.Text() != "replacement" || c.SearchState().Count != 0 || c.search.model != c.model {
		t.Fatal("回调重载后发布了旧结果")
	}
}

type searchPainter struct {
	gui.Painter
	fills, borders []geometry.Rectangle
}

type searchPaintApplication struct{ typographyApplication }

func (searchPaintApplication) StyleSheet() style.StyleSheet { return basic.Sheet() }

func (p *searchPainter) FillRect(r geometry.Rectangle, _ graphics.Brush) {
	p.fills = append(p.fills, r)
}
func (p *searchPainter) DrawRect(r geometry.Rectangle, _ float32, _ graphics.Brush) {
	p.borders = append(p.borders, r)
}

func TestSearchDecorationsUseSelectionGeometry(t *testing.T) {
	w, context := viewportEditor(t, 3)
	gui.App = searchPaintApplication{typographyApplication{context: context}}
	if err := w.SetSearchQuery(SearchQuery{Text: "paragraph"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	w.Arrange(geometry.Rect(0, 0, 300, 120))
	// 原有视口替身只提供块尺寸；搜索几何用固定的逐字 cluster，独立预期为每字 8 DIP。
	for i := range w.caches {
		c := &w.caches[i]
		var clusters []typography.TextCluster
		for j := range c.text {
			clusters = append(clusters, typography.TextCluster{Start: j, Length: 1, X: float32(j) * 8, Width: 8, Height: 24})
		}
		c.geom = textGeometry(c.text, []typography.TextLine{{Length: len(c.text), Width: float32(len(c.text)) * 8, Height: 24, Baseline: 20}}, clusters, 24)
	}
	p := &searchPainter{}
	w.paintSearch(p, false)
	w.paintSearch(p, true)
	if len(p.fills) == 0 || len(p.borders) == 0 {
		t.Fatal("搜索装饰未绘制", p.fills, p.borders)
	}
	if p.fills[0] != geometry.Rect(8, 8, 72, 24) || p.borders[0] != p.fills[0] {
		t.Fatal("高亮未覆盖明确的匹配字形区域", p.fills, p.borders)
	}
	for _, r := range append(p.fills, p.borders...) {
		if r.Width <= 0 || r.Height <= 0 {
			t.Fatal("搜索装饰不是有效选择范围", r)
		}
	}
	_ = w.SetSearchQuery(SearchQuery{})
	p = &searchPainter{}
	w.paintSearch(p, false)
	w.paintSearch(p, true)
	if len(p.fills)+len(p.borders) != 0 {
		t.Fatal("清除查询后仍绘制装饰")
	}
}

func TestWholeWordSearchUnicodeBoundaries(t *testing.T) {
	for _, tc := range []struct {
		text, query string
		matchCase   bool
		starts      []int
	}{
		{"cat CAT catalog cat_cat cat2 cat", "cat", false, []int{0, 4, 29}},
		{"cat CAT catalog cat_cat cat2 cat", "cat", true, []int{0, 29}},
		{"(cat),cat-cat!", "cat", false, []int{1, 6, 10}},
		{"2cat cat٢ cat_ _cat", "cat", false, nil},
		{"猫 猫咪 猫", "猫", false, []int{0, 11}},
		{"e\u0301 e é", "e", false, []int{4}},
		{"e\u0301 e", "e\u0301", false, []int{0}},
		{"K K kx", "k", false, []int{0, 2}},
		{"Σ σ ς σς", "σ", false, []int{0, 3, 6}},
		// The first full candidate fails its left boundary; the overlapping one is valid.
		{"xa a a", "a a", false, []int{3}},
		{"cat.cat", ".", false, nil},
		{" . ", ".", false, []int{1}},
	} {
		w := searchEditor(t, document.Node{Text: tc.text})
		before := w.Document()
		if err := w.SetSearchQuery(SearchQuery{Text: tc.query, MatchCase: tc.matchCase, WholeWord: true}); err != nil {
			t.Fatal(err)
		}
		finishSearch(t, w)
		var starts []int
		for _, m := range w.search.matches {
			starts = append(starts, m.Start)
		}
		if !reflect.DeepEqual(starts, tc.starts) {
			t.Fatalf("%q / %q: %v want %v", tc.text, tc.query, starts, tc.starts)
		}
		if w.Revision() != 0 || w.EditingState().CanUndo || !reflect.DeepEqual(before, w.Document()) {
			t.Fatal("whole word search changed content")
		}
	}
}

func TestWholeWordSearchRichBoundariesAndBudget(t *testing.T) {
	w := searchEditor(t, document.Node{Text: "cat", Spans: []document.Span{{Start: 0, End: 1, Bold: true}}}, document.Node{Text: "cat" + document.ObjectText + "cat", Inlines: []document.Inline{{Offset: 3, Source: "cat.png"}}}, document.Node{Text: "cat\ncat"}, document.Node{Kind: document.CodeBlock, Text: "cat\ncat"})
	if err := w.SetSearchQuery(SearchQuery{Text: "cat", WholeWord: true}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if w.SearchState().Count != 7 {
		t.Fatal(w.SearchState())
	}
	if !w.FindPrevious() || w.SearchState().Current != 7 || !w.FindNext() || w.SearchState().Current != 1 {
		t.Fatal("whole word wrapping")
	}
	if err := w.InsertText("catalog"); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if w.SearchState().Count != 6 {
		t.Fatal("edit retained partial word")
	}
	w.Undo()
	finishSearch(t, w)
	if w.SearchState().Count != 7 {
		t.Fatal("undo failed to refresh search")
	}
	w = searchEditor(t, document.Node{Text: strings.Repeat("x", 32766) + " cat catalog cat"})
	if err := w.SetSearchQuery(SearchQuery{Text: "cat", WholeWord: true}); err != nil {
		t.Fatal(err)
	}
	if !w.SearchState().Searching || w.search.offset > 32768 {
		t.Fatal("scan exceeded event budget")
	}
	finishSearch(t, w)
	if w.SearchState().Count != 2 {
		t.Fatal("match spanning scan slice lost", w.SearchState())
	}
	// Toggling the boundary option invalidates previous matches without touching history.
	if err := w.SetSearchQuery(SearchQuery{Text: "cat"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if w.SearchState().Count != 3 {
		t.Fatal("option toggle retained stale results")
	}
}

func TestSearchReplaceAllPreservesMarksObjectsAndOneHistoryStep(t *testing.T) {
	w := searchEditor(t,
		document.Node{Text: "Alpha Alpha Alpha", Spans: []document.Span{
			{Start: 6, End: 11, Bold: true},
			{Start: 12, End: 17, Link: "/keep", LinkTitle: "title", Foreground: document.Color(color.NRGBA{R: 255, A: 255})},
		}},
		document.Node{Text: "Alpha" + document.ObjectText + "Alpha", Inlines: []document.Inline{{Offset: 5, Kind: document.ImageInline, Source: "keep.png", Text: "Alpha"}}},
		document.Node{Kind: document.Table, Alignments: []document.Alignment{document.AlignDefault}, Children: []document.Node{{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "Alpha", Header: true}}}}},
		document.Node{Kind: document.CodeBlock, Text: "Alpha"},
	)
	if err := w.SetSearchQuery(SearchQuery{Text: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	before, selection := w.Document(), w.Selection()
	count, err := w.ReplaceAll("New *x*")
	if err != nil || count != 7 {
		t.Fatal(count, err)
	}
	after := w.Document()
	n := after.Children[0]
	if n.Text != "New *x* New *x* New *x*" || !document.HasAttr(n.Spans, 8, 15, document.AttrBold) || !document.HasAttr(n.Spans, 16, 23, document.AttrLink) {
		t.Fatal(n)
	}
	fg, _ := document.ColorAt(n.Spans, 16)
	if !fg.Set || after.Children[1].Inlines[0].Source != "keep.png" || after.Children[1].Inlines[0].Text != "Alpha" || after.Children[2].Kind != document.Table || after.Children[3].Kind != document.CodeBlock {
		t.Fatal("replacement changed objects, grid, code or colors", after)
	}
	if !w.Undo() || w.EditingState().CanUndo || !reflect.DeepEqual(w.Document(), before) || w.Selection() != selection || !w.Redo() || !reflect.DeepEqual(w.Document(), after) {
		t.Fatal("replace-all history")
	}
}

func TestSearchReplacementBoundariesAndSingleMatch(t *testing.T) {
	w := searchEditor(t, document.Node{Text: "Alpha\nBeta"}, document.Node{Text: "AlphaBeta", Spans: []document.Span{{Start: 3, End: 7, Bold: true}}})
	if err := w.SetSearchQuery(SearchQuery{Text: "Alpha Beta"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if ok, err := w.ReplaceCurrent("New"); !ok || err != nil || w.Document().Children[0].Text != "New" {
		t.Fatal(ok, err, w.Document())
	}
	if err := w.SetSearchQuery(SearchQuery{Text: "AlphaBeta"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if ok, err := w.ReplaceCurrent("Longer"); !ok || err != nil || w.Document().Children[1].Text != "Longer" || len(w.Document().Children[1].Spans) != 0 {
		t.Fatal(ok, err, w.Document())
	}
	w.SetReadOnly(true)
	if err := w.SetSearchQuery(SearchQuery{Text: "Longer"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	before := w.Document()
	if _, err := w.ReplaceAll("Bad"); err == nil || !reflect.DeepEqual(w.Document(), before) {
		t.Fatal("readonly replace changed content")
	}
}

func TestSearchReplaceRetainsWholeTransparentWrapper(t *testing.T) {
	w := searchEditor(t, document.Node{Text: "Alpha Alpha", Spans: []document.Span{{Start: 0, End: 5, RawHTMLOpen: `<time datetime="2026">`, RawHTMLClose: "</time>"}}})
	if err := w.SetSearchQuery(SearchQuery{Text: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if n, err := w.ReplaceAll("New"); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	n := w.Document().Children[0]
	if n.Text != "New New" || len(n.Spans) != 1 || n.Spans[0].Start != 0 || n.Spans[0].End != 3 || !strings.Contains(n.Spans[0].RawHTMLOpen, "datetime") {
		t.Fatal(n)
	}
}

func TestReplaceCurrentAdvancesAndAllDoesNotReprocessInsertedText(t *testing.T) {
	w := searchEditor(t, document.Node{Text: "Alpha Alpha"})
	if err := w.SetSearchQuery(SearchQuery{Text: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if ok, err := w.ReplaceCurrent("New"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	finishSearch(t, w)
	if w.SearchState().Count != 1 || w.SearchState().Current != 1 {
		t.Fatal("replacement did not select next match", w.SearchState())
	}
	if ok, err := w.ReplaceCurrent("New"); !ok || err != nil || w.Text() != "New New" {
		t.Fatal(ok, err, w.Text())
	}
	w = searchEditor(t, document.Node{Text: strings.Repeat("a ", 15000)})
	if err := w.SetSearchQuery(SearchQuery{Text: "a"}); err != nil {
		t.Fatal(err)
	}
	finishSearch(t, w)
	if n, err := w.ReplaceAll("aa"); n != 15000 || err != nil || w.Text() != strings.Repeat("aa ", 15000) {
		t.Fatal(n, err)
	}
	if !w.Undo() || w.EditingState().CanUndo || w.Text() != strings.Repeat("a ", 15000) {
		t.Fatal("dense replace-all history")
	}
}

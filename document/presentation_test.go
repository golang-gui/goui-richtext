package document

import (
	"image/color"
	"reflect"
	"testing"
)

func TestAlignmentSplitConversionAndUndo(t *testing.T) {
	d, err := New(Node{Kind: Heading, Level: 1, Text: "center", Alignment: AlignCenter})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := NewEditor(d)
	p := Position{Node: d.Children[0].ID, Offset: 3}
	if err = e.SetSelection(Selection{p, p}); err != nil {
		t.Fatal(err)
	}
	if err = e.Split(); err != nil {
		t.Fatal(err)
	}
	a, b := e.Document().Children[0], e.Document().Children[1]
	if a.Text != "cen" || b.Text != "ter" || a.Alignment != AlignCenter || b.Alignment != AlignDefault || b.Kind != Heading || b.Level != 1 {
		t.Fatal(e.Document())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) {
		t.Fatal("split undo lost alignment")
	}
	if err = e.SetBlock(CodeBlock, 0); err != nil {
		t.Fatal(err)
	}
	if e.Document().Children[0].Alignment != AlignDefault || !e.Undo() || !reflect.DeepEqual(e.Document(), d) {
		t.Fatal("block conversion/undo lost alignment")
	}
}

func TestPresentationMetadataValidation(t *testing.T) {
	for _, n := range []Node{{Alignment: AlignRight + 1}, {Kind: CodeBlock, Alignment: AlignCenter}, {Text: ObjectText, Inlines: []Inline{{Width: -1}}}, {Text: ObjectText, Inlines: []Inline{{Height: 1 << 21}}}, {Text: ObjectText, Inlines: []Inline{{Kind: LinkInline, Width: 10}}}} {
		if _, err := New(n); err == nil {
			t.Fatal("invalid presentation accepted", n)
		}
	}
}

// 段落命令采用半开选区，失败必须保持所有内容与历史。
func TestParagraphAlignmentCommand(t *testing.T) {
	d, _ := New(Node{Text: "one"}, Node{Kind: Heading, Level: 2, Text: "two"}, Node{Kind: CodeBlock, Text: "code"})
	e, _ := NewEditor(d)
	sel := Selection{Position{d.Children[0].ID, 1}, Position{d.Children[1].ID, 0}}
	if err := e.SetSelection(sel); err != nil {
		t.Fatal(err)
	}
	if err := e.SetParagraphAlignment(AlignRight); err != nil {
		t.Fatal(err)
	}
	got := e.Document()
	if got.Children[0].Alignment != AlignRight || got.Children[1].Alignment != AlignDefault || e.Selection() != sel {
		t.Fatal(got, e.Selection())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) || !e.Redo() {
		t.Fatal("history")
	}
	sel.Caret.Offset = 2
	_ = e.SetSelection(sel)
	if !e.State().AlignmentMixed || !e.State().CanAlign {
		t.Fatal(e.State())
	}
	if err := e.SetParagraphAlignment(AlignCenter); err != nil {
		t.Fatal(err)
	}
	if e.State().AlignmentMixed || e.State().Alignment != AlignCenter {
		t.Fatal(e.State())
	}
	before := e.Document()
	rev := e.Revision()
	sel.Caret = Position{d.Children[2].ID, 1}
	_ = e.SetSelection(sel)
	if e.State().CanAlign || e.SetParagraphAlignment(AlignLeft) == nil || e.Revision() != rev || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("non-prose mutation")
	}
	if e.SetParagraphAlignment(Alignment(255)) == nil {
		t.Fatal("invalid alignment")
	}
}

func TestClearNonLeftParagraphAlignmentKeepsExistingLeftAndHistory(t *testing.T) {
	d, err := New(
		Node{Text: "default"},
		Node{Text: "left", Alignment: AlignLeft},
		Node{Kind: Heading, Level: 2, Text: "center", Alignment: AlignCenter},
		Node{Text: "right", Alignment: AlignRight, Spans: []Span{{Start: 0, End: 5, Bold: true}}},
		Node{Kind: CodeBlock, Text: "code"},
	)
	must(t, err)
	e, err := NewEditor(d)
	must(t, err)
	sel := Selection{Position{d.Children[0].ID, 0}, Position{d.Children[3].ID, 5}}
	must(t, e.SetSelection(sel))
	must(t, e.ClearNonLeftParagraphAlignment())
	want := d.Clone()
	want.Children[2].Alignment, want.Children[3].Alignment = AlignDefault, AlignDefault
	if !reflect.DeepEqual(e.Document(), want) || e.Selection() != sel {
		t.Fatal("left alignment changed unrelated properties or selection", e.Document(), e.Selection())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) || !e.Redo() || !reflect.DeepEqual(e.Document(), want) {
		t.Fatal("left alignment was not one undoable edit")
	}
	rev := e.Revision()
	must(t, e.ClearNonLeftParagraphAlignment())
	if e.Revision() != rev {
		t.Fatal("repeating visual left created a revision")
	}
	sel.Caret = Position{d.Children[4].ID, 1}
	must(t, e.SetSelection(sel))
	if e.ClearNonLeftParagraphAlignment() == nil || e.Revision() != rev || !reflect.DeepEqual(e.Document(), want) {
		t.Fatal("an unavailable mixed selection was partially changed")
	}
}

func TestAlignmentStateDistinguishesDefaultAndExplicitLeft(t *testing.T) {
	e := editorFor(t, Node{Text: "default"}, Node{Kind: Heading, Level: 2, Text: "left", Alignment: AlignLeft}, Node{Text: "center", Alignment: AlignCenter}, Node{Text: "right", Alignment: AlignRight})
	p := e.Projection()
	selectRange := func(first, last int) {
		t.Helper()
		must(t, e.SetSelection(Selection{Anchor: Position{Node: p.Leaves[first].Node.ID}, Caret: Position{Node: p.Leaves[last].Node.ID, Offset: len(p.Leaves[last].Node.Text)}}))
	}
	selectRange(0, 0)
	if s := e.State(); !s.AlignmentDefaultOrLeft || s.AlignmentMixed || s.Alignment != AlignDefault {
		t.Fatal("default alignment lost its identity", s)
	}
	selectRange(0, 1)
	if s := e.State(); !s.AlignmentDefaultOrLeft || !s.AlignmentMixed {
		t.Fatal("default and explicit left are not visually equivalent", s)
	}
	selectRange(1, 2)
	if s := e.State(); s.AlignmentDefaultOrLeft || !s.AlignmentMixed {
		t.Fatal("different visible alignments were treated as left", s)
	}
	selectRange(2, 2)
	if s := e.State(); s.AlignmentDefaultOrLeft || s.AlignmentMixed || s.Alignment != AlignCenter {
		t.Fatal("center alignment state changed", s)
	}
	selectRange(3, 3)
	if s := e.State(); s.AlignmentDefaultOrLeft || s.AlignmentMixed || s.Alignment != AlignRight {
		t.Fatal("right alignment state changed", s)
	}
	code := editorFor(t, Node{Kind: CodeBlock, Text: "code"})
	if s := code.State(); s.CanAlign || s.AlignmentDefaultOrLeft {
		t.Fatal("code block advertised an active paragraph alignment", s)
	}
}

// 颜色覆盖不应删掉链接或粗体，空选区格式不应建立内容历史。
func TestTextColorsHistoryAndTyping(t *testing.T) {
	red := Color(color.NRGBA{R: 200, A: 255})
	blue := Color(color.NRGBA{B: 210, A: 255})
	yellow := Color(color.NRGBA{R: 255, G: 240, A: 255})
	d, _ := New(Node{Text: "中文abcd", Spans: []Span{{Start: 0, End: 10, Bold: true, Link: "https://example.test"}}})
	e, _ := NewEditor(d)
	id := d.Children[0].ID
	sel := func(a, b int) {
		t.Helper()
		if err := e.SetSelection(Selection{Position{id, a}, Position{id, b}}); err != nil {
			t.Fatal(err)
		}
	}
	sel(0, 10)
	if err := e.SetTextColor(red); err != nil {
		t.Fatal(err)
	}
	if err := e.SetTextBackgroundColor(yellow); err != nil {
		t.Fatal(err)
	}
	sel(3, 8)
	if err := e.SetTextColor(blue); err != nil {
		t.Fatal(err)
	}
	n := e.Document().Children[0]
	for _, tc := range []struct {
		at   int
		want TextColor
	}{{0, red}, {3, blue}, {7, blue}, {8, red}} {
		fg, bg := ColorAt(n.Spans, tc.at)
		if fg != tc.want || bg != yellow {
			t.Fatal(tc, fg, bg)
		}
	}
	if !HasAttr(n.Spans, 0, 10, AttrBold) || !HasAttr(n.Spans, 0, 10, AttrLink) {
		t.Fatal("format lost")
	}
	sel(0, 10)
	if !e.State().ForegroundMixed || e.State().BackgroundMixed {
		t.Fatal(e.State())
	}
	if err := e.SetTextColor(TextColor{}); err != nil {
		t.Fatal(err)
	}
	if e.State().Foreground.Set || e.State().ForegroundMixed || e.State().Background != yellow {
		t.Fatal(e.State())
	}
	if !e.Undo() {
		t.Fatal("clear undo")
	}
	sel(3, 8)
	if e.State().Foreground != blue {
		t.Fatal("undo lost color")
	}
	sel(10, 10)
	rev := e.Revision()
	if err := e.SetTextColor(blue); err != nil {
		t.Fatal(err)
	}
	if e.Revision() != rev || e.State().Foreground != blue {
		t.Fatal("pending color changed content")
	}
	if err := e.InsertText("new", false); err != nil {
		t.Fatal(err)
	}
	fg, bg := ColorAt(e.Document().Children[0].Spans, 10)
	if fg != blue || bg != yellow {
		t.Fatal("typing lost colors", fg, bg)
	}
	if !e.Undo() || e.State().Foreground != blue {
		t.Fatal("typing undo lost pending marks")
	}
}
func TestConflictingTextColorsRejected(t *testing.T) {
	a, b := Color(color.NRGBA{R: 255, A: 255}), Color(color.NRGBA{B: 255, A: 255})
	if _, err := New(Node{Text: "abc", Spans: []Span{{Start: 0, End: 2, Foreground: a}, {Start: 1, End: 3, Foreground: b}}}); err == nil {
		t.Fatal("ambiguous color accepted")
	}
}

// 跨段全选替换也必须保留输入颜色，不能因整文档替换快路径丢失。
func TestColorWholeDocumentReplacement(t *testing.T) {
	c := Color(color.NRGBA{R: 120, A: 255})
	d, _ := New(Node{Text: "first"}, Node{Text: "last", Spans: []Span{{Start: 0, End: 4, Foreground: c}}})
	e, _ := NewEditor(d)
	_ = e.SetSelection(Selection{Position{d.Children[0].ID, 0}, Position{d.Children[1].ID, 4}})
	if err := e.InsertText("new", false); err != nil {
		t.Fatal(err)
	}
	fg, _ := ColorAt(e.Document().Children[0].Spans, 0)
	if fg != c {
		t.Fatal("replacement lost input color", fg)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) {
		t.Fatal("replacement undo")
	}
}

// 新段落恢复默认对齐；原段落、行内格式及撤销重做保持完整。
func TestNewParagraphResetsAlignment(t *testing.T) {
	for _, alignment := range []Alignment{AlignCenter, AlignRight, AlignLeft} {
		for _, offset := range []int{0, 2, 4} {
			e := editorFor(t, Node{Text: "text", Alignment: alignment, Spans: []Span{{Start: 0, End: 4, Bold: true}}})
			selectLeaf(t, e, 0, offset, offset)
			before := e.Document()
			must(t, e.Split())
			after := e.Document()
			if after.Children[0].Alignment != alignment || after.Children[1].Alignment != AlignDefault || e.State().Alignment != AlignDefault {
				t.Fatal("新段落继承了对齐", after)
			}
			if after.Children[0].Text+after.Children[1].Text != "text" {
				t.Fatal("分段丢失内容")
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
				t.Fatal("撤销没有恢复原段落")
			}
			if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("重做没有恢复默认对齐")
			}
		}
	}
}

func TestNewListItemResetsAlignmentWithoutChangingOldItem(t *testing.T) {
	e := editorFor(t, Node{Kind: BulletList, Children: []Node{{Kind: ListItem, Children: []Node{{Text: "item", Alignment: AlignRight}}}}})
	selectLeaf(t, e, 0, 2, 2)
	before := e.Document()
	must(t, e.Split())
	items := e.Document().Children[0].Children
	if len(items) != 2 || items[0].Children[0].Alignment != AlignRight || items[1].Children[0].Alignment != AlignDefault {
		t.Fatal("新列表项继承了对齐", items)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("撤销列表分段丢失属性")
	}
}

func TestStructuralSplitPreservesExistingAlignment(t *testing.T) {
	for _, insert := range []func(*Editor) error{func(e *Editor) error { return e.InsertTable(2, 2) }, func(e *Editor) error { return e.InsertRule() }} {
		e := editorFor(t, Node{Text: "abcd", Alignment: AlignRight})
		selectLeaf(t, e, 0, 2, 2)
		must(t, insert(e))
		children := e.Document().Children
		if children[0].Text != "ab" || children[len(children)-1].Text != "cd" || children[0].Alignment != AlignRight || children[len(children)-1].Alignment != AlignRight {
			t.Fatal("插入结构意外重置已有内容的对齐", children)
		}
	}
}

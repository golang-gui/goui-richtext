package document

import (
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestInvalidInlineRangesAreRejected(t *testing.T) {
	for _, offset := range []int{-1, 1, 3, math.MaxInt} {
		if _, err := New(Node{Kind: Paragraph, Text: ObjectText, Inlines: []Inline{{Offset: offset, Source: "x"}}}); err == nil {
			t.Fatalf("invalid inline offset %d accepted", offset)
		}
	}
	if _, err := New(Node{Kind: Paragraph, Text: ObjectText, Inlines: []Inline{{Source: "x"}}, Spans: []Span{{Start: 0, End: len(ObjectText), Code: true}}}); err == nil {
		t.Fatal("inline code on an object accepted")
	}
}

func TestInlineObjectsFollowEditsSplitsAndHistory(t *testing.T) {
	d, _ := New(Node{Kind: Paragraph, Text: "ab" + ObjectText + "cd", Inlines: []Inline{{Offset: 2, Source: "a.png", Text: "alt", Title: "title"}}})
	e, _ := NewEditor(d)
	id := e.Projection().Leaves[0].Node.ID
	selectAt := func(at int) {
		t.Helper()
		if err := e.SetSelection(Selection{Position{id, at}, Position{id, at}}); err != nil {
			t.Fatal(err)
		}
	}
	selectAt(1)
	if err := e.InsertText("中", false); err != nil {
		t.Fatal(err)
	}
	n := e.Document().Children[0]
	if n.Inlines[0].Offset != 5 {
		t.Fatal("insertion lost image range", n)
	}
	before := e.Document()
	selectAt(5)
	if err := e.Split(); err != nil {
		t.Fatal(err)
	}
	after := e.Document()
	if len(after.Children) != 2 || len(after.Children[0].Inlines) != 0 || after.Children[1].Inlines[0].Offset != 0 {
		t.Fatal("split lost object", after)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("split history lost metadata")
	}
	selectAt(5 + len(ObjectText))
	if err := e.Delete(false); err != nil {
		t.Fatal(err)
	}
	if len(e.Document().Children[0].Inlines) != 0 || e.Document().Children[0].Text != "a中bcd" {
		t.Fatal("image deletion left metadata", e.Document())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("deletion history lost object")
	}
	selectAt(5)
	if err := e.UpdateInline(id, 5, Inline{Source: "b.png", Text: "new"}); err != nil {
		t.Fatal(err)
	}
	if in, ok := e.InlineAt(e.Selection().Caret); !ok || in.Source != "b.png" {
		t.Fatal(in, ok)
	}
	before = e.Document()
	rev := e.Revision()
	if err := e.UpdateInline(id, 99, Inline{}); !errors.Is(err, ErrUnavailable) || e.Revision() != rev || !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("stale image update mutated document", err)
	}
}
func TestInlineCopyCodeMarksAndSnapshotIsolation(t *testing.T) {
	d, _ := New(Node{Kind: Paragraph, Text: "A" + ObjectText + "Z", Inlines: []Inline{{Offset: 1, Source: "a.png", Text: "alt"}}})
	e, _ := NewEditor(d)
	p := e.Projection()
	if p.PlainText(0, len(p.Text)) != "AaltZ" {
		t.Fatal("copy exposed object marker")
	}
	if err := e.SetSelection(Selection{p.Position(0), p.Position(len(p.Text))}); err != nil {
		t.Fatal(err)
	}
	if err := e.Toggle(AttrCode); err != nil {
		t.Fatal(err)
	}
	n := e.Document().Children[0]
	for _, s := range n.Spans {
		if s.Code && s.Start < 4 && s.End > 1 {
			t.Fatal("code swallowed inline image", s)
		}
	}
	copy := e.Document()
	copy.Children[0].Inlines[0].Source = "mutated"
	if e.Document().Children[0].Inlines[0].Source != "a.png" {
		t.Fatal("snapshot borrowed metadata")
	}
	if err := e.SetBlock(CodeBlock, 0); !errors.Is(err, ErrUnavailable) {
		t.Fatal("image converted to literal marker", err)
	}
}
func TestTaskSplitToggleAndHistory(t *testing.T) {
	d, _ := New(Node{Kind: BulletList, Tight: true, Children: []Node{{Kind: ListItem, Task: TaskChecked, Children: []Node{{Kind: Paragraph, Text: "done"}}}}})
	e, _ := NewEditor(d)
	p := e.Projection()
	pos := p.Position(4)
	_ = e.SetSelection(Selection{pos, pos})
	if err := e.Split(); err != nil {
		t.Fatal(err)
	}
	list := e.Document().Children[0]
	if len(list.Children) != 2 || list.Children[0].Task != TaskChecked || list.Children[1].Task != TaskUnchecked {
		t.Fatal("task continuation", list)
	}
	sel := e.Selection()
	if err := e.ToggleTask(); err != nil {
		t.Fatal(err)
	}
	if e.Selection() != sel || e.Document().Children[0].Children[1].Task != TaskChecked {
		t.Fatal("toggle moved caret")
	}
	if !e.Undo() || e.Document().Children[0].Children[1].Task != TaskUnchecked {
		t.Fatal("toggle history")
	}
	id := list.Children[0].ID
	if err := e.SetTask(id, false); err != nil {
		t.Fatal(err)
	}
	if e.Document().Children[0].Children[0].Task != TaskUnchecked {
		t.Fatal("checkbox did not change")
	}
}
func TestElementValidationAndCloning(t *testing.T) {
	for _, n := range []Node{{Kind: Paragraph, Task: TaskChecked}, {Kind: TableCell}, {Kind: TableRow, Children: []Node{{Kind: Paragraph}}}, {Kind: Paragraph, Text: "abc", Inlines: []Inline{{Offset: 0}}}, {Kind: Table, Alignments: []Alignment{AlignLeft}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell}, {Kind: TableCell}}}}}} {
		if _, err := New(n); err == nil {
			t.Fatal("invalid structure accepted", n)
		}
	}
	e, _ := NewEditor(Document{})
	_ = e.InsertTable(1, 2)
	copy := e.Document()
	copy.Children[0].Alignments[0] = AlignRight
	if e.Document().Children[0].Alignments[0] != AlignDefault {
		t.Fatal("table alignment aliases snapshot")
	}
	before := e.Document()
	rev := e.Revision()
	if err := e.InsertTable(0, 2); err == nil || e.Revision() != rev || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("invalid table insertion had side effects")
	}
}

// 创建任务列表是一次原子编辑；重复应用不切换勾选状态或增加历史。
func TestSetTaskListFromParagraphs(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		first := Node{Text: "bold", Spans: []Span{{Start: 0, End: 4, Bold: true}}}
		e := editorFor(t, first, paragraph("second"), paragraph("outside"))
		before := e.Document()
		p := e.Projection()
		sel := Selection{Position{p.Leaves[0].Node.ID, 1}, Position{p.Leaves[2].Node.ID, 0}}
		if reverse {
			sel.Anchor, sel.Caret = sel.Caret, sel.Anchor
		}
		must(t, e.SetSelection(sel))
		if !e.State().CanSetTaskList || e.State().CanTask {
			t.Fatal("正文能力不正确", e.State())
		}
		must(t, e.SetTaskList())
		after := e.Document()
		list := after.Children[0]
		if len(after.Children) != 2 || list.Kind != BulletList || len(list.Children) != 2 || after.Children[1].Text != "outside" {
			t.Fatal("半开选区错误", after)
		}
		for i, item := range list.Children {
			if item.Task != TaskUnchecked || !reflect.DeepEqual(item.Children[0], before.Children[i]) {
				t.Fatal("任务转换丢失正文或格式", item)
			}
		}
		if e.Selection() != sel || e.Projection().Text != p.Text {
			t.Fatal("转换改变选区或文字")
		}
		revision := e.Revision()
		must(t, e.SetTaskList())
		if e.Revision() != revision || !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || e.CanUndo() {
			t.Fatal("重复应用或原子撤销错误")
		}
		if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("重做未恢复任务列表")
		}
	}
}

func TestSetTaskListEmptyAndContinuation(t *testing.T) {
	e := editorFor(t, paragraph(""))
	before := e.Document()
	must(t, e.SetTaskList())
	must(t, e.InsertText("first", false))
	must(t, e.Split())
	must(t, e.InsertText("second", false))
	list := e.Document().Children[0]
	if len(list.Children) != 2 || list.Children[0].Task != TaskUnchecked || list.Children[1].Task != TaskUnchecked || list.Children[1].Children[0].Text != "second" {
		t.Fatal("空文档输入或回车续项错误", list)
	}
	for range 4 {
		if !e.Undo() {
			t.Fatal("缺失编辑历史")
		}
	}
	if !reflect.DeepEqual(e.Document(), before) || e.CanUndo() {
		t.Fatal("创建任务需要额外撤销")
	}
}

func TestSetTaskListPreservesExistingCompletionAndNesting(t *testing.T) {
	checked := item(paragraph("done"))
	checked.Task = TaskChecked
	parent := item(paragraph("parent"), bullet(item(paragraph("nested"))))
	e := editorFor(t, Node{Kind: OrderedList, Start: 7, Tight: false, Children: []Node{checked, item(paragraph("plain")), parent}})
	p := e.Projection()
	must(t, e.SetSelection(Selection{p.Position(0), p.Position(len(p.Text))}))
	before := e.Document()
	must(t, e.SetTaskList())
	got := e.Document().Children[0]
	if got.Kind != OrderedList || got.Start != 7 || got.Tight || got.Children[0].Task != TaskChecked || got.Children[1].Task != TaskUnchecked || got.Children[2].Task != TaskUnchecked || got.Children[2].Children[1].Children[0].Task != TaskUnchecked {
		t.Fatal("转换改变编号、完成状态或嵌套", got)
	}
	revision := e.Revision()
	must(t, e.SetTaskList())
	if e.Revision() != revision || !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("已有任务被反复切换")
	}
}

func TestSetTaskListRejectsUnavailableSelection(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("list"))), paragraph("plain"))
	p := e.Projection()
	must(t, e.SetSelection(Selection{p.Position(0), p.Position(len(p.Text))}))
	before, sel := e.Document(), e.Selection()
	if e.State().CanSetTaskList || !errors.Is(e.SetTaskList(), ErrUnavailable) || !reflect.DeepEqual(before, e.Document()) || e.Selection() != sel || e.CanUndo() {
		t.Fatal("跨列表与正文选区没有完整拒绝")
	}
	e = editorFor(t, paragraph(""))
	must(t, e.InsertTable(2, 2))
	if e.State().CanSetTaskList || !errors.Is(e.SetTaskList(), ErrUnavailable) {
		t.Fatal("表格内允许任务转换")
	}
}

// 删除任务结构必须保留原文、勾选状态的撤销记录和未选中列表的编号。
func TestRemoveTaskListAndBoundaryBackspace(t *testing.T) {
	for _, first := range []bool{false, true} {
		for _, checked := range []TaskState{TaskUnchecked, TaskChecked} {
			nodes := []Node{{Kind: OrderedList, Start: 4, Children: []Node{
				{Kind: ListItem, Task: checked, Children: []Node{{Kind: Paragraph, Text: "task", Spans: []Span{{Start: 0, End: 4, Bold: true}}}}},
				{Kind: ListItem, Task: TaskUnchecked, Children: []Node{{Kind: Paragraph, Text: "keep"}}},
			}}}
			if !first {
				nodes = append([]Node{{Kind: Paragraph, Text: "previous"}}, nodes...)
			}
			e := editorFor(t, nodes...)
			index := 0
			if !first {
				index = 1
			}
			selectLeaf(t, e, index, 0, 0)
			before, sel := e.Document(), e.Selection()
			if e.State().TaskList != MarkOn {
				t.Fatal("任务状态错误地依赖勾选状态")
			}
			must(t, e.Delete(false))
			got := e.Document()
			if got.Children[index].Kind != Paragraph || got.Children[index].Text != "task" || !HasAttr(got.Children[index].Spans, 0, 4, AttrBold) || got.Children[index+1].Start != 5 || e.State().TaskList != MarkOff {
				t.Fatal("退格删除了文本、格式或后续编号", got)
			}
			if !e.Undo() || !reflect.DeepEqual(before, e.Document()) || sel != e.Selection() {
				t.Fatal("退格撤销未恢复任务及选区")
			}
			must(t, e.ToggleTaskList())
			assertTree(t, e.Document(), got.Children...)
		}
	}
}

func TestRemoveNestedAndSelectedTasks(t *testing.T) {
	e := editorFor(t, Node{Kind: BulletList, Children: []Node{
		{Kind: ListItem, Task: TaskChecked, Children: []Node{{Kind: Paragraph, Text: "parent"}, {Kind: BulletList, Children: []Node{{Kind: ListItem, Task: TaskUnchecked, Children: []Node{{Kind: Paragraph, Text: "child"}}}}}}},
		{Kind: ListItem, Task: TaskUnchecked, Children: []Node{{Kind: Paragraph, Text: "sibling"}}},
	}})
	p := e.Projection()
	a, b := Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 0}
	must(t, e.SetSelection(Selection{Anchor: b, Caret: a}))
	before, sel := e.Document(), e.Selection()
	must(t, e.RemoveTaskList())
	got := e.Document().Children
	if len(got) != 3 || got[0].Text != "parent" || got[1].Text != "child" || got[2].Kind != BulletList || got[2].Children[0].Children[0].Text != "sibling" {
		t.Fatal("父子任务取消时丢失内容或半开选区错误", got)
	}
	if !e.Undo() || !reflect.DeepEqual(before, e.Document()) || sel != e.Selection() {
		t.Fatal("嵌套任务取消不是原子撤销")
	}
	selectLeaf(t, e, 0, 0, 0)
	must(t, e.RemoveTaskList())
	got = e.Document().Children
	if got[0].Text != "parent" || got[1].Kind != BulletList || got[1].Children[0].Task != TaskUnchecked {
		t.Fatal("取消父任务破坏未选中的子列表", got)
	}
}

func TestTaskListToggleMixedAndNoninitialParagraph(t *testing.T) {
	e := editorFor(t, Node{Kind: BulletList, Children: []Node{
		{Kind: ListItem, Task: TaskChecked, Children: []Node{{Kind: Paragraph, Text: "first"}, {Kind: Paragraph, Text: "second"}}},
		{Kind: ListItem, Children: []Node{{Kind: Paragraph, Text: "third"}}},
	}})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 5}}))
	if e.State().TaskList != MarkMixed {
		t.Fatal("混合列表状态缺失")
	}
	must(t, e.ToggleTaskList())
	if e.State().TaskList != MarkOn || e.Document().Children[0].Children[0].Task != TaskChecked {
		t.Fatal("混合列表未统一为任务或丢失完成状态")
	}
	selectLeaf(t, e, 1, 0, 0)
	must(t, e.Delete(false))
	if e.Document().Children[0].Children[0].Task != TaskChecked || e.Projection().Leaves[0].Node.Text != "firstsecond" {
		t.Fatal("项内第二段退格不应移除任务结构", e.Document())
	}
	e = editorFor(t, Node{Kind: Paragraph, Text: "body"})
	if err := e.RemoveTaskList(); !errors.Is(err, ErrUnavailable) || e.CanUndo() {
		t.Fatal("正文取消任务未拒绝", err)
	}
}

func TestDeleteInlineTargetsOneObjectAndRestoresSelection(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "A" + ObjectText + ObjectText + "Z", Inlines: []Inline{{Offset: 1, Source: "one.png"}, {Offset: 4, Source: "two.png", Width: 320, Height: 160}}, Spans: []Span{{Start: 4, End: 7, Link: "url", LinkTitle: "hint"}}}, Node{Kind: Paragraph, Text: "tail"})
	p := e.Projection()
	sel := Selection{Position{p.Leaves[1].Node.ID, 4}, Position{p.Leaves[0].Node.ID, 0}}
	must(t, e.SetSelection(sel))
	before := e.Document()
	must(t, e.DeleteInline(p.Leaves[0].Node.ID, 4))
	after := e.Document()
	if after.Children[0].Text != "A"+ObjectText+"Z" || len(after.Children[0].Inlines) != 1 || after.Children[0].Inlines[0].Source != "one.png" || after.Children[1].Text != "tail" {
		t.Fatal("deleted outside target", after)
	}
	if !e.Undo() || e.CanUndo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
		t.Fatal("deletion did not restore object and selection atomically")
	}
	if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("redo")
	}
	for _, tc := range []Position{{999, 0}, {p.Leaves[0].Node.ID, 4}, {p.Leaves[0].Node.ID, 2}} {
		rev := e.Revision()
		if !errors.Is(e.DeleteInline(tc.Node, tc.Offset), ErrUnavailable) || e.Revision() != rev {
			t.Fatal("non-object deletion", tc)
		}
	}
}

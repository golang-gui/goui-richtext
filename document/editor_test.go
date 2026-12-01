package document

import (
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestProjectionPositionsKeepEmptyLeavesAndUTF8Boundaries(t *testing.T) {
	d, err := New(Node{Kind: Paragraph}, Node{Kind: Rule}, Node{Kind: Paragraph, Text: "中a"})
	must(t, err)
	p := d.Project()
	for off, want := range []Position{{p.Leaves[0].Node.ID, 0}, {p.Leaves[1].Node.ID, 0}, {p.Leaves[2].Node.ID, 0}, {p.Leaves[2].Node.ID, 0}, {p.Leaves[2].Node.ID, 0}, {p.Leaves[2].Node.ID, 3}, {p.Leaves[2].Node.ID, 4}} {
		if got := p.Position(off); got != want {
			t.Fatalf("偏移 %d: %v，期望 %v", off, got, want)
		}
	}
	// 公开投影仍可由调用方构造或重排，内部索引不能覆盖真实切片。
	p.Leaves[0], p.Leaves[2] = p.Leaves[2], p.Leaves[0]
	if got, err := p.Offset(Position{p.Leaves[0].Node.ID, 3}); err != nil || got != 5 {
		t.Fatalf("重排后的节点查询失效: %d, %v", got, err)
	}
}

func TestCachedProjectionAndHistoryAcrossMixedEdits(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "开头"}, Node{Kind: Quote, Children: []Node{{Kind: Paragraph, Text: "one"}, {Kind: Paragraph, Text: "two"}}}, Node{Kind: Paragraph, Text: "tail"})
	type state struct {
		doc   Document
		sel   Selection
		marks Span
	}
	capture := func() state { return state{e.Document(), e.Selection(), e.Marks()} }
	check := func(want state) {
		t.Helper()
		if !reflect.DeepEqual(e.Document(), want.doc) || e.Selection() != want.sel || e.Marks() != want.marks {
			t.Fatal("编辑历史污染了文档、选区或待输入格式")
		}
	}
	var undo, redo []state
	rng := rand.New(rand.NewSource(8841))
	for step := 0; step < 180; step++ {
		switch rng.Intn(8) {
		case 0:
			if len(undo) != 0 {
				redo = append(redo, capture())
				want := undo[len(undo)-1]
				undo = undo[:len(undo)-1]
				if !e.Undo() {
					t.Fatal("撤销失败")
				}
				check(want)
			}
		case 1:
			if len(redo) != 0 {
				undo = append(undo, capture())
				want := redo[len(redo)-1]
				redo = redo[:len(redo)-1]
				if !e.Redo() {
					t.Fatal("重做失败")
				}
				check(want)
			}
		default:
			p := e.Projection()
			l := p.Leaves[rng.Intn(len(p.Leaves))]
			pos := Position{l.Node.ID, len(l.Node.Text)}
			must(t, e.SetSelection(Selection{pos, pos}))
			before, revision := capture(), e.Revision()
			switch rng.Intn(4) {
			case 0:
				must(t, e.InsertText("中\nX", false))
			case 1:
				must(t, e.Delete(false))
			case 2:
				must(t, e.Split())
			case 3:
				must(t, e.SetBlock(Heading, 2))
			}
			if e.Revision() != revision {
				undo, redo = append(undo, before), nil
			}
		}
		want := e.Document().Project()
		if !reflect.DeepEqual(e.projection, want) {
			t.Fatalf("第 %d 步的投影与真实文档结构不符", step)
		}
		must(t, e.Document().Validate())
	}
}

func TestLeafHistoryReleasesDiscardedBranchesAndIsolatesSnapshots(t *testing.T) {
	e := editorFor(t, Node{Kind: Quote, Children: []Node{{Kind: Paragraph, Text: "abc", Spans: []Span{{Start: 0, End: 3, Bold: true}}}}})
	before := e.Document()
	must(t, e.InsertText("中", true))
	must(t, e.InsertText("文", true))
	if e.Document().Children[0].Children[0].Text != "中文abc" {
		t.Fatal("输入文字丢失")
	}
	if !e.Undo() || !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("连续输入撤销失败")
	}
	if !e.Redo() {
		t.Fatal("连续输入重做失败")
	}
	copy := e.Projection()
	copy.Leaves[0].Node.Spans[0].Bold = false
	copy.Leaves[0].Ancestors[0].Children[0].Text = "outside"
	if !e.Undo() || !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("公开快照污染历史")
	}
	must(t, e.InsertText("branch", false))
	if e.Redo() || e.Projection().Text != "branchabc" {
		t.Fatal("撤销后的新分支混入旧历史")
	}
	for i := 0; i < 270; i++ {
		must(t, e.InsertText("x", false))
	}
	for i := 0; i < 256; i++ {
		if !e.Undo() {
			t.Fatalf("第 %d 步撤销失败", i)
		}
	}
	if e.Undo() {
		t.Fatal("撤销超过历史上限")
	}
	if e.Projection().Text != "branch"+strings.Repeat("x", 14)+"abc" {
		t.Fatal("历史截断位置错误", e.Projection().Text)
	}
}

func editorFor(t *testing.T, nodes ...Node) *Editor {
	t.Helper()
	d, err := New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEditor(d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func selectLeaf(t *testing.T, e *Editor, index, a, b int) {
	t.Helper()
	n := e.Projection().Leaves[index].Node
	must(t, e.SetSelection(Selection{Position{n.ID, a}, Position{n.ID, b}}))
}

func TestLiteralInputAndAtomicFormatting(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph})
	must(t, e.InsertText("**文字** [link](url) # title", false))
	if len(e.Document().Children[0].Spans) != 0 {
		t.Fatal("Markdown punctuation was interpreted")
	}
	selectLeaf(t, e, 0, 2, 8)
	must(t, e.Toggle(AttrBold))
	styled := e.Document()
	if !HasAttr(styled.Children[0].Spans, 2, 8, AttrBold) {
		t.Fatal("format did not cover selection")
	}
	if !e.Undo() || len(e.Document().Children[0].Spans) != 0 {
		t.Fatal("format undo failed")
	}
	if !e.Redo() || !reflect.DeepEqual(e.Document(), styled) {
		t.Fatal("format redo failed")
	}
	must(t, e.SetLink("https://example.test", "Title"))
	if e.Document().Children[0].Spans[0].Link == "" && len(e.Document().Children[0].Spans) < 2 {
		t.Fatal("missing link")
	}
}
func TestPendingMarksAndTypingHistory(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph})
	must(t, e.Toggle(AttrItalic))
	must(t, e.InsertText("中", true))
	must(t, e.InsertText("文", true))
	n := e.Document().Children[0]
	if n.Text != "中文" || !HasAttr(n.Spans, 0, 6, AttrItalic) {
		t.Fatal(n)
	}
	if !e.Undo() || e.Projection().Text != "" {
		t.Fatal("typing run did not undo atomically")
	}
	if !e.Redo() || e.Projection().Text != "中文" {
		t.Fatal("redo failed")
	}
	must(t, e.InsertText("\nnext", false))
	n = e.Document().Children[0]
	if !reflect.DeepEqual(n.HardBreaks, []int{6}) {
		t.Fatal(n.HardBreaks)
	}
}
func TestForwardDeleteMergesBlocksAndRestoresStructure(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "first"}, Node{Kind: Quote, Children: []Node{{Kind: Paragraph, Text: "second"}}})
	before := e.Document()
	selectLeaf(t, e, 0, 5, 5)
	must(t, e.Delete(true))
	if e.Projection().Text != "firstsecond" || len(e.Document().Children) != 1 {
		t.Fatal(e.Document())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("merge undo lost container")
	}
	if !e.Redo() || e.Projection().Text != "firstsecond" {
		t.Fatal("merge redo failed")
	}
}
func TestEmptyLeavesAndRuleHaveDistinctPositions(t *testing.T) {
	e := editorFor(t, Node{Kind: Rule}, Node{Kind: Paragraph}, Node{Kind: Paragraph, Text: "body"})
	p := e.Projection()
	if p.Text != "\n\nbody" || p.Leaves[1].Start != 1 || p.Leaves[2].Start != 2 {
		t.Fatal(p)
	}
	must(t, e.Delete(true))
	if len(e.Document().Children) != 2 {
		t.Fatal("rule not deleted")
	}
	if !e.Undo() || e.Document().Children[0].Kind != Rule {
		t.Fatal("rule undo failed")
	}
}
func TestListItemOwnsContinuationAndSplit(t *testing.T) {
	e := editorFor(t, Node{Kind: OrderedList, Start: 7, Tight: false, Children: []Node{{Kind: ListItem, Children: []Node{{Kind: Paragraph, Text: "abcdef"}, {Kind: Paragraph, Text: "continuation"}, {Kind: CodeBlock, Text: "code"}}}}})
	before := e.Document()
	selectLeaf(t, e, 0, 3, 3)
	must(t, e.Split())
	list := e.Document().Children[0]
	if len(list.Children) != 2 || list.Children[0].Children[0].Text != "abc" || list.Children[1].Children[0].Text != "def" || len(list.Children[1].Children) != 3 {
		t.Fatal(list)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("split undo lost structure")
	}
}
func TestIndentOutdentAndEmptyItemContinuation(t *testing.T) {
	e := editorFor(t, Node{Kind: BulletList, Tight: true, Children: []Node{{Kind: ListItem, Children: []Node{{Kind: Paragraph, Text: "first"}}}, {Kind: ListItem, Children: []Node{{Kind: Paragraph, Text: "second"}}}}})
	before := e.Document()
	selectLeaf(t, e, 1, 0, 0)
	must(t, e.Indent(true))
	if len(e.Document().Children[0].Children) != 1 {
		t.Fatal("indent did not move the item")
	}
	must(t, e.Indent(false))
	if !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("outdent changed content")
	}
	selectLeaf(t, e, 1, 6, 6)
	must(t, e.Split())
	must(t, e.Split())
	nodes := e.Document().Children
	if len(nodes) != 2 || nodes[0].Kind != BulletList || len(nodes[0].Children) != 2 || nodes[1].Kind != Paragraph || nodes[1].Text != "" {
		t.Fatal("empty list item did not exit", nodes)
	}
}
func TestInvalidCommandAndSelectionLeaveStateUntouched(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "中"})
	before := e.Document()
	rev := e.Revision()
	if e.SetBlock(Heading, 9) == nil {
		t.Fatal("bad level accepted")
	}
	if e.Revision() != rev || e.CanUndo() || !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("failed command changed state")
	}
	n := before.Children[0]
	if e.SetSelection(Selection{Position{n.ID, 1}, Position{n.ID, 1}}) == nil {
		t.Fatal("mid-rune selection accepted")
	}
	copy := e.Document()
	copy.Children[0].Text = "mutated"
	if e.Projection().Text != "中" {
		t.Fatal("caller mutated live state")
	}
}
func TestCrossContainerCompositionPreviewDoesNotCommit(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "abc"}, Node{Kind: Quote, Children: []Node{{Kind: Paragraph, Text: "def"}}})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 1}, Position{p.Leaves[1].Node.ID, 2}}))
	before := e.Document()
	sel := e.Selection()
	preview, caret, err := e.Preview("中文")
	must(t, err)
	if preview.Project().Text != "a中文f" || caret.Caret.Offset != 7 {
		t.Fatal(preview, caret)
	}
	if !reflect.DeepEqual(before, e.Document()) || e.Selection() != sel || e.CanUndo() {
		t.Fatal("composition preview committed or changed history")
	}
	must(t, e.InsertText("中文", false))
	if !e.Undo() || !reflect.DeepEqual(before, e.Document()) || e.Selection() != sel {
		t.Fatal("composition undo failed")
	}
}

func TestRuleInsertionAndContainerTogglesPreserveText(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "beforeafter"})
	selectLeaf(t, e, 0, 6, 6)
	must(t, e.InsertRule())
	ns := e.Document().Children
	if len(ns) != 3 || ns[0].Text != "before" || ns[1].Kind != Rule || ns[2].Text != "after" {
		t.Fatal(ns)
	}
	if !e.Undo() || e.Projection().Text != "beforeafter" {
		t.Fatal("rule undo lost text")
	}
	selectLeaf(t, e, 0, 0, 0)
	must(t, e.Wrap(Quote))
	must(t, e.Wrap(Quote))
	if e.Document().Children[0].Kind != Paragraph {
		t.Fatal("quote toggle nested rather than unwrapped")
	}
	must(t, e.Wrap(BulletList))
	must(t, e.Wrap(BulletList))
	if e.Document().Children[0].Kind != Paragraph {
		t.Fatal("list toggle nested rather than unwrapped")
	}
	must(t, e.Wrap(BulletList))
	must(t, e.Wrap(OrderedList))
	if e.Document().Children[0].Kind != OrderedList {
		t.Fatal("list kind conversion failed")
	}
}

func TestInlineCodeTypingAcrossBreaks(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph})
	must(t, e.Toggle(AttrCode))
	must(t, e.InsertText("a\nb", false))
	n := e.Document().Children[0]
	if len(n.Spans) != 2 || !HasAttr(n.Spans, 0, 1, AttrCode) || !HasAttr(n.Spans, 2, 3, AttrCode) || HasAttr(n.Spans, 1, 2, AttrCode) {
		t.Fatal("code mark swallowed a hard break", n)
	}
}

func TestEmptyParagraphExitsQuoteWithoutLosingNeighbors(t *testing.T) {
	e := editorFor(t, Node{Kind: Quote, Children: []Node{{Kind: Paragraph, Text: "before"}, {Kind: Paragraph}, {Kind: Paragraph, Text: "after"}}})
	before := e.Document()
	selectLeaf(t, e, 1, 0, 0)
	must(t, e.Split())
	ns := e.Document().Children
	if len(ns) != 3 || ns[0].Kind != Quote || ns[0].Children[0].Text != "before" || ns[1].Kind != Paragraph || ns[2].Kind != Quote || ns[2].Children[0].Text != "after" {
		t.Fatal("quote exit lost adjacent blocks", ns)
	}
	if e.Selection().Caret.Node != ns[1].ID {
		t.Fatal("caret did not follow lifted paragraph")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("quote exit undo lost structure")
	}
}

func TestMarksReflectSelectedContentAndPendingTyping(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "abcdef"})
	selectLeaf(t, e, 0, 1, 4)
	must(t, e.Toggle(AttrBold))
	if !e.Marks().Bold {
		t.Fatal("new selection format was not reported")
	}
	selectLeaf(t, e, 0, 0, 4)
	if e.Marks().Bold {
		t.Fatal("mixed selection reported as uniformly bold")
	}
	selectLeaf(t, e, 0, 2, 2)
	if !e.Marks().Bold {
		t.Fatal("caret lost surrounding format")
	}
	must(t, e.Toggle(AttrItalic))
	must(t, e.InsertText("X", false))
	if !e.Marks().Bold || !e.Marks().Italic {
		t.Fatal("typing lost pending formats")
	}
}

func TestLoadedDocumentStartsWithAdjacentMarks(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "bold", Spans: []Span{{Start: 0, End: 4, Bold: true}}})
	if !e.Marks().Bold {
		t.Fatal("loaded caret did not inherit its text format")
	}
	must(t, e.InsertText("X", false))
	if !HasAttr(e.Document().Children[0].Spans, 0, 5, AttrBold) {
		t.Fatal("initial typing lost loaded formatting")
	}
}

func TestCodeToParagraphRetainsAllLineBreaks(t *testing.T) {
	e := editorFor(t, Node{Kind: CodeBlock, Info: "go", Text: "one\n\nthree"})
	must(t, e.SetBlock(Paragraph, 0))
	n := e.Document().Children[0]
	if n.Info != "" || n.Text != "one\n\nthree" || !reflect.DeepEqual(n.HardBreaks, []int{3, 4}) {
		t.Fatal("code conversion lost literal breaks", n)
	}
}

func TestTypingDeletionAndDirectionHaveSeparateUndoGroups(t *testing.T) {
	e := editorFor(t, Node{Text: ""})
	for _, r := range "Alpha" {
		must(t, e.InsertText(string(r), true))
	}
	for range 3 {
		must(t, e.Delete(false))
	}
	if e.Projection().Text != "Al" || !e.Undo() || e.Projection().Text != "Alpha" || !e.Undo() || e.Projection().Text != "" {
		t.Fatal("typing/backspace grouping", e.Projection().Text)
	}
	if !e.Redo() || !e.Redo() || e.Projection().Text != "Al" {
		t.Fatal("redo grouping")
	}
	must(t, e.InsertText("New", true))
	must(t, e.Delete(false))
	if !e.Undo() || e.Projection().Text != "AlNew" {
		t.Fatal("new input and deletion merged")
	}
	selectLeaf(t, e, 0, 0, 0)
	must(t, e.Delete(true))
	must(t, e.Delete(true))
	must(t, e.Delete(false))
	if !e.Undo() || e.Projection().Text != "AlNew" {
		t.Fatal("forward delete grouping")
	}
}

func TestFormatLifetimeOnSplitReplacementAndEmptyParagraph(t *testing.T) {
	for _, attr := range []Attr{AttrBold, AttrItalic, AttrUnderline, AttrStrike, AttrCode} {
		e := editorFor(t, Node{Text: "Alpha"})
		selectLeaf(t, e, 0, 0, 5)
		must(t, e.Toggle(attr))
		must(t, e.InsertText("New", false))
		if !HasAttr(e.Document().Children[0].Spans, 0, 3, attr) {
			t.Fatal("replacement lost selected style", attr)
		}
		must(t, e.Split())
		must(t, e.InsertText("Plain", false))
		if HasAttr(e.Document().Children[1].Spans, 0, 5, attr) {
			t.Fatal("new paragraph retained old inline style", attr)
		}
		selectLeaf(t, e, 0, 0, 3)
		must(t, e.Delete(false))
		must(t, e.InsertText("Again", false))
		if HasAttr(e.Document().Children[0].Spans, 0, 5, attr) {
			t.Fatal("deleted run left a sticky style", attr)
		}
	}
}

func TestWholeDocumentImportPreservesHistoryAndRejectsInvalidInput(t *testing.T) {
	initial, _ := New(Node{Kind: Paragraph, Text: "before"})
	e, _ := NewEditor(initial)
	if err := e.InsertText("typed ", false); err != nil {
		t.Fatal(err)
	}
	before, selection, revision := e.Document(), e.Selection(), e.Revision()
	imported, _ := New(Node{Kind: Heading, Level: 2, Text: "新内容"})
	if err := e.ReplaceDocument(imported); err != nil {
		t.Fatal(err)
	}
	after := e.Document()
	if e.Revision() != revision+1 || after.Children[0].ID == before.Children[0].ID || after.Children[0].Text != "新内容" {
		t.Fatal("import did not create a distinct undo unit")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
		t.Fatal("import undo lost prior document or selection")
	}
	if !e.Undo() || e.Document().Children[0].Text != "before" {
		t.Fatal("import cleared earlier typing history")
	}
	if !e.Redo() || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("import redo failed")
	}
	revision = e.Revision()
	if err := e.ReplaceDocument(Document{Children: []Node{{Kind: Heading, Level: 9}}}); err == nil || e.Revision() != revision || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("invalid import changed the document")
	}
}

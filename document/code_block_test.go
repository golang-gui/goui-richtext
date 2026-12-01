package document

import (
	"errors"
	"reflect"
	"testing"
)

func TestCodeLanguageChangesOnlyInfoAndPreservesHistory(t *testing.T) {
	e := editorFor(t, Node{Kind: CodeBlock, Info: "go title=sample", Text: "a\n中文\n"})
	selectLeaf(t, e, 0, 2, 8)
	before, selection := e.Document(), e.Selection()
	must(t, e.SetCodeLanguage("json"))
	got := e.Document().Children[0]
	if got.Info != "json title=sample" || got.Text != before.Children[0].Text || e.Selection() != selection || !e.State().CanSetCodeLanguage || e.State().CodeLanguage != "json" {
		t.Fatal("语言修改不应改变内容、选区或丢弃围栏附加信息", got, e.State())
	}
	rev := e.Revision()
	must(t, e.SetCodeLanguage("json"))
	if e.Revision() != rev {
		t.Fatal("相同语言不能产生额外撤销记录")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() {
		t.Fatal("语言修改未进入原文档撤销／重做历史")
	}
	must(t, e.SetCodeLanguage(""))
	if got := e.Document().Children[0].Info; got != "text title=sample" {
		t.Fatal("选择纯文本时附加信息不能被误当作语言", got)
	}
	e = editorFor(t, Node{Kind: CodeBlock, Info: "json", Text: "{}"})
	must(t, e.SetCodeLanguage(""))
	if e.Document().Children[0].Info != "" {
		t.Fatal("无附加信息时纯文本应清空语言标识")
	}
	e = editorFor(t, Node{Kind: CodeBlock, Info: "json\t title=sample  ", Text: "{}"})
	must(t, e.SetCodeLanguage("xml"))
	if e.Document().Children[0].Info != "xml\t title=sample  " {
		t.Fatal("语言修改丢弃附加信息的空白")
	}
}

func TestCodeLanguageSelectionAndAtomicFailures(t *testing.T) {
	e := editorFor(t, Node{Kind: CodeBlock, Info: "json", Text: "{}"}, Node{Kind: CodeBlock, Info: "xml", Text: "<a/>"}, Node{Text: "body"})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 0}}))
	if !e.State().CodeLanguageMixed || !e.State().CanSetCodeLanguage {
		t.Fatal("代码块跨选或半开末端判断错误", e.State())
	}
	must(t, e.SetCodeLanguage("yaml"))
	if e.Document().Children[0].Info != "yaml" || e.Document().Children[1].Info != "yaml" || e.Document().Children[2].Info != "" || e.State().CodeLanguageMixed {
		t.Fatal("批量语言修改不符合选择范围")
	}
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[2].Node.ID, 1}}))
	before, revision := e.Document(), e.Revision()
	if !errors.Is(e.SetCodeLanguage("json"), ErrUnavailable) || e.State().CanSetCodeLanguage || !reflect.DeepEqual(e.Document(), before) || e.Revision() != revision {
		t.Fatal("混合正文选择必须原子拒绝语言修改")
	}
	selectLeaf(t, e, 0, 0, 0)
	for _, bad := range []string{"bad language", "json\n", "xml\t", "bad\x00", string([]byte{255})} {
		if e.SetCodeLanguage(bad) == nil || e.Revision() != revision || !reflect.DeepEqual(e.Document(), before) {
			t.Fatal("非法语言不能修改文档", bad)
		}
	}
}

func TestIndentCodeLinesAndHistory(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		e := editorFor(t, Node{Kind: CodeBlock, Info: "go title=x", Text: "中文\n  b\nlast"})
		a, b := 0, 11
		if reverse {
			a, b = b, a
		}
		selectLeaf(t, e, 0, a, b)
		before, sel := e.Document(), e.Selection()
		must(t, e.IndentCode(true))
		if got := e.Document().Children[0]; got.Text != "\t中文\n\t  b\nlast" || got.Info != "go title=x" {
			t.Fatal("缩进改变了末端未选中行或围栏信息", got)
		}
		got := e.Selection()
		if (got.Anchor.Offset > got.Caret.Offset) != reverse {
			t.Fatal("选区方向丢失")
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
			t.Fatal("缩进不是一次完整撤销")
		}
		if !e.Redo() {
			t.Fatal("不能重做缩进")
		}
		must(t, e.IndentCode(false))
		if !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
			t.Fatal("反缩进未恢复文本与选区")
		}
	}
	e := editorFor(t, Node{Kind: CodeBlock, Text: "    a\n\tb\n c"})
	selectLeaf(t, e, 0, 0, len(e.Document().Children[0].Text))
	must(t, e.IndentCode(false))
	if e.Document().Children[0].Text != "a\nb\nc" {
		t.Fatal("反缩进空格和制表符", e.Document())
	}
	e = editorFor(t, Node{Kind: Paragraph, Text: "body"})
	if err := e.IndentCode(true); !errors.Is(err, ErrUnavailable) || e.CanUndo() {
		t.Fatal("正文错误进入代码缩进", err)
	}
}

func TestCodeBlockLanguageTargetsIdentityAndPreservesOtherSelection(t *testing.T) {
	e := editorFor(t, Node{Text: "body"}, Node{Kind: CodeBlock, Text: "one\n", Info: "go title=x"}, Node{Kind: CodeBlock, Text: "two", Info: "xml"})
	selectLeaf(t, e, 0, 1, 3)
	before, sel := e.Document(), e.Selection()
	node := before.Children[1].ID
	must(t, e.SetCodeBlockLanguage(node, "my-custom-language"))
	if e.Document().Children[1].Info != "my-custom-language title=x" || e.Document().Children[2].Info != "xml" || e.Selection() != sel || e.Document().Children[1].Text != "one\n" {
		t.Fatal("identity-targeted edit changed another block or selection")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || !e.Redo() {
		t.Fatal("identity language edit did not share history")
	}
	rev, doc := e.Revision(), e.Document()
	for _, bad := range []struct {
		node uint64
		id   string
	}{{0, "go"}, {before.Children[0].ID, "go"}, {node, "bad language"}, {node, "bad\x00"}} {
		if e.SetCodeBlockLanguage(bad.node, bad.id) == nil || e.Revision() != rev || !reflect.DeepEqual(e.Document(), doc) {
			t.Fatal("invalid target or identifier was not atomic", bad)
		}
	}
}

func TestCodeSelectionsRejectListAndTableInsertionAtomically(t *testing.T) {
	for _, selection := range []string{"caret", "range", "mixed", "reversed"} {
		for _, command := range []string{"bullet", "ordered", "task", "task-toggle", "table"} {
			t.Run(selection+"/"+command, func(t *testing.T) {
				e := editorFor(t, Node{Text: "body"}, Node{Kind: CodeBlock, Text: "- code\n| a | b |", Info: "go title=x"})
				leaves := e.Projection().Leaves
				a, b := Position{leaves[1].Node.ID, 2}, Position{leaves[1].Node.ID, 2}
				if selection == "range" {
					b.Offset = 6
				}
				if selection == "mixed" || selection == "reversed" {
					a = Position{leaves[0].Node.ID, 1}
				}
				if selection == "reversed" {
					a, b = b, a
				}
				must(t, e.SetSelection(Selection{a, b}))
				before, sel, rev := e.Document(), e.Selection(), e.Revision()
				if state := e.State(); state.CanList || state.CanSetTaskList || state.CanInsertTable {
					t.Fatal("code selection advertises structure insertion", state)
				}
				var err error
				switch command {
				case "bullet":
					err = e.Wrap(BulletList)
				case "ordered":
					err = e.Wrap(OrderedList)
				case "task":
					err = e.SetTaskList()
				case "task-toggle":
					err = e.ToggleTaskList()
				case "table":
					err = e.InsertTable(3, 3)
				}
				if !errors.Is(err, ErrUnavailable) || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || e.Revision() != rev || e.CanUndo() {
					t.Fatal("rejected command changed document, selection or history", err)
				}
			})
		}
	}
}

func TestCodeInsertionGuardsRespectHalfOpenSelectionsAndExistingLists(t *testing.T) {
	e := editorFor(t, Node{Text: "body"}, Node{Kind: CodeBlock, Text: "code"})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[1].Node.ID, 0}}))
	if !e.State().CanList || !e.State().CanInsertTable {
		t.Fatal("unselected half-open code endpoint blocked prose commands")
	}
	must(t, e.Wrap(BulletList))

	e = editorFor(t, Node{Kind: BulletList, Children: []Node{{Kind: ListItem, Children: []Node{{Kind: CodeBlock, Text: "existing", Info: "go"}}}}})
	before := e.Document()
	if !e.State().CanOutdent || e.State().CanList || e.State().CanInsertTable {
		t.Fatal("existing code list availability", e.State())
	}
	must(t, e.Indent(false))
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("existing list code cannot outdent/undo")
	}
	must(t, e.SetBlock(Paragraph, 0))
	if !e.State().CanList || !e.State().CanInsertTable {
		t.Fatal("leaving code did not restore insertion")
	}
}

func TestBackspaceAtFirstCodeBlockPreservesTextAndHistory(t *testing.T) {
	for _, text := range []string{"", "code", "中文\nsecond\n\n"} {
		t.Run(text, func(t *testing.T) {
			e := editorFor(t, Node{Kind: CodeBlock, Text: text, Info: "go"})
			before, selection := e.Document(), e.Selection()
			must(t, e.Delete(false))
			n := e.Document().Children[0]
			if n.Kind != Paragraph || n.Text != text || n.Info != "" || n.ID != before.Children[0].ID || e.Selection() != selection {
				t.Fatal("块首退格应只解除代码格式，保留文字、ID 和光标", n, e.Selection())
			}
			var breaks []int
			for i, c := range text {
				if c == '\n' {
					breaks = append(breaks, i)
				}
			}
			if !reflect.DeepEqual(n.HardBreaks, breaks) {
				t.Fatal("代码换行未保留为正文硬换行", n.HardBreaks, breaks)
			}
			after := e.Document()
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
				t.Fatal("解除格式必须是单次可撤销编辑")
			}
			if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("重做未恢复正文")
			}
		})
	}
	e := editorFor(t, Node{Kind: Quote, Children: []Node{{Kind: CodeBlock, Text: "code"}}})
	must(t, e.Delete(false))
	if n := e.Document().Children[0]; n.Kind != Quote || n.Children[0].Kind != Paragraph || n.Children[0].Text != "code" {
		t.Fatal("解除代码格式破坏了引用容器", n)
	}
	e = editorFor(t, Node{Kind: CodeBlock, Text: "abc"})
	selectLeaf(t, e, 0, 2, 2)
	must(t, e.Delete(false))
	if n := e.Document().Children[0]; n.Kind != CodeBlock || n.Text != "ac" {
		t.Fatal("块内退格被错误当作解除格式", n)
	}
}

func TestExitCodePreservesContainersAndHasOneHistoryEntry(t *testing.T) {
	for _, kind := range []Kind{CodeBlock, HTMLBlock} {
		e := editorFor(t, Node{Kind: Quote, Children: []Node{{Kind: BulletList, Children: []Node{{Kind: ListItem, Children: []Node{{Kind: kind, Text: "x\n\n", Info: ""}}}}}}})
		selectLeaf(t, e, 0, 3, 3)
		before, selection := e.Document(), e.Selection()
		must(t, e.ExitCode())
		doc := e.Document()
		item := doc.Children[0].Children[0].Children[0]
		if len(item.Children) != 2 || !reflect.DeepEqual(item.Children[0], before.Children[0].Children[0].Children[0].Children[0]) || item.Children[1].Kind != Paragraph || item.Children[1].Text != "" {
			t.Fatal("退出代码块改变了代码或容器层级", doc)
		}
		want := Position{Node: item.Children[1].ID}
		if e.Selection() != (Selection{want, want}) {
			t.Fatal("光标没有进入正文", e.Selection())
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
			t.Fatal("退出代码块未完整撤销")
		}
		if !e.Redo() || !reflect.DeepEqual(e.Document(), doc) {
			t.Fatal("退出代码块未完整重做")
		}
	}
}

func TestExitCodeReusesParagraphAndRejectsOtherSelections(t *testing.T) {
	e := editorFor(t, Node{Kind: CodeBlock, Text: "code\n"}, Node{Kind: Paragraph, Text: "after"})
	before := e.Document()
	must(t, e.ExitCode())
	if e.Selection().Caret != (Position{Node: before.Children[1].ID}) || e.CanUndo() || e.Revision() != 0 || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("进入已有正文不应编辑文档或新增历史")
	}
	if err := e.ExitCode(); !errors.Is(err, ErrUnavailable) {
		t.Fatal("正文不应执行退出代码块", err)
	}
	selectLeaf(t, e, 0, 0, 2)
	if err := e.ExitCode(); !errors.Is(err, ErrUnavailable) || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("非空选区不应触发退出代码块", err)
	}
}

func TestAppendParagraphContinuesOutsideContainersWithoutDuplicates(t *testing.T) {
	e := editorFor(t, Node{Kind: Quote, Children: []Node{{Kind: CodeBlock, Text: "x\n"}}})
	before, selection := e.Document(), e.Selection()
	must(t, e.AppendParagraph())
	after := e.Document()
	if len(after.Children) != 2 || !reflect.DeepEqual(after.Children[0], before.Children[0]) || after.Children[1].Kind != Paragraph {
		t.Fatal("尾部正文必须位于根节点并保留已有容器", after)
	}
	if e.Selection().Caret != (Position{Node: after.Children[1].ID}) {
		t.Fatal("尾部正文光标错误", e.Selection())
	}
	revision := e.Revision()
	must(t, e.AppendParagraph())
	if !reflect.DeepEqual(e.Document(), after) || e.Revision() != revision {
		t.Fatal("重复点击尾部不能新增段落")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
		t.Fatal("尾部正文必须一次完整撤销")
	}
	e = editorFor(t, Node{Kind: Paragraph, Text: "body"})
	must(t, e.Toggle(AttrBold))
	revision, after = e.Revision(), e.Document()
	history := len(e.undo)
	must(t, e.AppendParagraph())
	if e.Selection().Caret.Offset != 4 || e.Revision() != revision || !reflect.DeepEqual(e.Document(), after) || len(e.undo) != history {
		t.Fatal("已有正文只能移动光标")
	}
}

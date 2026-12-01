package document

import (
	"fmt"
	"reflect"
	"testing"
)

// A structural backspace must retain every text leaf and caret, and make one
// atomic history entry even when splitting surrounding containers or lists.
func structuralBackspace(t *testing.T, e *Editor, want ...Node) {
	t.Helper()
	before, sel, projection, rev := e.Document(), e.Selection(), e.Projection(), e.Revision()
	must(t, e.Delete(false))
	assertTree(t, e.Document(), want...)
	must(t, e.Document().Validate())
	after := e.Document()
	p := e.Projection()
	if e.Selection() != sel || p.Text != projection.Text || len(p.Leaves) != len(projection.Leaves) || e.Revision() != rev+1 {
		t.Fatal("structural backspace changed content/selection or was not one edit")
	}
	for i, l := range p.Leaves {
		if l.Node.ID != projection.Leaves[i].Node.ID {
			t.Fatal("structural backspace replaced a text node")
		}
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
		t.Fatal("undo did not restore structure and caret")
	}
	if !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != sel {
		t.Fatal("redo did not restore structural backspace")
	}
}

func TestBackspaceHeadingsPreservesRichContent(t *testing.T) {
	for level := 1; level <= 6; level++ {
		for _, prefix := range []bool{false, true} {
			for _, empty := range []bool{false, true} {
				t.Run(fmt.Sprintf("h%d/prefix=%t/empty=%t", level, prefix, empty), func(t *testing.T) {
					heading := Node{Kind: Heading, Level: level, Alignment: AlignCenter}
					if !empty {
						heading.Text = "甲" + ObjectText + "乙"
						heading.Spans = []Span{{Start: 0, End: len(heading.Text), Bold: true}}
						heading.Inlines = []Inline{{Offset: 3, Kind: ImageInline, Source: "kept.png", Text: "替代文字"}}
					}
					nodes := []Node{heading, paragraph("after")}
					index := 0
					if prefix {
						nodes = append([]Node{paragraph("before")}, nodes...)
						index = 1
					}
					e := editorFor(t, nodes...)
					selectLeaf(t, e, index, 0, 0)
					if empty {
						before, selection := e.Document(), e.Selection()
						must(t, e.Delete(false))
						want := cloneNodes(nodes)
						want[index].Kind, want[index].Level, want[index].Alignment = Paragraph, 0, AlignDefault
						assertTree(t, e.Document(), want...)
						after := e.Document()
						if !e.Undo() || !reflect.DeepEqual(before, e.Document()) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(after, e.Document()) {
							t.Fatal("empty heading deletion history")
						}
						return
					}
					want := cloneNodes(nodes)
					want[index].Alignment = AlignDefault
					structuralBackspace(t, e, want...)
					want[index].Kind = Paragraph
					want[index].Level = 0
					structuralBackspace(t, e, want...)
				})
			}
		}
	}
}

func TestBackspaceQuoteFirstParagraphPreservesRemainder(t *testing.T) {
	for _, prefix := range []bool{false, true} {
		for _, text := range []string{"", "引用文字"} {
			q := Node{Kind: Quote, Children: []Node{paragraph(text), paragraph("keep")}}
			nodes := []Node{q, paragraph("after")}
			index := 0
			want := []Node{paragraph(text), {Kind: Quote, Children: []Node{paragraph("keep")}}, paragraph("after")}
			if prefix {
				nodes = append([]Node{paragraph("before")}, nodes...)
				want = append([]Node{paragraph("before")}, want...)
				index = 1
			}
			e := editorFor(t, nodes...)
			selectLeaf(t, e, index, 0, 0)
			structuralBackspace(t, e, want...)
		}
	}
	e := editorFor(t, Node{Kind: Quote, Children: []Node{paragraph("")}})
	structuralBackspace(t, e, paragraph(""))
}

func TestBackspaceNestedBlocksOneLayerAtATime(t *testing.T) {
	q := func(nodes ...Node) Node { return Node{Kind: Quote, Children: nodes} }
	e := editorFor(t, q(q(Node{Kind: Heading, Level: 2, Text: "title"}, paragraph("inner")), paragraph("outer")))
	structuralBackspace(t, e, q(q(paragraph("title"), paragraph("inner")), paragraph("outer")))
	structuralBackspace(t, e, q(paragraph("title"), q(paragraph("inner")), paragraph("outer")))
	structuralBackspace(t, e, paragraph("title"), q(q(paragraph("inner")), paragraph("outer")))
	e = editorFor(t, bullet(item(q(paragraph("a"), paragraph("b")), paragraph("c")), item(paragraph("d"))))
	structuralBackspace(t, e, bullet(item(paragraph("a"), q(paragraph("b")), paragraph("c")), item(paragraph("d"))))
	structuralBackspace(t, e, paragraph("a"), q(paragraph("b")), paragraph("c"), bullet(item(paragraph("d"))))
	e = editorFor(t, q(bullet(item(paragraph("a")), item(paragraph("b")))))
	structuralBackspace(t, e, q(paragraph("a"), bullet(item(paragraph("b")))))
	structuralBackspace(t, e, paragraph("a"), q(bullet(item(paragraph("b")))))
	e = editorFor(t, bullet(item(Node{Kind: Heading, Level: 3, Text: "title"})))
	structuralBackspace(t, e, bullet(item(paragraph("title"))))
	structuralBackspace(t, e, paragraph("title"))
}

func TestBackspaceListItemsKeepsNumberingAndContents(t *testing.T) {
	for _, kind := range []Kind{BulletList, OrderedList} {
		for index := 0; index < 3; index++ {
			for _, empty := range []bool{false, true} {
				t.Run(fmt.Sprintf("kind=%v/item=%d/empty=%t", kind, index, empty), func(t *testing.T) {
					list := Node{Kind: kind, Start: 7, Tight: true, Children: []Node{item(paragraph("a")), item(paragraph("b")), item(paragraph("c"))}}
					if kind == BulletList {
						list.Start = 1
					}
					if empty {
						list.Children[index].Children[0].Text = ""
					}
					list.Children[index].Children = append(list.Children[index].Children, paragraph("continuation"), bullet(item(paragraph("nested"))))
					e := editorFor(t, paragraph("before"), list, paragraph("after"))
					selectLeaf(t, e, index+1, 0, 0)
					want := []Node{paragraph("before")}
					if index > 0 {
						head := list
						head.Children = cloneNodes(list.Children[:index])
						want = append(want, head)
					}
					want = append(want, cloneNodes(list.Children[index].Children)...)
					if index < 2 {
						tail := list
						tail.Children = cloneNodes(list.Children[index+1:])
						if kind == OrderedList {
							tail.Start += index + 1
						}
						want = append(want, tail)
					}
					want = append(want, paragraph("after"))
					if index > 0 {
						joined := list
						joined.Children = cloneNodes(list.Children)
						joined.Children[index-1].Children = append(joined.Children[index-1].Children, joined.Children[index].Children...)
						joined.Children = append(joined.Children[:index], joined.Children[index+1:]...)
						joined.Tight = false
						if !empty {
							for i := 1; i < len(joined.Children); i++ {
								joined.Children[i].BlankBefore = true
							}
						}
						want = []Node{paragraph("before"), joined, paragraph("after")}
					}
					structuralBackspace(t, e, want...)
				})
			}
		}
		e := editorFor(t, Node{Kind: kind, Start: 4, Children: []Node{item(paragraph(""))}})
		structuralBackspace(t, e, paragraph(""))
	}
}

func TestBackspaceNestedListLiftsOneLevel(t *testing.T) {
	ordered := func(start int, nodes ...Node) Node {
		return Node{Kind: OrderedList, Start: start, Tight: true, Children: nodes}
	}
	for _, nestedIndex := range []int{0, 1} {
		e := editorFor(t, ordered(4, item(paragraph("parent"), ordered(8, item(paragraph("a")), item(paragraph("b")), item(paragraph("c"))), paragraph("continuation")), item(paragraph("next"))))
		selectLeaf(t, e, nestedIndex+1, 0, 0)
		if nestedIndex == 0 {
			structuralBackspace(t, e, ordered(4, item(paragraph("parent"), paragraph("a"), ordered(9, item(paragraph("b")), item(paragraph("c"))), paragraph("continuation")), item(paragraph("next"))))
		} else {
			nested := ordered(8, item(paragraph("a"), paragraph("b")), item(paragraph("c")))
			nested.Tight = false
			nested.Children[1].BlankBefore = true
			structuralBackspace(t, e, ordered(4, item(paragraph("parent"), nested, paragraph("continuation")), item(paragraph("next"))))
		}
	}
}

func TestBackspaceKeepsOrdinaryDeletionBehavior(t *testing.T) {
	e := editorFor(t, Node{Kind: Heading, Level: 2, Text: "甲乙"})
	selectLeaf(t, e, 0, 3, 3)
	must(t, e.Delete(false))
	assertTree(t, e.Document(), Node{Kind: Heading, Level: 2, Text: "乙"})
	e = editorFor(t, Node{Kind: Heading, Level: 2, Text: "abc"})
	selectLeaf(t, e, 0, 0, 1)
	must(t, e.Delete(false))
	assertTree(t, e.Document(), Node{Kind: Heading, Level: 2, Text: "bc"})
	e = editorFor(t, Node{Kind: Heading, Level: 2, Text: "abc"})
	must(t, e.Delete(true))
	assertTree(t, e.Document(), Node{Kind: Heading, Level: 2, Text: "bc"})
	e = editorFor(t, Node{Kind: Quote, Children: []Node{paragraph("a"), paragraph("b")}})
	selectLeaf(t, e, 1, 0, 0)
	must(t, e.Delete(false))
	assertTree(t, e.Document(), Node{Kind: Quote, Children: []Node{paragraph("ab")}})
	e = editorFor(t, bullet(item(paragraph("a"), paragraph("b")), item(paragraph("c"))))
	selectLeaf(t, e, 1, 0, 0)
	must(t, e.Delete(false))
	assertTree(t, e.Document(), bullet(item(paragraph("ab")), item(paragraph("c"))))
	e = editorFor(t, paragraph(""))
	must(t, e.Delete(false))
	if e.CanUndo() {
		t.Fatal("document start gained an empty edit")
	}
}

func TestBackspaceFormattingPrecedesAdjacentTableSelection(t *testing.T) {
	table := Node{Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Text: "cell"}}}}}
	for _, n := range []Node{{Kind: Heading, Level: 2, Text: "text"}, {Kind: Quote, Children: []Node{paragraph("text")}}, bullet(item(paragraph("text"))), {Kind: OrderedList, Start: 4, Children: []Node{item(paragraph("text"))}}} {
		e := editorFor(t, table, n)
		selectLeaf(t, e, 1, 0, 0)
		if e.TableAtBoundary(false) != 0 {
			t.Fatal("format removal selected previous table")
		}
		structuralBackspace(t, e, table, paragraph("text"))
		if e.TableAtBoundary(false) != e.Document().Children[0].ID {
			t.Fatal("plain paragraph lost table boundary selection")
		}
	}
	e := editorFor(t, Node{Kind: Quote, Children: []Node{bullet(item(table))}})
	before := e.Document()
	if e.TableAtBoundary(false) == 0 {
		t.Fatal("table start lost structural selection")
	}
	must(t, e.Delete(false))
	if !reflect.DeepEqual(e.Document(), before) || e.CanUndo() {
		t.Fatal("cell backspace unwrapped outer containers")
	}
}

func TestBackspaceClearsAlignmentBeforeJoining(t *testing.T) {
	for _, a := range []Alignment{AlignCenter, AlignRight} {
		for _, prefix := range []bool{false, true} {
			for _, empty := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d/prefix=%t/empty=%t", a, prefix, empty), func(t *testing.T) {
					n := Node{Kind: Paragraph, Alignment: a}
					if !empty {
						n.Text = "甲" + ObjectText + "乙"
						n.Spans = []Span{{Start: 0, End: len(n.Text), Bold: true, Link: "https://example.test"}}
						n.Inlines = []Inline{{Kind: ImageInline, Offset: 3, Source: "kept.png", Text: "picture"}}
					}
					nodes := []Node{n, paragraph("after")}
					index := 0
					if prefix {
						nodes = append([]Node{paragraph("before")}, nodes...)
						index = 1
					}
					e := editorFor(t, nodes...)
					selectLeaf(t, e, index, 0, 0)
					want := cloneNodes(nodes)
					want[index].Alignment = AlignDefault
					structuralBackspace(t, e, want...)
					// The next key resumes normal joining/no-op behavior, without another reset.
					must(t, e.Delete(false))
					if prefix {
						if len(e.Document().Children) != len(nodes)-1 || e.Document().Children[0].Text != "before"+n.Text {
							t.Fatal("second backspace did not join")
						}
					}
				})
			}
		}
	}
}
func TestBackspaceAlignmentPrecedesContainersAndTasks(t *testing.T) {
	for _, kind := range []Kind{Quote, BulletList, OrderedList} {
		n := Node{Kind: Paragraph, Text: "aligned", Alignment: AlignRight}
		var root Node
		if kind == Quote {
			root = Node{Kind: Quote, Children: []Node{n, paragraph("keep")}}
		} else {
			root = Node{Kind: kind, Start: 1, Children: []Node{item(n), item(paragraph("keep"))}}
		}
		e := editorFor(t, root)
		want := cloneNodes([]Node{root})
		if kind == Quote {
			want[0].Children[0].Alignment = AlignDefault
		} else {
			want[0].Children[0].Children[0].Alignment = AlignDefault
		}
		structuralBackspace(t, e, want...)
		must(t, e.Delete(false))
		if e.Document().Children[0].Kind != Paragraph {
			t.Fatal("second backspace did not exit container", kind)
		}
	}
	task := Node{Kind: BulletList, Children: []Node{{Kind: ListItem, Task: TaskChecked, Children: []Node{{Text: "task", Alignment: AlignCenter}}}}}
	e := editorFor(t, task)
	want := cloneNodes([]Node{task})
	want[0].Children[0].Children[0].Alignment = AlignDefault
	structuralBackspace(t, e, want...)
	must(t, e.Delete(false))
	if e.Document().Children[0].Kind != Paragraph || e.Document().Children[0].Text != "task" {
		t.Fatal("task did not exit after clearing alignment")
	}
}
func TestAlignmentBackspaceKeepsOrdinaryDeletion(t *testing.T) {
	for _, a := range []Alignment{AlignCenter, AlignRight} {
		for _, tc := range []struct {
			start, end int
			forward    bool
			want       string
		}{{1, 1, false, "bc"}, {0, 1, false, "bc"}, {0, 0, true, "bc"}, {3, 3, false, "ab"}} {
			e := editorFor(t, Node{Text: "abc", Alignment: a})
			selectLeaf(t, e, 0, tc.start, tc.end)
			must(t, e.Delete(tc.forward))
			assertTree(t, e.Document(), Node{Text: tc.want, Alignment: a})
		}
	}
	for _, a := range []Alignment{AlignDefault, AlignLeft} {
		e := editorFor(t, Node{Alignment: a})
		before := e.Revision()
		must(t, e.Delete(false))
		if e.CanUndo() || e.Revision() != before {
			t.Fatal("left-aligned empty paragraph gained an invisible reset")
		}
	}
}
func TestAlignmentResetBeforeAdjacentTableSelection(t *testing.T) {
	table := selectionTable()
	e := editorFor(t, table, Node{Text: "after", Alignment: AlignCenter})
	selectLeaf(t, e, 4, 0, 0)
	if e.TableAtBoundary(false) != 0 {
		t.Fatal("centered paragraph selected the preceding table")
	}
	structuralBackspace(t, e, table, paragraph("after"))
	if e.TableAtBoundary(false) != e.Document().Children[0].ID {
		t.Fatal("default paragraph lost normal table boundary")
	}
	e = editorFor(t, table)
	selectLeaf(t, e, 0, 0, 0)
	before := e.Document()
	must(t, e.Delete(false))
	assertTree(t, e.Document(), before.Children...)
	if e.CanUndo() || e.Document().Children[0].Alignments[1] != AlignRight {
		t.Fatal("cell backspace changed column alignment")
	}
}

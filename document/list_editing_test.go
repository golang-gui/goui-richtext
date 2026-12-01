package document

import (
	"fmt"
	"reflect"
	"testing"
)

func TestEmptyListItemEnterExitsList(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind Kind
		task TaskState
	}{{"bullet", BulletList, NotTask}, {"ordered", OrderedList, NotTask}, {"task", BulletList, TaskChecked}} {
		t.Run(tc.name, func(t *testing.T) {
			first, empty := item(paragraph("first")), item(paragraph(""))
			first.Task, empty.Task = tc.task, tc.task
			e := editorFor(t, Node{Kind: tc.kind, Start: 7, Tight: true, Children: []Node{first, empty}})
			selectLeaf(t, e, 1, 0, 0)
			before := e.Document()
			must(t, e.Split())
			after := e.Document()
			list := after.Children[0]
			if len(after.Children) != 2 || list.Kind != tc.kind || list.Start != 7 || len(list.Children) != 1 || after.Children[1].Kind != Paragraph || after.Children[1].Text != "" || e.Selection().Caret.Node != after.Children[1].ID {
				t.Fatal("empty item did not exit the list", after)
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("empty continuation is not a single history step")
			}
		})
	}
}

func TestEmptyFirstListItemCreatesChild(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind Kind
		task TaskState
	}{{"bullet", BulletList, NotTask}, {"ordered", OrderedList, NotTask}, {"task", BulletList, TaskChecked}} {
		t.Run(tc.name, func(t *testing.T) {
			first := item(paragraph(""))
			first.Task = tc.task
			e := editorFor(t, Node{Kind: tc.kind, Start: 1, Tight: true, Children: []Node{first}})
			before, selection := e.Document(), e.Selection()
			if !e.State().CanIndent {
				t.Fatal("empty first item did not offer a child")
			}
			must(t, e.Indent(true))
			after := e.Document()
			parent := after.Children[0].Children[0]
			child := parent.Children[1]
			wantTask := NotTask
			if tc.task != NotTask {
				wantTask = TaskUnchecked
			}
			if len(parent.Children) != 2 || parent.Children[0].Text != "" || parent.Task != tc.task || child.Kind != tc.kind || len(child.Children) != 1 || child.Children[0].Task != wantTask || e.Selection().Caret.Node != child.Children[0].Children[0].ID {
				t.Fatal("empty first item lost parent or child", after)
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("child creation did not preserve undo/selection")
			}
		})
	}
}

func TestEnterOnEmptyParentMovesChildrenWithRightParent(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph(""), bullet(item(paragraph("child")))), item(paragraph("after"))))
	selectLeaf(t, e, 0, 0, 0)
	before := e.Document()
	must(t, e.Split())
	list := e.Document().Children[0]
	if len(list.Children) != 3 || len(list.Children[0].Children) != 1 || len(list.Children[1].Children) != 2 || list.Children[1].Children[1].Children[0].Children[0].Text != "child" || list.Children[1].Children[0].Text != "" || list.Children[2].Children[0].Text != "after" || e.Selection().Caret.Node != list.Children[1].Children[0].ID {
		t.Fatal("continuing an empty parent moved its children", list)
	}
	must(t, e.Delete(false))
	if !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("Backspace did not rejoin the empty parent", e.Document())
	}
	if !e.Undo() {
		t.Fatal("empty parent merge did not undo")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("empty parent continuation did not undo")
	}
}

func TestBackspaceEmptyNestedTaskRemovesMarker(t *testing.T) {
	task := item(paragraph(""))
	task.Task = TaskChecked
	e := editorFor(t, bullet(item(paragraph("parent"), bullet(task))))
	selectLeaf(t, e, 1, 0, 0)
	before := e.Document()
	must(t, e.Delete(false))
	list := e.Document().Children[0]
	if len(list.Children) != 1 || len(list.Children[0].Children) != 2 || list.Children[0].Children[1].Kind != Paragraph || list.Children[0].Children[1].Text != "" {
		t.Fatal("empty nested task did not become a continuation", list)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("nested task backspace did not restore structure")
	}
}

func TestEmptyListExitDoesNotRenumberFollowingIndependentList(t *testing.T) {
	for _, kind := range []Kind{BulletList, OrderedList} {
		e := editorFor(t, Node{Kind: kind, Start: 1, Tight: true, Children: []Node{item(paragraph("Alpha")), item(paragraph(""))}}, Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{item(paragraph("Keep"))}})
		selectLeaf(t, e, 1, 0, 0)
		before := e.Document()
		must(t, e.Split())
		after := e.Document()
		last := after.Children[len(after.Children)-1]
		if !reflect.DeepEqual(last, before.Children[1]) {
			t.Fatal("exiting one list changed an independent following list", last)
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("independent-list preservation broke history")
		}
	}
}

func TestIndentAcrossAdjacentListsPreservesRichItemsAndHistory(t *testing.T) {
	for _, kind := range []Kind{BulletList, OrderedList} {
		for _, context := range []string{"root", "quote", "parent-item"} {
			t.Run(fmt.Sprintf("%d/%s", kind, context), func(t *testing.T) {
				left := Node{Kind: kind, Marker: '-', Start: 7, Tight: true, Children: []Node{item(paragraph("A")), item(paragraph("B"))}}
				rich := paragraph("中" + ObjectText + "文")
				rich.Spans = []Span{{Start: 0, End: 3, Bold: true}}
				rich.Inlines = []Inline{{Offset: 3, Kind: ImageInline, Source: "keep.png", Text: "image"}}
				right := Node{Kind: kind, Marker: '*', Start: 12, Tight: true, Children: []Node{item(rich, bullet(item(paragraph("child")))), item(paragraph("tail"))}}
				if kind == OrderedList {
					left.Marker = '.'
					right.Marker = ')'
				}
				nodes := []Node{left, right}
				if context == "quote" {
					nodes = []Node{{Kind: Quote, Children: nodes}}
				}
				if context == "parent-item" {
					nodes = []Node{bullet(item(append([]Node{paragraph("parent")}, nodes...)...))}
				}
				e := editorFor(t, nodes...)
				ls := e.Projection().Leaves
				at := 2
				if context == "parent-item" {
					at++
				}
				selectLeaf(t, e, at, 3, 3)
				before, selection := e.Document(), e.Selection()
				if !e.State().CanIndent {
					t.Fatal("adjacent first item advertised unavailable")
				}
				must(t, e.Indent(true))
				after := e.Document()
				if e.Selection() != selection || e.Projection().Text != before.Project().Text {
					t.Fatal("indent changed reading order/caret")
				}
				leaves := after.Project().Leaves
				if len(leaves[at].Ancestors) != len(ls[at].Ancestors)+2 || !reflect.DeepEqual(leaves[at].Node, ls[at].Node) || !reflect.DeepEqual(leaves[at+1].Node, ls[at+1].Node) {
					t.Fatal("indent lost marks, image or descendants")
				}
				if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
					t.Fatal("indent not atomic")
				}
				if !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != selection {
					t.Fatal("redo changed indent")
				}
			})
		}
	}
}

func TestListBoundaryIndentNeverCrossesOtherContainers(t *testing.T) {
	list := func(s string) Node { return bullet(item(paragraph(s))) }
	for _, nodes := range [][]Node{
		{list("left"), paragraph(""), list("right")},
		{list("left"), {Kind: Quote, Children: []Node{list("right")}}},
		{{Kind: Quote, Children: []Node{list("left")}}, list("right")},
		{list("left"), {Kind: OrderedList, Start: 1, Children: []Node{item(paragraph("right"))}}},
	} {
		e := editorFor(t, nodes...)
		ls := e.Projection().Leaves
		selectLeaf(t, e, len(ls)-1, 0, 0)
		if e.State().CanIndent {
			t.Fatal("indent crossed a real paragraph, quote or list kind", nodes)
		}
	}
}

func TestContinuationEnterKeepsParentThenStartsSibling(t *testing.T) {
	for _, kind := range []Kind{BulletList, OrderedList} {
		for _, task := range []TaskState{NotTask, TaskChecked} {
			first := item(paragraph("Parent"), bullet(item(paragraph("Child"))), paragraph("Continuation"))
			first.Task = task
			e := editorFor(t, Node{Kind: kind, Start: 7, Tight: false, Children: []Node{first, item(paragraph("Tail"))}})
			selectLeaf(t, e, 2, len("Continuation"), len("Continuation"))
			before, sel := e.Document(), e.Selection()
			must(t, e.Split())
			entered := e.Document()
			list := entered.Children[0]
			if len(list.Children) != 2 || len(list.Children[0].Children) != 4 || list.Children[0].Children[3].Kind != Paragraph || list.Children[0].Children[3].Text != "" || !reflect.DeepEqual(list.Children[1], before.Children[0].Children[1]) {
				t.Fatal("continuation Enter split the parent item", entered)
			}
			blank := list.Children[0].Children[3]
			must(t, e.Split())
			after := e.Document()
			list = after.Children[0]
			wantTask := NotTask
			if task != NotTask {
				wantTask = TaskUnchecked
			}
			if len(list.Children) != 3 || len(list.Children[0].Children) != 3 || list.Children[1].Task != wantTask || !reflect.DeepEqual(list.Children[1].Children, []Node{blank}) || e.Selection().Caret.Node != blank.ID || !reflect.DeepEqual(list.Children[2], before.Children[0].Children[1]) {
				t.Fatal("empty continuation did not start a sibling", after)
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), entered) || !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
				t.Fatal("continuation history did not restore each step")
			}
			if !e.Redo() || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("continuation redo changed structure")
			}
		}
	}
}

func TestOutdentContinuationSplitsAroundUnselectedContent(t *testing.T) {
	for _, kind := range []Kind{BulletList, OrderedList} {
		for _, quoted := range []bool{false, true} {
			list := Node{Kind: kind, Start: 7, Tight: false, Children: []Node{
				item(paragraph("Parent"), bullet(item(paragraph("Child"))), paragraph("Selected"), paragraph("Keep")),
				item(paragraph("Tail")),
			}}
			root := list
			if quoted {
				root = Node{Kind: Quote, Children: []Node{list}}
			}
			e := editorFor(t, root)
			selectLeaf(t, e, 2, 1, 4)
			before, selection := e.Document(), e.Selection()
			must(t, e.Indent(false))
			after := e.Document()
			nodes := after.Children
			original := before.Children[0]
			if quoted {
				nodes, original = nodes[0].Children, original.Children[0]
			}
			if len(nodes) != 3 || nodes[0].Kind != kind || nodes[1].Text != "Selected" || nodes[2].Kind != kind ||
				!reflect.DeepEqual(nodes[0].Children[0].Children, original.Children[0].Children[:2]) ||
				!reflect.DeepEqual(nodes[2].Children[0].Children, original.Children[0].Children[3:]) ||
				!reflect.DeepEqual(nodes[2].Children[1], original.Children[1]) || e.Selection() != selection {
				t.Fatal("outdent changed preceding or following content", after, e.Selection())
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("outdent did not retain each history state")
			}
		}
	}
}

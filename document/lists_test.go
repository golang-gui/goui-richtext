package document

import (
	"errors"
	"reflect"
	"testing"
)

func paragraph(text string) Node { return Node{Kind: Paragraph, Text: text} }
func item(nodes ...Node) Node    { return Node{Kind: ListItem, Children: nodes} }
func bullet(nodes ...Node) Node {
	return Node{Kind: BulletList, Start: 1, Tight: true, Children: nodes}
}

func assertTree(t *testing.T, got Document, want ...Node) {
	t.Helper()
	stripIDs := func(ns []Node) []Node {
		out := cloneNodes(ns)
		var walk func([]Node)
		walk = func(nodes []Node) {
			for i := range nodes {
				nodes[i].ID = 0
				walk(nodes[i].Children)
			}
		}
		walk(out)
		return out
	}
	if !reflect.DeepEqual(stripIDs(got.Children), stripIDs(want)) {
		t.Fatalf("structure\n got: %#v\nwant: %#v", stripIDs(got.Children), stripIDs(want))
	}
}

func TestDeleteTaskListGapRejoinsItems(t *testing.T) {
	for _, tc := range []struct {
		name                string
		anchor, caret, want int
		forward, cut        bool
	}{
		{"backspace in gap", 1, 1, 0, false, false},
		{"delete in gap", 1, 1, 2, true, false},
		{"delete from left", 0, 0, 0, true, false},
		{"backspace from right", 2, 2, 2, false, false},
		{"selected gap", 0, 2, 2, true, false},
		{"cut gap with reverse selection", 2, 0, 2, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second, third := item(paragraph("first")), item(paragraph("second")), item(paragraph("third"))
			first.Task, second.Task, third.Task = TaskChecked, TaskUnchecked, TaskChecked
			e := editorFor(t, Node{Kind: Quote, Children: []Node{bullet(first, second, third)}})
			original := e.Document()
			selectLeaf(t, e, 0, 5, 5)
			must(t, e.Split())
			must(t, e.Split())
			leaves := e.Projection().Leaves
			pos := func(i int) Position {
				var offset int
				if i == 0 {
					offset = len(leaves[i].Node.Text)
				}
				return Position{Node: leaves[i].Node.ID, Offset: offset}
			}
			sel := Selection{Anchor: pos(tc.anchor), Caret: pos(tc.caret)}
			must(t, e.SetSelection(sel))
			separated := e.Document()
			if tc.cut {
				must(t, e.InsertText("", false))
			} else {
				must(t, e.Delete(tc.forward))
			}
			want := Selection{Anchor: pos(tc.want), Caret: pos(tc.want)}
			if !reflect.DeepEqual(e.Document(), original) || e.Selection() != want {
				t.Fatal("gap deletion did not restore one list with the original tasks", e.Document(), e.Selection())
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), separated) || e.Selection() != sel ||
				!e.Redo() || !reflect.DeepEqual(e.Document(), original) || e.Selection() != want {
				t.Fatal("undo/redo did not restore the complete split or merged state")
			}
		})
	}
}

func TestDeleteTaskListGapBesideEmptyTask(t *testing.T) {
	left, right := item(paragraph("")), item(paragraph(""))
	left.Task, right.Task = TaskChecked, TaskUnchecked
	e := editorFor(t, bullet(left), paragraph(""), paragraph(""), bullet(right))
	selectLeaf(t, e, 0, 0, 0)
	must(t, e.Delete(true))
	assertTree(t, e.Document(), bullet(left), paragraph(""), bullet(right))
	must(t, e.Delete(true))
	assertTree(t, e.Document(), bullet(left, right))
	if !e.Undo() {
		t.Fatal("gap deletion did not undo")
	}
	leaves := e.Projection().Leaves
	must(t, e.SetSelection(Selection{Position{Node: leaves[0].Node.ID}, Position{Node: leaves[2].Node.ID}}))
	must(t, e.Delete(true))
	assertTree(t, e.Document(), paragraph(""))
}

func TestIndentSelectionMovesConsecutiveItemsAndRestoresFullHistory(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "forward", true: "reverse"}[reverse], func(t *testing.T) {
			e := editorFor(t, bullet(item(paragraph("A")), item(paragraph("BB")), item(paragraph("CC")), item(paragraph("D"))))
			before := e.Document()
			p := e.Projection()
			sel := Selection{Position{p.Leaves[1].Node.ID, 1}, Position{p.Leaves[3].Node.ID, 0}}
			if reverse {
				sel.Anchor, sel.Caret = sel.Caret, sel.Anchor
			}
			must(t, e.SetSelection(sel))
			if !e.State().CanIndent || e.State().BulletList != MarkOn {
				t.Fatal("valid range unavailable", e.State())
			}
			must(t, e.Indent(true))
			assertTree(t, e.Document(), bullet(item(paragraph("A"), bullet(item(paragraph("BB")), item(paragraph("CC")))), item(paragraph("D"))))
			nested := e.Document()
			if e.Selection() != sel || e.Projection().Text != p.Text {
				t.Fatal("indent lost positions, direction or text order")
			}
			must(t, e.Indent(false))
			if !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
				t.Fatal("batch outdent did not restore IDs and structure")
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), nested) || e.Selection() != sel || !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
				t.Fatal("batch commands were not atomic undo steps")
			}
			if !e.Redo() || !e.Redo() || !reflect.DeepEqual(e.Document(), before) {
				t.Fatal("batch redo changed structure")
			}
		})
	}
}

func TestNestedOutdentPreservesFollowingItemsAndParentContinuation(t *testing.T) {
	e := editorFor(t, bullet(
		item(paragraph("parent"), bullet(item(paragraph("A")), item(paragraph("B")), item(paragraph("C")), item(paragraph("D"))), paragraph("after")),
		item(paragraph("next"))))
	before := e.Document()
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[2].Node.ID, 0}, Position{p.Leaves[3].Node.ID, 1}}))
	sel := e.Selection()
	must(t, e.Indent(false))
	assertTree(t, e.Document(), bullet(
		item(paragraph("parent"), bullet(item(paragraph("A")))),
		item(paragraph("B")),
		item(paragraph("C"), bullet(item(paragraph("D"))), paragraph("after")),
		item(paragraph("next"))))
	if e.Projection().Text != p.Text || e.Selection() != sel || !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel {
		t.Fatal("nested outdent changed reading order, selection or undo")
	}
}

func TestTopLevelOutdentKeepsOrderedFragmentsAndFormatting(t *testing.T) {
	bold := Node{Kind: Heading, Level: 2, Text: "bold", Spans: []Span{{Start: 0, End: 4, Bold: true}}}
	e := editorFor(t, Node{Kind: OrderedList, Start: 7, Tight: false, Children: []Node{item(paragraph("A")), item(bold), item(paragraph("C")), item(paragraph("D"))}})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[1].Node.ID, 1}, Position{p.Leaves[2].Node.ID, 1}}))
	must(t, e.Indent(false))
	assertTree(t, e.Document(),
		Node{Kind: OrderedList, Start: 7, Children: []Node{item(paragraph("A"))}},
		bold, paragraph("C"),
		Node{Kind: OrderedList, Start: 10, Children: []Node{item(paragraph("D"))}})
}

func TestListConversionOnlyChangesSelectedItems(t *testing.T) {
	e := editorFor(t, Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{item(paragraph("A")), item(paragraph("B")), item(paragraph("C")), item(paragraph("D"))}})
	before := e.Document()
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[1].Node.ID, 0}, Position{p.Leaves[3].Node.ID, 0}}))
	sel := e.Selection()
	must(t, e.Wrap(BulletList))
	assertTree(t, e.Document(),
		Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{item(paragraph("A"))}},
		bullet(item(paragraph("B")), item(paragraph("C"))),
		Node{Kind: OrderedList, Start: 10, Tight: true, Children: []Node{item(paragraph("D"))}})
	if e.Selection() != sel || !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("partial list conversion lost selection or undo")
	}
	must(t, e.Wrap(OrderedList))
	assertTree(t, e.Document(),
		Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{item(paragraph("A"))}},
		paragraph("B"), paragraph("C"),
		Node{Kind: OrderedList, Start: 10, Tight: true, Children: []Node{item(paragraph("D"))}})
}

func TestIndentReusesSublistAndCarriesSelectedSubtrees(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("A"), bullet(item(paragraph("existing")))), item(paragraph("B"), bullet(item(paragraph("child")))), item(paragraph("C"))))
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[2].Node.ID, 0}, Position{p.Leaves[4].Node.ID, 1}}))
	must(t, e.Indent(true))
	assertTree(t, e.Document(), bullet(item(paragraph("A"), bullet(item(paragraph("existing")), item(paragraph("B"), bullet(item(paragraph("child")))), item(paragraph("C"))))))
}

func TestUnavailableListRangesLeaveAllStateUntouched(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("A"))), bullet(item(paragraph("B"))))
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[1].Node.ID, 1}}))
	before, sel, revision := e.Document(), e.Selection(), e.Revision()
	if e.State().CanList || e.State().CanIndent || e.State().CanOutdent {
		t.Fatal("unrelated lists exposed an available range")
	}
	for _, command := range []func() error{func() error { return e.Indent(true) }, func() error { return e.Indent(false) }, func() error { return e.Wrap(OrderedList) }} {
		if !errors.Is(command(), ErrUnavailable) || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || e.Revision() != revision || e.CanUndo() {
			t.Fatal("unavailable range modified editor state")
		}
	}
	selectLeaf(t, e, 0, 0, 0)
	if e.State().CanIndent || !errors.Is(e.Indent(true), ErrUnavailable) {
		t.Fatal("first item indented without a predecessor")
	}
}

func TestInsertListWrapsSelectedParagraphs(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind Kind
		task bool
	}{{"bullet", BulletList, false}, {"ordered", OrderedList, false}, {"task", BulletList, true}} {
		t.Run(tc.name, func(t *testing.T) {
			e := editorFor(t, paragraph("one"), paragraph("two"), paragraph("after"))
			p := e.Projection()
			sel := Selection{Anchor: Position{p.Leaves[0].Node.ID, 1}, Caret: Position{p.Leaves[2].Node.ID, 0}}
			must(t, e.SetSelection(sel))
			before := e.Document()
			if !e.State().CanInsertList {
				t.Fatal("selected paragraphs cannot be listed")
			}
			must(t, e.InsertList(tc.kind, tc.task))
			after := e.Document()
			list := after.Children[0]
			wantTask := NotTask
			if tc.task {
				wantTask = TaskUnchecked
			}
			if len(after.Children) != 2 || list.Kind != tc.kind || len(list.Children) != 2 || list.Children[0].Children[0].Text != "one" || list.Children[1].Children[0].Text != "two" || list.Children[0].Task != wantTask || list.Children[1].Task != wantTask || after.Children[1].Text != "after" || e.Selection() != sel {
				t.Fatal("inserting list changed the selection or unselected content", after)
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("list insertion is not one history step")
			}
		})
	}
}

func TestInsertListCreatesChildAndKeepsParent(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind Kind
		task bool
	}{{"bullet", BulletList, false}, {"ordered", OrderedList, false}, {"task", BulletList, true}} {
		t.Run(tc.name, func(t *testing.T) {
			parent := item(paragraph("parent"))
			parent.Task = TaskChecked
			e := editorFor(t, bullet(parent, item(paragraph("sibling"))))
			selectLeaf(t, e, 0, 1, 4)
			before, selection := e.Document(), e.Selection()
			must(t, e.InsertList(tc.kind, tc.task))
			after := e.Document()
			items := after.Children[0].Children
			childList := items[0].Children[1]
			child := childList.Children[0]
			wantTask := NotTask
			if tc.task {
				wantTask = TaskUnchecked
			}
			if len(items) != 2 || items[0].Task != TaskChecked || items[0].Children[0].Text != "parent" || items[1].Children[0].Text != "sibling" || childList.Kind != tc.kind || child.Task != wantTask || child.Children[0].Text != "" || e.Selection() != (Selection{Position{child.Children[0].ID, 0}, Position{child.Children[0].ID, 0}}) {
				t.Fatal("new child changed the parent or selection", after)
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("child insertion did not undo and redo atomically")
			}
			must(t, e.InsertList(tc.kind, tc.task))
			grandchild := e.Document().Children[0].Children[0].Children[1].Children[0].Children[1]
			if grandchild.Kind != tc.kind || grandchild.Children[0].Task != wantTask {
				t.Fatal("repeated insertion did not create a deeper child", grandchild)
			}
		})
	}
}

func TestInsertListAppendsAfterExistingChildren(t *testing.T) {
	existing := Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{item(paragraph("old"))}}
	parent := item(paragraph("parent"), existing)
	parent.Task = TaskChecked
	e := editorFor(t, bullet(parent, item(paragraph("after"))))
	selectLeaf(t, e, 0, 3, 3)
	must(t, e.InsertList(OrderedList, false))
	parent = e.Document().Children[0].Children[0]
	childList := parent.Children[1]
	if len(parent.Children) != 2 || childList.Start != 7 || len(childList.Children) != 2 || childList.Children[0].Children[0].Text != "old" || childList.Children[1].Children[0].Text != "" || parent.Task != TaskChecked {
		t.Fatal("same-type child list was not extended intact", parent)
	}
	selectLeaf(t, e, 0, 0, 0)
	must(t, e.InsertList(BulletList, true))
	parent = e.Document().Children[0].Children[0]
	if len(parent.Children) != 3 || parent.Children[1].Kind != OrderedList || parent.Children[2].Kind != BulletList || parent.Children[2].Children[0].Task != TaskUnchecked || parent.Children[1].Children[0].Children[0].Text != "old" {
		t.Fatal("mixed-type child was not appended after existing children", parent)
	}
}

func TestInsertListRejectsAmbiguousSelections(t *testing.T) {
	e := editorFor(t, bullet(item(paragraph("first"), bullet(item(paragraph("child")))), item(paragraph("second"))), paragraph("outside"))
	p := e.Projection()
	for _, selection := range []Selection{
		{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[2].Node.ID, 2}},
		{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[1].Node.ID, 2}},
		{Anchor: Position{p.Leaves[2].Node.ID, 0}, Caret: Position{p.Leaves[3].Node.ID, 2}},
	} {
		must(t, e.SetSelection(selection))
		before, revision := e.Document(), e.Revision()
		if e.State().CanInsertList || !errors.Is(e.InsertList(BulletList, false), ErrUnavailable) || e.Revision() != revision || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
			t.Fatal("ambiguous selection accepted list insertion", selection)
		}
	}
	code := editorFor(t, Node{Kind: CodeBlock, Text: "code"})
	if code.State().CanInsertList || !errors.Is(code.InsertList(BulletList, false), ErrUnavailable) {
		t.Fatal("code block accepted list insertion")
	}
}

func TestSetListIsIdempotentAndPreservesTaskStates(t *testing.T) {
	checked := item(paragraph("done"), bullet(item(paragraph("nested"))))
	checked.Task = TaskChecked
	unchecked := item(paragraph("todo"))
	unchecked.Task = TaskUnchecked
	list := Node{Kind: OrderedList, Start: 7, Tight: true, Children: []Node{checked, unchecked, item(paragraph("untouched"))}}
	e := editorFor(t, list)
	p := e.Projection()
	sel := Selection{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[3].Node.ID, 0}}
	must(t, e.SetSelection(sel))
	before, revision := e.Document(), e.Revision()
	must(t, e.SetList(OrderedList))
	if e.Revision() != revision || e.CanUndo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("reapplying a list type toggled it off or created history")
	}
	must(t, e.SetList(BulletList))
	after := e.Document()
	if len(after.Children) != 2 || after.Children[0].Kind != BulletList || after.Children[1].Kind != OrderedList || after.Children[1].Start != 9 || after.Children[0].Children[0].Task != TaskChecked || after.Children[0].Children[1].Task != TaskUnchecked || e.Selection() != sel || e.Projection().Text != p.Text {
		t.Fatal("list conversion lost task state, numbering or selection", after)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("list conversion did not share one undo/redo step")
	}
}

func TestClearTaskMarkersKeepsListsAndUnselectedNestedTasks(t *testing.T) {
	child := item(paragraph("child"))
	child.Task = TaskChecked
	parent := item(paragraph("parent"), bullet(child))
	parent.Task = TaskChecked
	next := item(paragraph("next"))
	next.Task = TaskUnchecked
	e := editorFor(t, Node{Kind: OrderedList, Start: 4, Children: []Node{parent, next}})
	selectLeaf(t, e, 0, 0, 0)
	before, sel := e.Document(), e.Selection()
	must(t, e.ClearTaskMarkers())
	after := e.Document()
	list := after.Children[0]
	if list.Kind != OrderedList || list.Start != 4 || list.Children[0].Task != NotTask || list.Children[0].Children[1].Children[0].Task != TaskChecked || list.Children[1].Task != TaskUnchecked || e.Selection() != sel {
		t.Fatal("clearing one task changed the list, another task or selection", after)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("clearing task markers did not preserve history")
	}
}

func TestClearTaskMarkersUsesHalfOpenRangeAndOneHistoryStep(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		first, second, last := item(paragraph("first")), item(paragraph("second")), item(paragraph("last"))
		first.Task, second.Task, last.Task = TaskChecked, TaskUnchecked, TaskChecked
		e := editorFor(t, Node{Kind: OrderedList, Start: 5, Children: []Node{first, second, last}})
		p := e.Projection()
		sel := Selection{Anchor: Position{p.Leaves[0].Node.ID, 0}, Caret: Position{p.Leaves[2].Node.ID, 0}}
		if reverse {
			sel.Anchor, sel.Caret = sel.Caret, sel.Anchor
		}
		must(t, e.SetSelection(sel))
		before := e.Document()
		must(t, e.ClearTaskMarkers())
		list := e.Document().Children[0]
		if list.Kind != OrderedList || list.Start != 5 || list.Children[0].Task != NotTask || list.Children[1].Task != NotTask || list.Children[2].Task != TaskChecked || e.Selection() != sel {
			t.Fatal("task marker conversion ignored the selected range", list)
		}
		after := e.Document()
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != sel || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("task marker conversion did not undo atomically")
		}
	}
}

func TestSetListAndClearTaskMarkersAvailability(t *testing.T) {
	e := editorFor(t, paragraph("body"))
	if e.SetList(Quote) == nil {
		t.Fatal("invalid list kind was accepted")
	}
	must(t, e.ClearTaskMarkers())
	if e.CanUndo() {
		t.Fatal("clearing nonexistent markers added history")
	}
	must(t, e.SetList(BulletList))
	if e.Document().Children[0].Kind != BulletList {
		t.Fatal("ordinary paragraph did not become a list")
	}
	code := editorFor(t, Node{Kind: CodeBlock, Text: "code"})
	before := code.Document()
	if !errors.Is(code.SetList(BulletList), ErrUnavailable) || !errors.Is(code.ClearTaskMarkers(), ErrUnavailable) || !reflect.DeepEqual(code.Document(), before) || code.CanUndo() {
		t.Fatal("code block accepted list operations")
	}
}

func TestSetListRejectsPartialCrossContainerSelection(t *testing.T) {
	e := editorFor(t, Node{Kind: Quote, Children: []Node{paragraph("untouched"), paragraph("selected")}}, paragraph("outside"))
	p := e.Projection()
	sel := Selection{Anchor: Position{p.Leaves[1].Node.ID, 0}, Caret: Position{p.Leaves[2].Node.ID, len(p.Leaves[2].Node.Text)}}
	must(t, e.SetSelection(sel))
	before, revision := e.Document(), e.Revision()
	if e.State().CanList || e.State().CanSetTaskList || !errors.Is(e.SetList(BulletList), ErrUnavailable) || !errors.Is(e.SetTaskList(), ErrUnavailable) || e.Revision() != revision || e.Selection() != sel || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("partial cross-container selection changed unselected content")
	}
}

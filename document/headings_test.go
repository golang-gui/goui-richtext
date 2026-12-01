package document

import (
	"fmt"
	"reflect"
	"testing"
)

func TestEnterBeforeHeadingRetainsHeadingAndHistory(t *testing.T) {
	for _, context := range []struct {
		name          string
		leaf          int
		before, after func(Node) []Node
	}{
		{"root", 0, func(h Node) []Node { return []Node{h, paragraph("after")} }, func(h Node) []Node { return []Node{paragraph(""), h, paragraph("after")} }},
		{"middle", 1, func(h Node) []Node { return []Node{paragraph("before"), h, paragraph("after")} }, func(h Node) []Node { return []Node{paragraph("before"), paragraph(""), h, paragraph("after")} }},
		{"quote", 0, func(h Node) []Node { return []Node{{Kind: Quote, Children: []Node{h, paragraph("after")}}} }, func(h Node) []Node {
			return []Node{{Kind: Quote, Children: []Node{paragraph(""), h, paragraph("after")}}}
		}},
		{"nested-quote", 0, func(h Node) []Node {
			return []Node{{Kind: Quote, Children: []Node{{Kind: Quote, Children: []Node{h, paragraph("after")}}, paragraph("outer")}}}
		}, func(h Node) []Node {
			return []Node{{Kind: Quote, Children: []Node{{Kind: Quote, Children: []Node{paragraph(""), h, paragraph("after")}}, paragraph("outer")}}}
		}},
		{"list", 0, func(h Node) []Node { return []Node{bullet(item(h, paragraph("tail")), item(paragraph("after")))} }, func(h Node) []Node {
			return []Node{bullet(item(paragraph("")), item(h, paragraph("tail")), item(paragraph("after")))}
		}},
		{"task", 0, func(h Node) []Node {
			n := item(h, paragraph("tail"))
			n.Task = TaskChecked
			return []Node{bullet(n, item(paragraph("after")))}
		}, func(h Node) []Node {
			a, b := item(paragraph("")), item(h, paragraph("tail"))
			a.Task, b.Task = TaskChecked, TaskUnchecked
			return []Node{bullet(a, b, item(paragraph("after")))}
		}},
	} {
		for level := 1; level <= 6; level++ {
			for _, alignment := range []Alignment{AlignDefault, AlignLeft, AlignCenter, AlignRight} {
				t.Run(fmt.Sprintf("%s/h%d/align=%d", context.name, level, alignment), func(t *testing.T) {
					h := Node{Kind: Heading, Level: level, Alignment: alignment, Text: "甲" + ObjectText + "乙", Spans: []Span{{Start: 0, End: 3, Bold: true}, {Start: 6, End: 9, Link: "https://example.test/", LinkTitle: "kept"}}, Inlines: []Inline{{Offset: 3, Kind: ImageInline, Source: "kept.png", Text: "kept"}}}
					e := editorFor(t, context.before(h)...)
					selectLeaf(t, e, context.leaf, 0, 0)
					before, selection := e.Document(), e.Selection()
					heading := before.Project().Leaves[context.leaf].Node
					must(t, e.Split())
					after := e.Document()
					assertTree(t, after, context.after(h)...)
					leaves := after.Project().Leaves
					if !reflect.DeepEqual(leaves[context.leaf+1].Node, heading) || !emptyProse(leaves[context.leaf].Node) || e.Selection() != selection || e.Revision() != 1 {
						t.Fatal("Enter changed the original heading or caret", leaves, e.Selection())
					}
					if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
						t.Fatal("undo did not restore exact heading and caret")
					}
					if !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != selection {
						t.Fatal("redo did not restore heading and caret")
					}
				})
			}
		}
	}
}

func emptyProse(n Node) bool {
	return n.Kind == Paragraph && n.Text == "" && n.Alignment == AlignDefault && len(n.Spans) == 0 && len(n.Inlines) == 0 && n.Level == 0
}

func TestRepeatedEnterBeforeHeadingAddsOneBlankEachTime(t *testing.T) {
	e := editorFor(t, Node{Kind: Heading, Level: 2, Text: "heading", Alignment: AlignCenter})
	heading, selection := e.Document().Children[0], e.Selection()
	for count := 1; count <= 3; count++ {
		must(t, e.Split())
		doc := e.Document()
		if len(doc.Children) != count+1 || !reflect.DeepEqual(doc.Children[count], heading) || e.Selection() != selection {
			t.Fatal("repeated Enter did not retain the heading", doc)
		}
		for _, n := range doc.Children[:count] {
			if !emptyProse(n) {
				t.Fatal("inserted blank inherited heading formatting", n)
			}
		}
	}
	for range 3 {
		if !e.Undo() {
			t.Fatal("missing individual Enter history")
		}
	}
	if !reflect.DeepEqual(e.Document().Children, []Node{heading}) || e.Selection() != selection || e.CanUndo() {
		t.Fatal("undo did not return to original heading")
	}
}

func TestHeadingMiddleEndAndEmptyEnterKeepExistingRules(t *testing.T) {
	for _, tc := range []struct {
		text        string
		offset      int
		left, right string
	}{
		{"heading", 3, "hea", "ding"},
		{"heading", 7, "heading", ""},
		{"", 0, "", ""},
	} {
		e := editorFor(t, Node{Kind: Heading, Level: 2, Text: tc.text, Alignment: AlignCenter})
		selectLeaf(t, e, 0, tc.offset, tc.offset)
		must(t, e.Split())
		right := paragraph(tc.right)
		if tc.offset > 0 && tc.offset < len(tc.text) {
			right.Kind, right.Level = Heading, 2
		}
		assertTree(t, e.Document(), Node{Kind: Heading, Level: 2, Text: tc.left, Alignment: AlignCenter}, right)
	}
}

func TestEnterAfterDeletingHeadingPrefixIsOneHistoryStep(t *testing.T) {
	e := editorFor(t, Node{Kind: Heading, Level: 2, Text: "drop keep", Alignment: AlignRight})
	selectLeaf(t, e, 0, 0, 5)
	before, selection := e.Document(), e.Selection()
	heading := before.Children[0]
	must(t, e.Split())
	after := e.Document()
	heading.Text = "keep"
	if len(after.Children) != 2 || !emptyProse(after.Children[0]) || !reflect.DeepEqual(after.Children[1], heading) {
		t.Fatal("Enter did not preserve the remaining heading", after)
	}
	pos := Position{Node: heading.ID}
	if e.Selection() != (Selection{pos, pos}) || !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
		t.Fatal("prefix deletion and split were not one undoable operation")
	}
}

func TestDeleteEmptyBeforeHeadingKeepsHeadingAndHistory(t *testing.T) {
	for _, context := range []struct {
		name  string
		blank int
		wrap  func(...Node) []Node
	}{
		{"root", 0, func(nodes ...Node) []Node { return nodes }},
		{"root-middle", 1, func(nodes ...Node) []Node { return append([]Node{paragraph("before")}, nodes...) }},
		{"quote", 0, func(nodes ...Node) []Node { return []Node{{Kind: Quote, Children: nodes}} }},
		{"list-item", 0, func(nodes ...Node) []Node { return []Node{bullet(item(nodes...), item(paragraph("next item")))} }},
	} {
		for level := 1; level <= 6; level++ {
			for _, alignment := range []Alignment{AlignDefault, AlignLeft, AlignCenter, AlignRight} {
				for _, empty := range []bool{false, true} {
					for _, forward := range []bool{false, true} {
						t.Run(fmt.Sprintf("%s/h%d/align=%d/empty=%t/forward=%t", context.name, level, alignment, empty, forward), func(t *testing.T) {
							heading := Node{Kind: Heading, Level: level, Alignment: alignment}
							if !empty {
								heading.Text = "甲" + ObjectText + "乙"
								heading.Spans = []Span{{Start: 0, End: 3, Bold: true}, {Start: 6, End: 9, Link: "https://example.test/", LinkTitle: "keep"}}
								heading.Inlines = []Inline{{Offset: 3, Kind: ImageInline, Source: "kept.png", Text: "image"}}
							}
							e := editorFor(t, context.wrap(paragraph(""), heading, paragraph("after"))...)
							index := context.blank + 1
							if forward {
								index--
							}
							selectLeaf(t, e, index, 0, 0)
							before, selection := e.Document(), e.Selection()
							original := before.Project().Leaves[context.blank+1].Node
							must(t, e.Delete(forward))
							after := e.Document()
							if empty && !forward {
								assertTree(t, after, context.wrap(paragraph(""), paragraph(""), paragraph("after"))...)
								original.Kind, original.Level, original.Alignment = Paragraph, 0, AlignDefault
							} else {
								assertTree(t, after, context.wrap(heading, paragraph("after"))...)
							}
							leaves := after.Project().Leaves
							pos := Position{Node: original.ID}
							index = context.blank
							if empty && !forward {
								index++
							}
							if !reflect.DeepEqual(leaves[index].Node, original) || e.Selection() != (Selection{pos, pos}) || e.Revision() != 1 {
								t.Fatal("deleting a blank changed the heading, caret or transaction count", leaves, e.Selection())
							}
							if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
								t.Fatal("one undo did not restore the blank and original caret")
							}
							if !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != (Selection{pos, pos}) {
								t.Fatal("redo did not restore the heading and caret")
							}
						})
					}
				}
			}
		}
	}
}

func TestDeleteEmptyBeforeEmptyFinalHeading(t *testing.T) {
	for _, forward := range []bool{false, true} {
		e := editorFor(t, paragraph(""), Node{Kind: Heading, Level: 3})
		heading := e.Document().Children[1]
		blank := e.Document().Children[0]
		index := 1
		if forward {
			index = 0
		}
		selectLeaf(t, e, index, 0, 0)
		must(t, e.Delete(forward))
		want := []Node{heading}
		if !forward {
			heading.Kind, heading.Level = Paragraph, 0
			want = []Node{blank, heading}
			if want[1].Kind != Paragraph {
				t.Fatal("empty heading survived backspace")
			}
		}
		if !reflect.DeepEqual(e.Document().Children, want) {
			t.Fatal("deleting a blank before an empty heading became select-all deletion", e.Document())
		}
	}
}

func TestDeleteMultipleEmptyParagraphsBeforeHeadingOneAtATime(t *testing.T) {
	for _, forward := range []bool{false, true} {
		e := editorFor(t, paragraph(""), paragraph(""), paragraph(""), Node{Kind: Heading, Level: 2, Text: "title", Alignment: AlignRight})
		original := e.Document().Children[3]
		for blanks := 3; blanks > 0; blanks-- {
			index := blanks
			if forward {
				index--
			}
			selectLeaf(t, e, index, 0, 0)
			must(t, e.Delete(forward))
			if nodes := e.Document().Children; len(nodes) != blanks || !reflect.DeepEqual(nodes[len(nodes)-1], original) {
				t.Fatal("a key removed more than one blank or changed the heading", nodes)
			}
		}
	}
}

func TestBlankHeadingDeletionDoesNotCrossContainers(t *testing.T) {
	for _, nodes := range [][]Node{
		{paragraph(""), {Kind: Quote, Children: []Node{{Kind: Heading, Level: 2, Text: "title"}}}},
		{{Kind: Quote, Children: []Node{paragraph("")}}, {Kind: Heading, Level: 2, Text: "title"}},
		{bullet(item(paragraph("")), item(Node{Kind: Heading, Level: 2, Text: "title"}))},
	} {
		for _, forward := range []bool{false, true} {
			e := editorFor(t, nodes...)
			index := 1
			if forward {
				index = 0
			}
			selectLeaf(t, e, index, 0, 0)
			before, selection := e.Document(), e.Selection()
			if handled, err := e.deleteEmptyBeforeHeading(forward); handled || err != nil || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
				t.Fatal("blank removal crossed a quote or list-item boundary", handled, err)
			}
		}
	}
}

func TestDeletingEmptyHeadingAtContainerStartKeepsCaretInside(t *testing.T) {
	for _, kind := range []Kind{Quote, ListItem} {
		inner := Node{Kind: kind, Children: []Node{{Kind: Heading, Level: 2, Alignment: AlignCenter}, paragraph("inside")}}
		if kind == ListItem {
			inner = bullet(inner)
		}
		e := editorFor(t, paragraph("outside"), inner, paragraph("tail"))
		selectLeaf(t, e, 1, 0, 0)
		before, selection := e.Document(), e.Selection()
		target := e.Projection().Leaves[1].Node.ID
		must(t, e.Delete(false))
		after := e.Document()
		if e.Selection() != (Selection{Position{Node: target}, Position{Node: target}}) || e.Projection().Text != "outside\n\ninside\ntail" {
			t.Fatal("empty heading moved caret outside its container", e.Selection(), after)
		}
		if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
			t.Fatal("empty heading deletion is not atomic")
		}
	}
}

func TestBackspaceAfterEmptyHeadingReturnsBeforeClearingFormat(t *testing.T) {
	for level := 1; level <= 6; level++ {
		for _, container := range []Kind{Paragraph, Quote, ListItem} {
			root := []Node{{Kind: Heading, Level: level}, paragraph("")}
			if container == Quote {
				root = []Node{{Kind: Quote, Children: root}}
			} else if container == ListItem {
				root = []Node{bullet(item(root...))}
			}
			e := editorFor(t, root...)
			selectLeaf(t, e, 1, 0, 0)
			before, selection := e.Document(), e.Selection()
			heading := e.Projection().Leaves[0].Node
			must(t, e.Delete(false))
			after := e.Document()
			leaves := e.Projection().Leaves
			if len(leaves) != 1 || !reflect.DeepEqual(leaves[0].Node, heading) || e.Selection() != (Selection{Position{Node: heading.ID}, Position{Node: heading.ID}}) {
				t.Fatal("Backspace cleared the empty heading before removing the following paragraph", after)
			}
			must(t, e.Delete(false))
			if e.Projection().Leaves[0].Node.Kind != Paragraph {
				t.Fatal("second Backspace did not clear the heading")
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), after) || !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
				t.Fatal("heading history lost a distinct editing step")
			}
		}
	}
}

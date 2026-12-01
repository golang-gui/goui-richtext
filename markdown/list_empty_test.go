package markdown

import (
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

type listShape struct {
	kind     document.Kind
	level    int
	start    int
	text     string
	task     document.TaskState
	children []listShape
}

// Source marker spelling and loose/tight layout can change when an empty
// nested item needs a blank separator; editable structure must not change.
func listShapes(nodes []document.Node) []listShape {
	var out []listShape
	for _, n := range nodes {
		s := listShape{kind: n.Kind, level: n.Level, text: n.Text, task: n.Task, children: listShapes(n.Children)}
		if n.Kind == document.OrderedList {
			s.start = n.Start
		}
		out = append(out, s)
	}
	return out
}

func TestEmptyParentAndNestedItemsRoundTrip(t *testing.T) {
	p := func(text string) document.Node { return document.Node{Kind: document.Paragraph, Text: text} }
	item := func(children ...document.Node) document.Node {
		return document.Node{Kind: document.ListItem, Children: children}
	}
	list := func(kind document.Kind, children ...document.Node) document.Node {
		return document.Node{Kind: kind, Start: 1, Tight: true, Children: children}
	}
	task := func(state document.TaskState, children ...document.Node) document.Node {
		return document.Node{Kind: document.ListItem, Task: state, Children: children}
	}
	for _, tc := range []struct {
		name string
		root document.Node
	}{
		{"empty-parent", list(document.BulletList, item(list(document.BulletList, item(p("one")), item(p("two")))))},
		{"empty-nested-bullets", list(document.BulletList, item(p("parent"), list(document.BulletList, item(p("")), item(p("")))), item(p("after")))},
		{"empty-nested-ordered", list(document.OrderedList, item(p("parent"), list(document.OrderedList, item(p("")), item(p("next")))))},
		{"multiple-levels", list(document.BulletList, item(p("outer"), list(document.BulletList, item(p("inner"), list(document.BulletList, item(p("")))))))},
		{"empty-parents", list(document.BulletList, item(list(document.OrderedList, item(list(document.BulletList, item(p("")))))))},
		{"task-parent-and-child", list(document.BulletList, task(document.TaskChecked, p(""), list(document.BulletList, task(document.TaskUnchecked, p("")), task(document.TaskChecked, p("next")))))},
		{"task-parent-with-empty-child", list(document.BulletList, task(document.TaskUnchecked, p("parent"), list(document.BulletList, task(document.TaskUnchecked, p("")))))},
		{"heading-parent", list(document.BulletList, item(document.Node{Kind: document.Heading, Level: 2, Text: "parent"}, list(document.BulletList, item(p("")))))},
		{"quote-parent", list(document.BulletList, item(document.Node{Kind: document.Quote, Children: []document.Node{p("parent")}}, list(document.BulletList, item(p("")))))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := document.New(tc.root)
			if err != nil {
				t.Fatal(err)
			}
			want := listShapes(doc.Children)
			raw, err := Export(doc)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := Parse([]byte(raw))
			if err != nil || !reflect.DeepEqual(listShapes(parsed.Children), want) {
				t.Fatalf("nested list changed: %q\nwant %#v\ngot %#v; %v", raw, want, listShapes(parsed.Children), err)
			}
			again, err := Export(parsed)
			if err != nil || again != raw {
				t.Fatalf("nested export was unstable: %q -> %q; %v", raw, again, err)
			}
		})
	}
}

func TestMarkerOnlyParentsHaveEditableLeaves(t *testing.T) {
	for _, raw := range []string{"- \n  - one\n  - two\n", "-\n  -\n    - one\n"} {
		doc, err := Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		leaves := doc.Project().Leaves
		if len(leaves) < 3 || leaves[0].Node.Kind != document.Paragraph || leaves[0].Node.Text != "" || len(leaves[0].Ancestors) != 2 {
			t.Fatalf("empty parent has no editable leaf: %q %#v", raw, leaves)
		}
	}
}

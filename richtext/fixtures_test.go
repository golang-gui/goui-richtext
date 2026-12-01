package richtext

import (
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func mustDocument(t *testing.T, nodes ...document.Node) document.Document {
	t.Helper()
	doc, err := document.New(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func testTable(alignments []document.Alignment, header []string, body ...[]string) document.Node {
	if alignments == nil {
		alignments = make([]document.Alignment, len(header))
	}
	table := document.Node{Kind: document.Table, Alignments: alignments}
	for i, row := range append([][]string{header}, body...) {
		cells := make([]document.Node, len(row))
		for j, text := range row {
			cells[j] = document.Node{Kind: document.TableCell, Text: text, Header: i == 0}
		}
		table.Children = append(table.Children, document.Node{Kind: document.TableRow, Children: cells})
	}
	return table
}

func testTaskList(task document.TaskState, paragraph document.Node) document.Node {
	return document.Node{
		Kind:   document.BulletList,
		Tight:  true,
		Marker: '-',
		Children: []document.Node{
			{Kind: document.ListItem, Task: task, Children: []document.Node{paragraph}},
		},
	}
}

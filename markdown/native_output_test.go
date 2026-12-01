package markdown

import (
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

// A native list with empty continuation paragraphs is still Markdown. Neither
// an exact-tree comparison nor a source projection may turn it into private HTML.
func TestNativeListEmptyParagraphsStayMarkdown(t *testing.T) {
	for _, kind := range []document.Kind{document.BulletList, document.OrderedList} {
		for _, task := range []document.TaskState{document.NotTask, document.TaskUnchecked} {
			for blanks := 1; blanks <= 3; blanks++ {
				p := func(s string) document.Node { return document.Node{Kind: document.Paragraph, Text: s} }
				item := func(ns ...document.Node) document.Node {
					return document.Node{Kind: document.ListItem, Task: task, Children: ns}
				}
				children := make([]document.Node, blanks+1)
				for i := range children {
					children[i] = p("")
				}
				d, err := document.New(document.Node{Kind: kind, Start: 7, Tight: false, Children: []document.Node{item(p("before")), item(children...), item(p("after"))}})
				if err != nil {
					t.Fatal(err)
				}
				raw, err := ExportEditingCanonical(d)
				if err != nil || strings.Contains(raw, "data-markdoc-") || strings.Contains(raw, "<ul") || strings.Contains(raw, "<ol") || strings.Contains(raw, "<li") || strings.Contains(raw, "<p") {
					t.Fatalf("native list became HTML: %q; %v", raw, err)
				}
				got, err := ParseEditing([]byte(raw))
				if err != nil || !EditingEquivalent(d, got) {
					t.Fatalf("empty list paragraphs lost: %q; %v\nwant %+v\ngot %+v", raw, err, d, got)
				}
			}
		}
	}
}

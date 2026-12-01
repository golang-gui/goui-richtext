package markdown

import (
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func TestEditingNestedListSpelling(t *testing.T) {
	for _, raw := range []string{
		"1. Parent\n   1. \n",
		"- parent\n  7. old\n  8. Next\n",
		"7. Parent\n\n   1. Child\n\n   \n",
		"- parent\n\n  - child\n\n  \n",
	} {
		t.Run(strings.ReplaceAll(raw, "\n", "↵"), func(t *testing.T) {
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Children) != 1 || !d.Children[0].Kind.IsList() {
				t.Fatal("list continuation became a root", d)
			}
			out, err := ExportEditingCanonical(d)
			if err != nil || out != raw {
				t.Fatalf("got %q want %q: %v", out, raw, err)
			}
			assertCanonical(t, d)
		})
	}
}

func TestIndentedEmptyContinuationStaysInItsOwnItem(t *testing.T) {
	raw := "7. Parent\n\n   1. Child\n\n   \n\nTail\n"
	d, err := ParseEditing([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Children) != 2 || d.Children[1].Text != "Tail" {
		t.Fatal("list stole a root gap", d)
	}
	children := d.Children[0].Children[0].Children
	if len(children) != 3 || children[1].Kind != document.OrderedList || len(children[1].Children[0].Children) != 1 || children[2].Text != "" || children[2].Kind != document.Paragraph {
		t.Fatal("continuation entered the child list", children)
	}
	assertCanonical(t, d)
}

func TestQuotedListEmptyContinuationRetainsItsOwner(t *testing.T) {
	for _, marker := range []string{"- ", "7. "} {
		for depth := 1; depth <= 2; depth++ {
			indent := strings.Repeat(" ", len(marker))
			body := marker + "Alpha\n" + indent + "\n" + indent + "- Child\n" + strings.Repeat(indent+"\n", 3) + indent + "Tail"
			prefix := strings.Repeat("> ", depth)
			raw := prefix + strings.ReplaceAll(body, "\n", "\n"+prefix) + "\n"
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			nodes := d.Children
			for range depth {
				if len(nodes) != 1 || nodes[0].Kind != document.Quote {
					t.Fatal("lost enclosing quote", raw, d)
				}
				nodes = nodes[0].Children
			}
			if len(nodes) != 1 || !nodes[0].Kind.IsList() || len(nodes[0].Children) != 1 {
				t.Fatal("list gap escaped its quote", raw, d)
			}
			children := nodes[0].Children[0].Children
			if len(children) != 4 || children[0].Text != "Alpha" || children[1].Kind != document.BulletList || children[2].Kind != document.Paragraph || children[2].Text != "" || children[3].Text != "Tail" {
				t.Fatal("blank continuation lost its item or became part of the sublist", raw, children)
			}
			out, err := ExportEditingCanonical(d)
			if err != nil || out != raw {
				t.Fatalf("quoted list indentation changed: got %q want %q: %v", out, raw, err)
			}
		}
	}
}

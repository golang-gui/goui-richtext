package markdown

import (
	"fmt"
	"github.com/golang-gui/goui-richtext/document"
	"strings"
	"testing"
)

func TestNativeBulletGroupsNeverInventDifferentMarkers(t *testing.T) {
	for _, marker := range []byte{'-', '+', '*'} {
		list := document.Node{Kind: document.BulletList, Marker: marker, Tight: true, Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "item"}}}}}
		d, err := document.New(list, list, list)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ExportEditingCanonical(d)
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Repeat(string(marker)+" item\n\n", 2) + string(marker) + " item\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		parsed, err := ParseEditing([]byte(got))
		if err != nil || !EditingProjectionEquivalent(d, parsed) {
			t.Fatal("grouping changed items", err)
		}
	}
}

func TestExplicitBlankParagraphBetweenListGroups(t *testing.T) {
	for blanks := 1; blanks <= 3; blanks++ {
		for _, marker := range []string{"-", "*", "+", "7."} {
			raw := marker + " Alpha\n" + marker + " Beta" + strings.Repeat("\n", 2+2*blanks) + marker + " Gamma\n"
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(d.Children) != 2+blanks {
				t.Fatalf("empty root paragraphs became item continuation: %q => %+v", raw, d.Children)
			}
			for _, n := range d.Children[1 : 1+blanks] {
				if n.Kind != document.Paragraph || n.Text != "" {
					t.Fatal("empty paragraph changed container", raw)
				}
			}
		}
	}
	// Explicitly indented blank lines are list continuation paragraphs.
	d, err := ParseEditing([]byte("- Alpha\n\n  \n\n  Beta\n"))
	if err != nil || len(d.Children) != 1 || d.Children[0].Kind != document.BulletList {
		t.Fatal("continuation escaped list", err, d)
	}
}

func TestOrderedRestartsAndContinuationKeepNativeDelimiters(t *testing.T) {
	for _, start := range []int{1, 9} {
		raw := "7. Alpha\n8. Beta\n\n" + fmt.Sprint(start) + ". Gamma\n" + fmt.Sprint(start+1) + ". Delta\n"
		d, err := ParseEditing([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if start == 1 {
			if len(d.Children) != 2 || d.Children[1].Kind != document.OrderedList || d.Children[1].Start != 1 {
				t.Fatal("explicit restart lost its list", d)
			}
		} else if len(d.Children) != 1 || len(d.Children[0].Children) != 4 {
			t.Fatal("continuing numbers split unexpectedly", d)
		}
		// A live editor can retain a pair of groups after removing their separator.
		left := document.Node{Kind: document.OrderedList, Start: 7, Tight: true, Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "Alpha"}}}, {Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "Beta"}}}}}
		right := left
		right.Start = start
		right.Children = []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "Gamma"}}}, {Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph, Text: "Delta"}}}}
		live, err := document.New(left, right)
		if err != nil {
			t.Fatal(err)
		}
		out, err := ExportEditingCanonical(live)
		if err != nil || out != raw {
			t.Fatalf("invented a delimiter: got %q want %q (%v)", out, raw, err)
		}
		if !EditingProjectionEquivalent(live, d) {
			t.Fatal("ordered projection changed item numbering")
		}
	}
}

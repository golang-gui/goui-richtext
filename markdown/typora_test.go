package markdown

import (
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func TestTyporaParagraphGapProjection(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		roots int
	}{
		{"Alpha\n\nBeta\n", 2}, {"Alpha\n\n\nBeta\n", 2}, {"Alpha\n\n\n\nBeta\n", 3}, {"Alpha\n\n\n\n\nBeta\n", 3},
		{"\nAlpha\n", 1}, {"\n\nAlpha\n", 2}, {"\n", 1}, {"\n\n", 2}, {"Alpha\n\n", 2}, {"Alpha\n\n\n\n", 3},
	} {
		d, err := ParseEditing([]byte(tc.raw))
		if err != nil || len(d.Children) != tc.roots {
			t.Fatalf("%q: got %d, want %d: %v", tc.raw, len(d.Children), tc.roots, err)
		}
	}
}

func TestEmptyNestedListMatchesRichEditingReference(t *testing.T) {
	d, err := ParseEditing([]byte("- Alpha\n  - \n"))
	if err != nil {
		t.Fatal(err)
	}
	children := d.Children[0].Children[0].Children
	if len(children) != 2 || children[0].Kind != document.Paragraph || children[0].Text != "Alpha" || children[1].Kind != document.BulletList || children[1].Children[0].Children[0].Text != "" {
		t.Fatal(d)
	}
	// Actual Setext underlines and ATX headings retain their original meaning.
	for _, raw := range []string{"- Alpha\n  ---\n", "- ## Alpha\n  - \n"} {
		d, err = ParseEditing([]byte(raw))
		if err != nil || d.Children[0].Children[0].Children[0].Kind != document.Heading {
			t.Fatal(raw, d, err)
		}
	}
}

func TestCanonicalHTMLFallbackStaysLocal(t *testing.T) {
	d, err := document.New(document.Node{Kind: document.Heading, Level: 1, Text: "Head"}, document.Node{Text: " ", Spans: []document.Span{{Start: 0, End: 1, Bold: true}}}, document.Node{Text: "tail"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ExportEditingCanonical(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "# Head\n\n") || !strings.HasSuffix(raw, "\n\ntail\n") || strings.Contains(raw, "<h1") || strings.Contains(raw, ">tail</p>") {
		t.Fatal("unrelated roots changed to HTML", raw)
	}
	assertCanonical(t, d)
}

func TestEdgeHardBreakUsesInlineHTML(t *testing.T) {
	for _, text := range []string{"Alpha\n", "\nAlpha", "Alpha\n\n"} {
		n := document.Node{Text: text}
		for i := range text {
			if text[i] == '\n' {
				n.HardBreaks = append(n.HardBreaks, i)
			}
		}
		d, err := document.New(n)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := ExportEditingCanonical(d)
		if err != nil || strings.Contains(raw, "<p") || !strings.Contains(raw, "<br />") {
			t.Fatal(raw, err)
		}
		assertCanonical(t, d)
	}
}

func TestEmptyNestedFencesAreNotRetainedMetadata(t *testing.T) {
	for _, raw := range []string{"```\n```\n", "> quote\n>\n> ```\n> ```\n", "- link\n  \n  - ```\n    ```\n"} {
		_, ranges, _, err := ParseEditingWithSourceMapAndReferences([]byte(raw))
		if err != nil || len(ranges) != 1 || ranges[0].End != len(raw) {
			t.Fatalf("empty fence range %q: %+v, %v", raw, ranges, err)
		}
		hidden, err := RetainedSource([]byte(raw))
		if err != nil || len(hidden) != 0 {
			t.Fatal("visible fence retained as hidden source", raw, hidden, err)
		}
	}
}

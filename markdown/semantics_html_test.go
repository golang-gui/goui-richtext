package markdown

import (
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func TestAdaptedHTMLMarkAndMetadataStyles(t *testing.T) {
	for _, raw := range []string{
		`Before <mark><u><a href="/keep">Alpha</a></u></mark> after`,
		`<span title="A &amp; B" style="color: red; background-color: yellow"><b>Alpha</b></span>`,
		`- <span style="color: red" title="note">Alpha</span>`,
		"| H |\n| --- |\n| <mark>Alpha</mark> |",
	} {
		t.Run(raw, func(t *testing.T) {
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			var target document.Node
			for _, l := range d.Project().Leaves {
				if strings.Contains(l.Node.Text, "Alpha") {
					target = l.Node
				}
			}
			if len(target.Inlines) != 0 {
				t.Fatal("supported style remained raw", target)
			}
			at := strings.Index(target.Text, "Alpha")
			fg, bg := document.ColorAt(target.Spans, at)
			if !fg.Set || (strings.Contains(raw, "background") || strings.Contains(raw, "<mark>")) && !bg.Set {
				t.Fatal("style not rendered", fg, bg)
			}
			if strings.Contains(raw, "title=") {
				found := false
				for _, sp := range target.Spans {
					if sp.RawHTMLOpen != "" {
						found = true
						if strings.Contains(sp.RawHTMLOpen, "style=") {
							t.Fatal("visual style retained twice", sp)
						}
					}
				}
				if !found {
					t.Fatal("metadata missing")
				}
			}
			out, err := ExportEditingCanonical(d)
			if err != nil {
				t.Fatal(err)
			}
			again, err := ParseEditing([]byte(out))
			if err != nil || !EditingProjectionEquivalent(d, again) {
				t.Fatal("roundtrip", out, err)
			}
		})
	}
}

func TestUnsupportedInlineTypographyRemainsExactSource(t *testing.T) {
	for _, raw := range []string{`<sub>2</sub>`, `<sup>2</sup>`, `<kbd>Ctrl</kbd>`, `<mark onclick="bad()">X</mark>`} {
		d, err := ParseEditing([]byte("Before " + raw + " after\n"))
		if err != nil {
			t.Fatal(err)
		}
		n := d.Project().Leaves[0].Node
		if len(n.Inlines) != 1 || n.Inlines[0].Kind != document.RawInline || n.Inlines[0].Text != raw {
			t.Fatal("unsupported appearance lost source", raw, n)
		}
	}
}

func TestTaskHeadingKeepsTyporaSourceAndLiteralHashes(t *testing.T) {
	for _, prefix := range []string{"- [x] ", "7. [ ] ", "> - [x] "} {
		for level := 1; level <= 6; level++ {
			raw := prefix + strings.Repeat("#", level) + " Alpha **Bold** [Link](/keep) ![alt](missing.png)\n"
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			n := d.Project().Leaves[0].Node
			if n.Kind != document.Heading || n.Level != level || !strings.HasPrefix(n.Text, "Alpha Bold Link") {
				t.Fatal(raw, n)
			}
			out, err := ExportEditingCanonical(d)
			if err != nil || strings.Contains(out, "<h") || strings.Contains(out, "<li") {
				t.Fatal(out, err)
			}
			again, err := ParseEditing([]byte(out))
			if err != nil || !EditingProjectionEquivalent(d, again) {
				t.Fatal("task heading roundtrip", out, err)
			}
		}
	}
	for _, raw := range []string{"- [x] ### \n", "7. [ ] #\n", "> - [x] ###### \n"} {
		d, err := ParseEditing([]byte(raw))
		if err != nil {
			t.Fatal(raw, err)
		}
		n := d.Project().Leaves[0].Node
		if n.Kind != document.Heading || n.Text != "" {
			t.Fatal("empty task heading", raw, n)
		}
		out, err := ExportEditingCanonical(d)
		again, parseErr := ParseEditing([]byte(out))
		if err != nil || parseErr != nil || !EditingProjectionEquivalent(d, again) {
			t.Fatal("empty task heading roundtrip", out, err, parseErr)
		}
	}
	for _, raw := range []string{"- [x] \\### Literal\n", "- [ ] ####### Literal\n", "- [x] ##Literal\n"} {
		d, err := ParseEditing([]byte(raw))
		if err != nil || d.Project().Leaves[0].Node.Kind != document.Paragraph {
			t.Fatal(raw, d, err)
		}
	}
}

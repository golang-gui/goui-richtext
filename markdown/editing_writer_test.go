package markdown

import (
	"fmt"
	xhtml "golang.org/x/net/html"
	"html"
	"strings"
	"testing"
	"unicode"

	"github.com/golang-gui/goui-richtext/document"
)

func TestCanonicalEditingStructures(t *testing.T) {
	p := func(s string) document.Node { return document.Node{Kind: document.Paragraph, Text: s} }
	list := document.Node{Kind: document.BulletList, Tight: true, Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{p("item")}}}}
	for name, nodes := range map[string][]document.Node{
		"adjacent-lists":      {list, list},
		"blank-quote":         {{Kind: document.Quote, Children: []document.Node{p(""), p(""), p("after")}}},
		"blank-list":          {{Kind: document.BulletList, Children: []document.Node{{Kind: document.ListItem, Task: document.TaskChecked, Children: []document.Node{p(""), p(""), p("after")}}}}},
		"whitespace":          {p(" \t before\n\n after  "), p("\t")},
		"heading-soft-break":  {{Kind: document.Heading, Level: 2, Text: "a\nb"}},
		"literal-html":        {{Kind: document.HTMLBlock, Text: "<div>\nunclosed\n\n"}, p("after")},
		"code-no-final-lf":    {{Kind: document.CodeBlock, Info: "go extra info", Text: "\ncode"}},
		"nested-code-blanks":  {{Kind: document.Quote, Children: []document.Node{{Kind: document.CodeBlock, Text: "a\n\nb\n"}}}},
		"nested-literal-html": {{Kind: document.Quote, Children: []document.Node{{Kind: document.HTMLBlock, Text: "<div>\n\ntext"}}}},
		"table-blanks":        {{Kind: document.Table, Alignments: []document.Alignment{document.AlignRight}, Children: []document.Node{{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: " \tx\n\ny "}}}}}},
		"hard-breaks":         {{Kind: document.Paragraph, Text: "a\nb\nc", HardBreaks: []int{1}}},
		"all-blank":           {p(""), p(""), p("")},
		"raw-inline":          {{Kind: document.Paragraph, Alignment: document.AlignCenter, Text: "before " + document.ObjectText + " after", Inlines: []document.Inline{{Offset: 7, Kind: document.RawInline, Text: "<custom>\n\n"}}}},
		"overlapping-styles":  {{Kind: document.Paragraph, Alignment: document.AlignCenter, Text: document.ObjectText + " \tY\nZ  \tY\nZ link", HardBreaks: []int{6, 12}, Inlines: []document.Inline{{Kind: document.ImageInline, Source: "/image.png", Text: "alt", Width: 20, Height: 30}}, Spans: []document.Span{{Start: 0, End: 19, Bold: true}, {Start: 15, End: 19, Link: "/target?a=1&b=2", LinkTitle: "title"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			d, err := document.New(nodes...)
			if err != nil {
				t.Fatal(err)
			}
			assertCanonical(t, d)
		})
	}
}

func assertCanonical(t *testing.T, d document.Document) {
	t.Helper()
	raw, err := ExportEditingCanonical(d)
	if err != nil {
		t.Fatalf("serialize: %v\n%+v", err, d)
	}
	if strings.Contains(raw, "data-markdoc-") {
		t.Fatalf("writer generated private HTML: %q", raw)
	}
	got, err := ParseEditing([]byte(raw))
	if err != nil {
		t.Fatalf("source did not produce an editable projection: %q: %v", raw, err)
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	// Rendering may normalize syntax or show a literal region. Assert content
	// preservation independently; exact native structures/spelling have explicit
	// golden tests, including empty items and every Typora chain checkpoint.
	payload := sourcePayload(got.Project().Text) + sourcePayload(raw)
	for _, l := range d.Project().Leaves {
		for _, part := range strings.Split(l.Node.Text, document.ObjectText) {
			if text := sourcePlainPayload(part); text != "" && !strings.Contains(payload, text) {
				t.Fatalf("source lost text %q in %q", part, raw)
			}
		}
	}
	second, err := ExportEditingCanonical(d)
	if err != nil || second != raw {
		t.Fatalf("non-deterministic writer: %q -> %q: %v", raw, second, err)
	}
}

// Every successful model operation must have a serializable result. Exercise
// boundaries and selections, including states absent from ordinary Markdown.
func TestEditingCommandSerialization(t *testing.T) {
	for fixture, raw := range []string{
		"## 控件大方向\n- SourceView代码编辑器\n- MarkView markdown编辑器",
		"first\n\n\n**second**\n\n## third\n",
		"- [x] **first**\n  - child\n- second\n\nlast\n",
		"> first\n>\n>\n> second\n\nlast\n",
		"<p align=\"center\"><font color=\"red\">colored</font> <time datetime=\"2026-01-01\">date</time></p>\n\nlast\n",
		"| H |\n| --- |\n| ![alt](/img \"title\") |\n\n```go extra\ncode\n```\n\nlast\n",
		"<script>unknown</script>\n\nnext\n",
		"before <custom> after\n\nnext\n",
	} {
		d, err := ParseEditing([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		for i, leaf := range d.Project().Leaves {
			for _, offset := range []int{0, len(leaf.Node.Text)} {
				commands := []struct {
					name string
					run  func(*document.Editor) error
				}{
					{"enter", func(e *document.Editor) error { return e.Split() }},
					{"backspace", func(e *document.Editor) error { return e.Delete(false) }},
					{"delete", func(e *document.Editor) error { return e.Delete(true) }},
					{"text", func(e *document.Editor) error { return e.InsertText(" \tX\nY ", false) }},
					{"list", func(e *document.Editor) error { return e.InsertList(document.BulletList, false) }},
					{"quote", func(e *document.Editor) error { return e.InsertQuote() }},
					{"align", func(e *document.Editor) error { return e.SetParagraphAlignment(document.AlignRight) }},
				}
				for _, command := range commands {
					t.Run(fmt.Sprintf("%d/%d/%d/%s", fixture, i, offset, command.name), func(t *testing.T) {
						e, _ := document.NewEditor(d)
						p := document.Position{Node: leaf.Node.ID, Offset: offset}
						if err := e.SetSelection(document.Selection{Anchor: p, Caret: p}); err != nil {
							t.Fatal(err)
						}
						state := e.State()
						if command.name == "list" && !state.CanInsertList || command.name == "quote" && !state.CanInsertQuote || command.name == "align" && !state.CanAlign {
							return
						}
						if err := command.run(e); err != nil {
							t.Fatal(err)
						}
						assertCanonical(t, e.Document())
					})
				}
			}
		}
		// Delete/replace selections crossing every pair of leaves.
		leaves := d.Project().Leaves
		for i := range leaves {
			for j := i + 1; j < len(leaves); j++ {
				for _, text := range []string{"", " replacement "} {
					t.Run(fmt.Sprintf("%d/range-%d-%d/%q", fixture, i, j, text), func(t *testing.T) {
						e, _ := document.NewEditor(d)
						if err := e.SetSelection(document.Selection{Anchor: document.Position{Node: leaves[i].Node.ID}, Caret: document.Position{Node: leaves[j].Node.ID, Offset: len(leaves[j].Node.Text)}}); err != nil {
							t.Fatal(err)
						}
						if err := e.InsertText(text, false); err != nil {
							t.Fatal(err)
						}
						assertCanonical(t, e.Document())
					})
				}
			}
		}
	}
}

func TestRetainedDefinitions(t *testing.T) {
	raw := "first\n\n[root]: /first 'one'\n[root]: /duplicate\n\n> [nested]: /quote\n>   \"two\"\n>\n> text\n\n- [list]: /item\n  'three'\n\n[unused]:\n  /unused\n  \"multiple lines\"\n"
	got, err := RetainedSource([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"[root]: /first 'one'\n", "[root]: /duplicate\n", "[nested]: /quote\n  \"two\"\n", "[list]: /item\n'three'\n", "[unused]:\n  /unused\n  \"multiple lines\"\n"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, f := range got {
		if f.Text != want[i] || !strings.Contains(raw[f.Start:f.End], strings.Split(strings.TrimSpace(want[i]), "\n")[0]) {
			t.Errorf("fragment %d: %+v want %q", i, f, want[i])
		}
	}
}

func TestEmptyContainerPrefixesAreNotRetainedMetadata(t *testing.T) {
	for _, raw := range []string{
		"> - \n>   - ## \n>     1. [ ] \n>        1. [ ] \n> - \n> \n",
		"> - \n>   - > ## \n>     1. [ ] \n>        1. [ ] \n> - text\n> \n",
		"> - ---\n> - [ ] \n",
		"- ##\n  1. [ ] \n",
	} {
		d, r, _, err := ParseEditingWithSourceMapAndReferences([]byte(raw))
		if err != nil || len(r) != 1 || r[0].Start != 0 || r[0].End != len(raw) {
			t.Fatalf("incomplete source ranges for %q: %+v %v", raw, r, err)
		}
		f, err := RetainedSource([]byte(raw))
		if err != nil || len(f) != 0 {
			t.Fatalf("visible structure mistaken for metadata in %q: %+v %v", raw, f, err)
		}
		projected, _, err := ProjectEditingSource(raw, d, r)
		if err != nil {
			t.Fatal(err)
		}
		assertCanonical(t, projected)
	}
}

func TestRetainedSourceExcludesNestedMarkerTails(t *testing.T) {
	for _, raw := range []string{"- > text\n  >\n", "- > [link][ref]\n  >\n\n[ref]: /keep\n"} {
		fragments, err := RetainedSource([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fragments {
			if strings.Contains(f.Text, ">") {
				t.Fatalf("visible quote tail treated as hidden metadata: %+v", fragments)
			}
		}
	}
}

func sourcePlainPayload(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || strings.ContainsRune("`*_~[]\\<>#=-"+document.ObjectText, r) {
			return -1
		}
		return r
	}, html.UnescapeString(s))
}
func sourcePayload(s string) string {
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var text strings.Builder
	for {
		kind := z.Next()
		if kind == xhtml.ErrorToken {
			break
		}
		if kind == xhtml.TextToken {
			text.WriteString(z.Token().Data)
		}
	}
	return sourcePlainPayload(s) + sourcePlainPayload(text.String())
}

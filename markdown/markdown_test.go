package markdown

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/net/html"
)

// Canonicalize only the order of commuting inline marks. Block containers,
// link destinations/titles, text and explicit breaks still compare exactly.
func semanticHTML(t *testing.T, s string) string {
	t.Helper()
	root, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	type token struct {
		Boundary string
		Marks    string
		Text     string
	}
	var tokens []token
	var walk func(*html.Node, []string)
	walk = func(n *html.Node, marks []string) {
		if n.Type == html.TextNode {
			if n.Parent != nil && (n.Parent.Data == "body" || n.Parent.Data == "html" || n.Parent.Data == "head" || n.Parent.Data == "ul" || n.Parent.Data == "ol" || n.Parent.Data == "li" || n.Parent.Data == "blockquote") && strings.TrimSpace(n.Data) == "" {
				return
			}
			m := strings.Join(marks, "|")
			if len(tokens) > 0 && tokens[len(tokens)-1].Boundary == "" && tokens[len(tokens)-1].Marks == m {
				tokens[len(tokens)-1].Text += n.Data
			} else {
				tokens = append(tokens, token{Marks: m, Text: n.Data})
			}
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			return
		}
		inline := n.Data == "strong" || n.Data == "em" || n.Data == "del" || n.Data == "a" || n.Data == "code" && n.Parent.Data != "pre"
		attrs, _ := json.Marshal(n.Attr)
		key := n.Data + string(attrs)
		if inline {
			marks = append(append([]string{}, marks...), key)
			sort.Strings(marks)
		} else {
			tokens = append(tokens, token{Boundary: "<" + key + ">"})
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, marks)
		}
		if !inline {
			tokens = append(tokens, token{Boundary: "</" + n.Data + ">"})
		}
	}
	walk(root, nil)
	out, _ := json.Marshal(tokens)
	return string(out)
}

func render(t *testing.T, s string) string {
	t.Helper()
	var out bytes.Buffer
	err := goldmark.New(goldmark.WithExtensions(extension.Strikethrough)).Convert([]byte(s), &out)
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}
func TestSemanticRoundTrip(t *testing.T) {
	fixtures := []string{
		"# 标题\n\n这是**加粗**和*斜体*还有~~删除线~~和`code`。\n",
		"- 第一项\n- 第二项\n  - 嵌套\n  - 嵌套第二项\n- 第三项\n",
		"7. first\n\n   continuation\n\n   ```go\n   code\n   ```\n\n8. second\n",
		"> # Quoted heading\n>\n> - **item**\n>   - nested\n>\n> ```go\n> func main() {}\n> ```\n>\n> > nested quote\n",
		"soft\nbreak\n\nhard  \nbreak\n",
		"[link](https://example.test/path \"a title\") and <https://example.test>\n",
		"Escaped \\*stars\\* \\[brackets\\] \\<tag\\>\n",
		"# heading\n\n---\n\n```go\ncode\n\n```\n",
		"***nested*** ~~**bold strike**~~\n",
		"``a`b`` and `` `padded` ``\n",
		"[reference][id]\n\n[id]: https://example.test \"title\"\n",
		"- a\n\n- b\n\n  second paragraph\n",
	}
	for _, src := range fixtures {
		t.Run(src, func(t *testing.T) {
			d, err := Parse([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			out, err := Export(d)
			if err != nil {
				t.Fatal(err)
			}
			if semanticHTML(t, render(t, src)) != semanticHTML(t, render(t, out)) {
				t.Fatalf("Markdown semantics changed\ninput: %s\noutput: %s\nwant: %s\ngot: %s", src, out, render(t, src), render(t, out))
			}
			d2, err := Parse([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			again, err := Export(d2)
			if err != nil || out != again {
				t.Fatalf("unstable export: %v\n%s\n%s", err, out, again)
			}
		})
	}
}

// These elements used to fail with ErrUnsupported. Their new document
// semantics are asserted independently in elements_test.go and round-tripped.
func TestPreviouslyUnsupportedElementsImport(t *testing.T) {
	for _, src := range []string{"![image](a.png)", "<span>text</span>", "<div>text</div>", "| a | b |\n|---|---|\n| c | d |", "- [x] task"} {
		d, err := Parse([]byte(src))
		if err != nil {
			t.Fatal(src, err)
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		out, err := Export(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse([]byte(out)); err != nil {
			t.Fatalf("invalid exported element %q: %v", out, err)
		}
	}
}

func TestContainersSurviveImport(t *testing.T) {
	d, err := Parse([]byte("> - first\n>\n>   continuation\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Children) != 1 || len(d.Children[0].Children[0].Children[0].Children) != 2 {
		t.Fatal("container structure flattened", d)
	}
	out, _ := Export(d)
	if !strings.Contains(out, ">   continuation") {
		t.Fatal(out)
	}
}

func TestNestedQuoteInsertionPreservesTabsAcrossMarkdownRoundTrip(t *testing.T) {
	for _, text := range []string{"\tfirst", "mid\tdle", "last\t"} {
		t.Run(text, func(t *testing.T) {
			d, err := document.New(document.Node{Text: text})
			if err != nil {
				t.Fatal(err)
			}
			e, err := document.NewEditor(d)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := e.InsertQuote(); err != nil {
					t.Fatal(err)
				}
			}
			out, err := Export(e.Document())
			if err != nil {
				t.Fatal(err)
			}
			again, err := Parse([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			leaves := again.Project().Leaves
			if len(leaves) != 1 || leaves[0].Node.Text != text || len(leaves[0].Ancestors) != 2 || leaves[0].Ancestors[0].Kind != document.Quote || leaves[0].Ancestors[1].Kind != document.Quote {
				t.Fatalf("nested quote or tab changed: %q -> %q -> %#v", text, out, leaves)
			}
		})
	}
}

func TestRichFormattingAndLiteralTextSurviveExchange(t *testing.T) {
	for _, text := range []string{"a!?b", " ab cd ", "\t", "\tindented\ttext\t", "    indented &copy; <tag>  ", "abcdef", "中文，标点！", "a\n\nb"} {
		t.Run(text, func(t *testing.T) {
			d, _ := document.New()
			e, _ := document.NewEditor(d)
			if err := e.InsertText(text, false); err != nil {
				t.Fatal(err)
			}
			p := e.Projection()
			for _, a := range []document.Attr{document.AttrBold, document.AttrItalic, document.AttrStrike} {
				if err := e.SetSelection(document.Selection{Anchor: p.Position(0), Caret: p.Position(len(p.Text))}); err != nil {
					t.Fatal(err)
				}
				if err := e.Toggle(a); err != nil {
					t.Fatal(err)
				}
			}
			out, err := Export(e.Document())
			if err != nil {
				t.Fatal(err)
			}
			again, err := Parse([]byte(out))
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			leaves := again.Project().Leaves
			if len(leaves) != 1 || leaves[0].Node.Text != text {
				t.Fatalf("text changed: %q -> %s -> %+v", text, out, leaves)
			}
			for at, r := range text {
				if unicode.IsSpace(r) {
					continue
				}
				for _, a := range []document.Attr{document.AttrBold, document.AttrItalic, document.AttrStrike} {
					if !document.HasAttr(leaves[0].Node.Spans, at, at+utf8.RuneLen(r), a) {
						t.Fatalf("mark %v lost at %d: %s", a, at, out)
					}
				}
			}
		})
	}
	d, _ := document.New(document.Node{Kind: document.Paragraph, Text: "abcdef", Spans: []document.Span{{Start: 0, End: 4, Bold: true}, {Start: 2, End: 6, Italic: true}}})
	out, err := Export(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	n := again.Project().Leaves[0].Node
	if !document.HasAttr(n.Spans, 0, 4, document.AttrBold) || !document.HasAttr(n.Spans, 2, 6, document.AttrItalic) {
		t.Fatal("crossing marks changed", out, n.Spans)
	}
}

func TestListSelectionCommandsPreserveInterchangeSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, source, expected string
		first, last            int
		command                func(*document.Editor) error
	}{
		{"indent", "7. A\n8. **B**\n9. C\n10. D\n", "7. A\n   1. **B**\n   2. C\n8. D\n", 1, 2, func(e *document.Editor) error { return e.Indent(true) }},
		{"convert", "7. A\n8. **B**\n9. C\n10. D\n", "7. A\n\n- **B**\n- C\n\n10. D\n", 1, 2, func(e *document.Editor) error { return e.Wrap(document.BulletList) }},
		{"outdent", "- parent\n  - A\n  - **B**\n  - C\n  - D\n- next\n", "- parent\n  - A\n- **B**\n- C\n  - D\n- next\n", 2, 3, func(e *document.Editor) error { return e.Indent(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			e, err := document.NewEditor(doc)
			if err != nil {
				t.Fatal(err)
			}
			p := e.Projection()
			err = e.SetSelection(document.Selection{Anchor: document.Position{Node: p.Leaves[tc.first].Node.ID}, Caret: document.Position{Node: p.Leaves[tc.last].Node.ID, Offset: len(p.Leaves[tc.last].Node.Text)}})
			if err != nil {
				t.Fatal(err)
			}
			if err := tc.command(e); err != nil {
				t.Fatal(err)
			}
			out, err := Export(e.Document())
			if err != nil {
				t.Fatal(err)
			}
			want := semanticHTML(t, render(t, tc.expected))
			if got := semanticHTML(t, render(t, out)); got != want {
				t.Fatalf("edited Markdown has different list/format semantics\n%s\nexpected:\n%s", out, tc.expected)
			}
			loaded, err := Parse([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			again, err := Export(loaded)
			if err != nil || semanticHTML(t, render(t, again)) != want {
				t.Fatalf("edited structure did not survive reload: %v\n%s", err, again)
			}
		})
	}
}

func FuzzRichCommands(f *testing.F) {
	for _, seed := range [][]byte{{1, 2, 3, 4, 5, 6, 7, 8, 9}, {3, 3, 0, 5, 9, 7, 4}, {1, 1, 2, 7, 7, 9, 4}} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64 {
			data = data[:64]
		}
		d, _ := document.New()
		e, _ := document.NewEditor(d)
		for _, op := range data {
			p := e.Projection()
			at := int(op) % max(1, len(p.Text)+1)
			pos := p.Position(at)
			if err := e.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
				t.Fatal(err)
			}
			var err error
			switch op % 10 {
			case 0:
				err = e.InsertText("中文 &copy; **!?**", false)
			case 1:
				err = e.Split()
			case 2:
				err = e.Delete(true)
			case 3:
				err = e.Toggle(document.AttrBold)
			case 4:
				err = e.Toggle(document.AttrCode)
			case 5:
				err = e.Wrap(document.Quote)
			case 6:
				err = e.Wrap(document.BulletList)
			case 7:
				err = e.Indent(false)
			case 8:
				e.Undo()
			case 9:
				e.Redo()
			}
			if err != nil {
				continue
			}
			if err = e.Document().Validate(); err != nil {
				t.Fatal(err)
			}
			out, err := Export(e.Document())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = Parse([]byte(out)); err != nil {
				t.Fatalf("successful command produced unimportable Markdown: %v\n%s", err, out)
			}
		}
	})
}

func TestOrdinaryBoldWordsStayReadableInSource(t *testing.T) {
	for _, text := range []string{"first", "中文标题"} {
		d, err := document.New(document.Node{Text: text, Spans: []document.Span{{Start: 0, End: len(text), Bold: true}}})
		if err != nil {
			t.Fatal(err)
		}
		out, err := Export(d)
		if err != nil || out != "**"+text+"**\n" {
			t.Fatal(out, err)
		}
	}
}

func TestInlineCodeDoesNotEscapeOrdinaryAdjacentSpaces(t *testing.T) {
	for _, tc := range []struct {
		text       string
		start, end int
		want       string
	}{
		{"before code after", 7, 11, "before `code` after\n"},
		{"hello world", 0, 5, "`hello` world\n"},
	} {
		d, _ := document.New(document.Node{Text: tc.text, Spans: []document.Span{{Start: tc.start, End: tc.end, Code: true}}})
		out, err := Export(d)
		if err != nil || out != tc.want {
			t.Fatal(out, err)
		}
	}
}

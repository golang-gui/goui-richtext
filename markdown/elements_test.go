package markdown

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	rendererhtml "github.com/yuin/goldmark/renderer/html"
)

func renderElements(t *testing.T, src string) string {
	t.Helper()
	var out bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(rendererhtml.WithUnsafe())).Convert([]byte(src), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
func TestElementsSemanticRoundTrip(t *testing.T) {
	for _, src := range []string{
		"![text <b>bold</b> and `code`](pic.png)\n",
		"| a | b |\n|---|---|\n| short |\n| one | two | extra |\n",
		"before ![中文 alt](image.png \"title\") after\n",
		"[![**bold** alt](<a b.png> 'the title')](https://example.test) and ![]()\n",
		"- [x] checked\n- [ ] unchecked\n  - [x] nested\n\n    continuation\n",
		"> 8. [ ] ordered\n> 9. [x] done\n",
		"| left | center | right | default |\n| :--- | :---: | ---: | --- |\n| **bold** | `a\\|b` | ![alt](image.png) | [link](https://example.test) |\n| one<br>two | a\\|b | ~~strike~~ | |\n",
		"inline <span class=\"test\">**bold**</span> <!-- comment --> after\n",
		"<div class=\"test\">\nHTML **literal**\n</div>\n\nafter\n",
		"<!-- long\ncomment -->\n\nnext\n",
		"<script>\nalert('preserve, never execute');\n</script>\n",
		"Escaped \\&ouml; stays literal, but &ouml; is a character.\n",
		"[escaped](path\\(name\\) \"a\\*title\")\n",
		"[empty target]() and [](path.md)\n",
		"## literal \\###\n\n### entity&#10;break\n",
		"multiline *heading\ncontinued*\n===\n",
		"literal&#10;&#10;line breaks\n",
		"0. zero\n1. one\n",
		"- first\n- second\n+ separate\n",
		"4. first\n5) separate\n",
		"- item\n- * * *\n",
		"\\![label]\n\n[label]: target.md\n",
		"*emphasized `code`* and [**bold `code`**](target)\n",
		"https://example.test www.example.test <someone@example.test> a@example.test\n",
		"# Image ![a](a.png)\n\n- [ ] task with ![b](b.png) and <b class=\"retained\">raw</b>\n",
		"| h |\n|---|\n| first<br/>second<br />third |\n",
	} {
		t.Run(src, func(t *testing.T) {
			d, err := Parse([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			out, err := Export(d)
			if err != nil {
				t.Fatal(err)
			}
			want, got := semanticHTML(t, renderElements(t, src)), semanticHTML(t, renderElements(t, out))
			if want != got {
				t.Fatalf("semantics changed\ninput: %s\noutput: %s\nwant: %s\ngot: %s", src, out, renderElements(t, src), renderElements(t, out))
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
func TestElementsHaveIndependentDocumentSemantics(t *testing.T) {
	d, err := Parse([]byte("- [x] done\n- [ ] later\n\n| a | b |\n|:---|---:|\n| ![alt](pic.png \"tip\") | one<br>two |\n"))
	if err != nil {
		t.Fatal(err)
	}
	list, table := d.Children[0], d.Children[1]
	if list.Children[0].Task != document.TaskChecked || list.Children[1].Task != document.TaskUnchecked {
		t.Fatal("task states lost", list)
	}
	if table.Kind != document.Table || !reflect.DeepEqual(table.Alignments, []document.Alignment{document.AlignLeft, document.AlignRight}) || len(table.Children) != 2 {
		t.Fatal("table structure lost", table)
	}
	image := table.Children[1].Children[0]
	if image.Text != document.ObjectText || !reflect.DeepEqual(image.Inlines, []document.Inline{{Kind: document.ImageInline, Source: "pic.png", Text: "alt", Title: "tip"}}) {
		t.Fatal("image metadata", image)
	}
	cell := table.Children[1].Children[1]
	if cell.Text != "one\ntwo" || !reflect.DeepEqual(cell.HardBreaks, []int{3}) {
		t.Fatal("cell line break lost", cell)
	}
	p := d.Project()
	if !strings.Contains(p.PlainText(0, len(p.Text)), "alt\none\ntwo") {
		t.Fatal("plain text exposes object replacement character", p)
	}
}

func FuzzElementCommands(f *testing.F) {
	for _, data := range [][]byte{{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}, {0, 11, 6, 2, 8, 11, 10}} {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 48 {
			data = data[:48]
		}
		d, err := Parse([]byte("- [ ] task\n\n| a | b |\n|---|---|\n| ![alt](pic.png) | text |\n\nlast\n"))
		if err != nil {
			t.Fatal(err)
		}
		e, err := document.NewEditor(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, op := range data {
			p := e.Projection()
			pos := p.Position(int(op) % max(1, len(p.Text)+1))
			if err := e.SetSelection(document.Selection{Anchor: pos, Caret: pos}); err != nil {
				t.Fatal(err)
			}
			before := e.Document()
			revision := e.Revision()
			var err error
			switch op % 15 {
			case 0:
				err = e.InsertText("中", false)
			case 1:
				err = e.Split()
			case 2:
				err = e.Delete(true)
			case 3:
				err = e.ToggleTask()
			case 4:
				err = e.InsertTableRow(true)
			case 5:
				err = e.InsertTableColumn(true)
			case 6:
				err = e.DeleteTableRow()
			case 7:
				err = e.DeleteTableColumn()
			case 8:
				err = e.InsertInline(document.Inline{Source: "test.png", Text: "image"})
			case 9:
				err = e.Toggle(document.AttrCode)
			case 10:
				err = e.SetBlock(document.CodeBlock, 0)
			case 11:
				e.Undo()
			case 12:
				e.Redo()
			case 13:
				err = e.MoveTableCell(true)
			case 14:
				err = e.SetColumnAlignment(document.AlignRight)
			}
			if err != nil {
				if e.Revision() != revision || !reflect.DeepEqual(e.Document(), before) {
					t.Fatal("failed command changed document", err)
				}
				continue
			}
			if err := e.Document().Validate(); err != nil {
				t.Fatal(err)
			}
			out, err := Export(e.Document())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Parse([]byte(out)); err != nil {
				t.Fatalf("edited document not importable: %v\n%s", err, out)
			}
		}
	})
}

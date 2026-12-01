package document

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestPasteParagraphsPreservesSuffixAndHistory(t *testing.T) {
	for _, container := range []Kind{Paragraph, Quote, BulletList} {
		t.Run(fmt.Sprint(container), func(t *testing.T) {
			n := paragraph("before after")
			nodes := []Node{n}
			if container == Quote {
				nodes = []Node{{Kind: Quote, Children: nodes}}
			}
			if container == BulletList {
				nodes = []Node{bullet(item(n, bullet(item(paragraph("child")))), item(paragraph("last")))}
			}
			e := editorFor(t, nodes...)
			selectLeaf(t, e, 0, 7, 7)
			before, selection := e.Document(), e.Selection()
			must(t, e.PasteText("one\n\ntwo\nline\n\nthree"))
			after := e.Document()
			leaves := after.Project().Leaves
			if leaves[0].Node.Text != "before one" || leaves[1].Node.Text != "two\nline" || leaves[2].Node.Text != "threeafter" || len(leaves[1].Node.HardBreaks) != 0 || e.Selection().Caret != (Position{leaves[2].Node.ID, 5}) {
				t.Fatal("paragraph paste lost suffix or structure", after, e.Selection())
			}
			if container == BulletList && (leaves[3].Node.Text != "child" || leaves[4].Node.Text != "last") {
				t.Fatal("paste moved list descendants", after)
			}
			if container == BulletList {
				list := after.Children[0]
				if len(list.Children) != 2 || len(list.Children[0].Children) != 4 || !list.Children[0].Children[3].Kind.IsList() {
					t.Fatal("paragraph paste invented sibling items or moved the child", after)
				}
			}
			if !e.Undo() || e.CanUndo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("paste was not one transaction")
			}
		})
	}
}

func TestPasteTextKeepsLiteralSyntaxAndCells(t *testing.T) {
	e := editorFor(t, paragraph("tail"))
	must(t, e.PasteText("**one**\n\n[two]"))
	if len(e.Document().Children) != 2 || e.Document().Children[0].Text != "**one**" || len(e.Document().Children[0].Spans) != 0 || e.Document().Children[1].Text != "[two]tail" {
		t.Fatal("plain paste interpreted Markdown", e.Document())
	}
	for _, n := range []Node{{Kind: CodeBlock, Text: "end\n"}, {Kind: HTMLBlock, Text: "end"}, {Kind: Table, Alignments: []Alignment{AlignDefault}, Children: []Node{{Kind: TableRow, Children: []Node{{Kind: TableCell, Header: true, Text: "end"}}}}}} {
		e := editorFor(t, n)
		must(t, e.PasteText("a\n\nb"))
		p := e.Projection()
		if len(p.Leaves) != 1 || !strings.HasPrefix(p.Leaves[0].Node.Text, "a\n\nbend") {
			t.Fatal("literal paste changed blocks", e.Document())
		}
	}
}

func TestPlainClipboardKeepsParagraphBoundariesAndAlternatives(t *testing.T) {
	e := editorFor(t, paragraph("first"), paragraph(""), Node{Kind: Paragraph, Text: "x" + ObjectText + "y", Inlines: []Inline{{Offset: 1, Kind: ImageInline, Text: "alt", Source: "image.png"}}})
	p := e.Projection()
	if got := p.ClipboardText(0, len(p.Text)); got != "first\n\n\n\nxalty" {
		t.Fatal(got)
	}
	if got := p.ClipboardText(1, p.Leaves[2].Start); got != "irst\n\n\n\n" {
		t.Fatal(got)
	}
}

func TestLargeParagraphPaste(t *testing.T) {
	e := editorFor(t, paragraph("suffix"))
	text := strings.Repeat("line\n\n", 4096) + "last"
	must(t, e.PasteText(text))
	if len(e.Document().Children) != 4097 || e.Projection().Leaves[4096].Node.Text != "lastsuffix" {
		t.Fatal("large paste changed paragraph count")
	}
	if !e.Undo() || e.Projection().Text != "suffix" {
		t.Fatal("large paste history")
	}
}

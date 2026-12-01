package markdown

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func TestFontColorRenderingAndFallback(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   color.NRGBA
	}{
		{`before <font color=red>word</font> after`, color.NRGBA{R: 255, A: 255}},
		{`before <FONT COLOR='#AbC'>word</FONT> after`, color.NRGBA{R: 170, G: 187, B: 204, A: 255}},
		{`before <font color="#123456">word</font> after`, color.NRGBA{R: 18, G: 52, B: 86, A: 255}},
	} {
		d, err := Parse([]byte(tc.source))
		if err != nil {
			t.Fatal(err)
		}
		n := d.Children[0]
		at := strings.Index(n.Text, "word")
		fg, _ := document.ColorAt(n.Spans, at)
		if n.Text != "before word after" || len(n.Inlines) != 0 || fg != document.Color(tc.want) {
			t.Fatalf("font did not render %q: %+v", tc.source, n)
		}
		out, err := Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse([]byte(out))
		if err != nil || !reflect.DeepEqual(again, d) {
			t.Fatalf("font round trip %q: %q %+v %v", tc.source, out, again, err)
		}
	}
	for _, raw := range []string{
		`<font color="transparent">word</font>`, `<font color="#abcd">word</font>`,
		`<font color="rgb(255,0,0)">word</font>`, `<font color="red" size="4">word</font>`,
		`<font color="red" class="custom">word</font>`,
	} {
		d, err := Parse([]byte("before " + raw + " after"))
		if err != nil || len(d.Children[0].Inlines) != 1 || d.Children[0].Inlines[0].Text != raw {
			t.Fatalf("unsupported font lost its source %q: %+v %v", raw, d, err)
		}
	}
}

func TestFontColorInListTableAndNestedFormatting(t *testing.T) {
	source := "- item <font color=red>red **bold** <font color=blue>blue</font></font>\n\n" +
		"| name | value |\n| --- | --- |\n| item | <font color=red>red</font> |\n"
	d, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	leaves := d.Project().Leaves
	var list, cell document.Node
	for _, l := range leaves {
		if l.Node.Kind == document.TableCell && l.Node.Text == "red" {
			cell = l.Node
		} else if strings.HasPrefix(l.Node.Text, "item red") {
			list = l.Node
		}
	}
	if list.Text != "item red bold blue" || cell.Text != "red" || len(list.Inlines) != 0 || len(cell.Inlines) != 0 {
		t.Fatal("font markup did not render in the list and table", list, cell)
	}
	for _, tc := range []struct {
		node document.Node
		word string
		want color.NRGBA
	}{{list, "red", color.NRGBA{R: 255, A: 255}}, {list, "blue", color.NRGBA{B: 255, A: 255}}, {cell, "red", color.NRGBA{R: 255, A: 255}}} {
		fg, _ := document.ColorAt(tc.node.Spans, strings.Index(tc.node.Text, tc.word))
		if fg != document.Color(tc.want) {
			t.Fatal("wrong font color", tc, fg)
		}
	}
	start := strings.Index(list.Text, "bold")
	if !document.HasAttr(list.Spans, start, start+4, document.AttrBold) {
		t.Fatal("nested Markdown formatting disappeared", list.Spans)
	}
}

func TestNeutralHTMLRetainsSourceAndInlineFormatting(t *testing.T) {
	for _, source := range []string{
		`before <time datetime='2026-11-12'>today</time> after`,
		`<span title="outer"><time datetime="2026"><span title="inner">**bold**</span></time></span>`,
		`<data value="1">one</data><data value="1">two</data>`,
		`**before <time datetime="2026">inside</time> after**`,
		`[before <time datetime="2026">inside</time> after](https://example.test "title")`,
		"<time datetime=\"2026\">literal \\* **bold** `code`</time>",
		`<time datetime="2026">A &amp; B</time>`,
		`<span><span>same</span></span>`,
		`<time datetime="2026">x <span title="nested">y</span> z</time>`,
		`<span>one</span> and <span>two</span>`,
	} {
		d, err := Parse([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Children) != 1 || len(d.Children[0].Inlines) != 0 {
			t.Fatalf("neutral markup did not render: %q %+v", source, d)
		}
		out, err := Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse([]byte(out))
		if err != nil || !reflect.DeepEqual(again, d) {
			t.Fatalf("neutral markup round trip %q -> %q\nwant %+v\ngot %+v (%v)", source, out, d, again, err)
		}
	}
	for _, raw := range []string{
		`<time datetime="2026" style="display:none">hidden</time>`,
		`<span class="custom">text</span>`, `<data value="1" onclick="x()">one</data>`,
		`<time datetime="2026"></time>`,
	} {
		d, err := Parse([]byte("before " + raw + " after"))
		if err != nil || len(d.Children[0].Inlines) != 1 || d.Children[0].Inlines[0].Text != raw {
			t.Fatalf("unknown attributes lost %q: %+v %v", raw, d, err)
		}
	}
}

func TestNeutralHTMLWithinTableAndList(t *testing.T) {
	source := "- <time datetime='2026'>today</time> item\n\n" +
		"| header |\n| --- |\n| <data value='1'>one</data> |\n"
	d, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, l := range d.Project().Leaves {
		if strings.Contains(l.Node.Text, "today") || l.Node.Text == "one" {
			found++
			if len(l.Node.Inlines) != 0 || len(l.Node.Spans) != 1 || l.Node.Spans[0].RawHTMLOpen == "" {
				t.Fatalf("neutral table/list element remained source: %+v", l.Node)
			}
		}
	}
	if found != 2 {
		t.Fatal("expected one neutral element in the list and table", d)
	}
	out, err := Export(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse([]byte(out))
	if err != nil || !reflect.DeepEqual(again, d) {
		t.Fatalf("table/list HTML changed: %q %+v %v", out, again, err)
	}
}

func TestInlineUnknownHTMLDoesNotHideSupportedSiblings(t *testing.T) {
	source := `before <font color=red>red</font> <!-- keep --> <time datetime="2026">today</time> <unknown>raw</unknown> after`
	d, err := Parse([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	n := d.Children[0]
	if !strings.Contains(n.Text, "red") || !strings.Contains(n.Text, "today") || len(n.Inlines) != 2 ||
		n.Inlines[0].Text != "<!-- keep -->" || n.Inlines[1].Text != "<unknown>raw</unknown>" {
		t.Fatalf("unknown inline content swallowed supported siblings: %+v", n)
	}
	fg, _ := document.ColorAt(n.Spans, strings.Index(n.Text, "red"))
	if fg != document.Color(color.NRGBA{R: 255, A: 255}) {
		t.Fatal("supported color was lost", n.Spans)
	}
	out, err := Export(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse([]byte(out))
	if err != nil || !reflect.DeepEqual(again, d) {
		t.Fatalf("mixed inline source changed: %q %+v %v", out, again, err)
	}
}

func TestEditableHTMLWithinMarkdown(t *testing.T) {
	d, err := Parse([]byte("prefix <b>bold **both**</b> <u>under</u><br>after\n"))
	if err != nil {
		t.Fatal(err)
	}
	n := d.Children[0]
	if n.Text != "prefix bold both under\nafter" {
		t.Fatal(n)
	}
	if !document.HasAttr(n.Spans, 7, 16, document.AttrBold) || !document.HasAttr(n.Spans, 17, 22, document.AttrUnderline) || len(n.Inlines) != 0 {
		t.Fatal(n)
	}
	out, err := Export(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if again.Children[0].Text != n.Text || !document.HasAttr(again.Children[0].Spans, 17, 22, document.AttrUnderline) {
		t.Fatal(out, again)
	}
}
func TestHTMLBlockDoesNotParseMarkdownInside(t *testing.T) {
	d, err := Parse([]byte("<div>\n**literal**\n</div>\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Children[0].Text != "**literal**" || len(d.Children[0].Spans) != 0 {
		t.Fatal(d)
	}
}
func TestRawDirectivesAndTrailingHTMLBlockTextStayIntact(t *testing.T) {
	for _, tc := range []struct{ src, first string }{
		{"<!-- note -->*literal*\nnext\n", "<!-- note -->*literal*"},
		{"<script>raw</script>1. *literal*\n", "<script>raw</script>1. *literal*"},
		{"<?php echo '>'; ?>\nrest\n", "<?php echo '>'; ?>"},
		{"<div></div>\n```go\nnot code\n```\n", "<div></div>\n```go\nnot code\n```"},
	} {
		d, err := Parse([]byte(tc.src))
		if err != nil {
			t.Fatal(err)
		}
		if d.Children[0].Kind != document.HTMLBlock || d.Children[0].Text != tc.first {
			t.Fatalf("raw region changed: %q -> %+v", tc.src, d)
		}
		out, err := Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse([]byte(out))
		if err != nil || again.Children[0].Text != tc.first {
			t.Fatal(out, again, err)
		}
	}
	src := "before <![CDATA[>&<]]> after"
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Export(d)
	if err != nil || !strings.Contains(out, "<![CDATA[>&<]]>") {
		t.Fatal(out, err)
	}
	again, err := Parse([]byte(out))
	if err != nil || again.Children[0].Text != d.Children[0].Text || again.Children[0].Inlines[0].Text != "<![CDATA[>&<]]>" {
		t.Fatal(out, again, err)
	}
}
func TestHTMLImageAbsentAlternativeRemainsAbsent(t *testing.T) {
	d, err := Parse([]byte(`text <img src="a.png" title="picture">`))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Children[0].Inlines[0].AltOmitted {
		t.Fatal(d)
	}
	out, err := Export(d)
	if err != nil || strings.Contains(out, "alt=") {
		t.Fatal(out, err)
	}
}
func TestCodeBlockTextContainsItsActualFinalNewline(t *testing.T) {
	d, err := Parse([]byte("```go\nx\n```\n"))
	if err != nil {
		t.Fatal(err)
	}
	if d.Children[0].Text != "x\n" {
		t.Fatalf("code text lost final newline: %q", d.Children[0].Text)
	}
	out, err := Export(d)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse([]byte(out))
	if err != nil || again.Children[0].Text != "x\n" {
		t.Fatal(out, again, err)
	}
}

package html_test

import (
	"image/color"
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	htmlformat "github.com/golang-gui/goui-richtext/html"
	"github.com/golang-gui/goui-richtext/markdown"
)

func TestReadmeHTMLPresentationAndRoundTrip(t *testing.T) {
	const src = `<p align="center"><img src="logo.svg" width="400" alt="Logo"></p>
<h1 align="center">Centered title</h1>
<p style="text-align: right"><a href="local.md">中文</a></p>`
	d, err := markdown.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Children) != 3 || d.Children[0].Alignment != document.AlignCenter || d.Children[1].Kind != document.Heading || d.Children[1].Alignment != document.AlignCenter || d.Children[2].Alignment != document.AlignRight {
		t.Fatal("aligned HTML stayed source or lost alignment", d)
	}
	in := d.Children[0].Inlines[0]
	if in.Kind != document.ImageInline || in.Width != 400 || in.Height != 0 || in.Source != "logo.svg" {
		t.Fatal("image lost dimensions", in)
	}
	for _, output := range []func(document.Document) (string, error){markdown.Export, htmlformat.Export} {
		text, err := output(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := markdown.Parse([]byte(text))
		if err != nil || !reflect.DeepEqual(again, d) {
			t.Fatalf("presentation metadata changed: %s\n%+v %v", text, again, err)
		}
	}
}

func TestFontAndNeutralMarkupHTMLRoundTrip(t *testing.T) {
	src := `<p>before <time datetime='2026'><span title="label"><font color="#f00">red <b>bold</b></font></span></time> after</p>`
	d := parse(t, src)
	n := d.Children[0]
	if n.Text != "before red bold after" || len(n.Inlines) != 0 {
		t.Fatal("HTML did not render as text", n)
	}
	fg, _ := document.ColorAt(n.Spans, strings.Index(n.Text, "red"))
	if fg != document.Color(color.NRGBA{R: 255, A: 255}) {
		t.Fatal("font color lost", fg)
	}
	out, err := htmlformat.Export(d)
	if err != nil || !strings.Contains(out, `<time datetime='2026'>`) || !strings.Contains(out, `<span title="label">`) {
		t.Fatal("neutral tag attributes not retained", out, err)
	}
	again := parse(t, out)
	if !reflect.DeepEqual(again, d) {
		t.Fatalf("HTML round trip changed presentation\n%s\n%+v\n%+v", out, d, again)
	}
}

func TestDivAlignmentInheritanceAndUnsupportedStyles(t *testing.T) {
	d := parse(t, `<div align="center"><h2>title</h2><p align="right">override</p><blockquote><p>quote</p></blockquote></div>`)
	if len(d.Children) != 3 || d.Children[0].Alignment != document.AlignCenter || d.Children[1].Alignment != document.AlignRight || d.Children[2].Children[0].Alignment != document.AlignCenter {
		t.Fatal(d)
	}
	for _, src := range []string{`<p style="text-align:center;color:red">x</p>`, `<h1 align="justify">x</h1>`, `<div align="center"><pre>x</pre></div>`} {
		n := parse(t, src).Children[0]
		if n.Kind != document.HTMLBlock || n.Text != src {
			t.Fatal("unsupported layout was dropped", src, n)
		}
	}
	for _, value := range []string{"", "0", "-1", "12.5", "40%", "1048577"} {
		src := `<img src="x" width="` + value + `">`
		n := parse(t, "<p>"+src+"</p>").Children[0]
		if len(n.Inlines) != 1 || n.Inlines[0].Kind != document.RawInline || n.Inlines[0].Text != src {
			t.Fatal("unsupported image size was dropped", src, n)
		}
	}
	for _, src := range []string{`<p align="center"></p>`, `<p><img src="x" height="90"></p>`, `<p><img src="x" width="80" height="90"></p>`} {
		d := parse(t, src)
		out, err := htmlformat.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again := parse(t, out)
		if !reflect.DeepEqual(again, d) || strings.Contains(out, "style=") {
			t.Fatal(src, out, again)
		}
	}
}

// 使用逐字节独立预期，避免导入/导出同时丢属性却互相比对通过。
func TestTextColorExchange(t *testing.T) {
	src := `<p><b><span style="color:red; background-color:#ffff00">ab<span style="color:rgb(0,0,255)">cd</span>ef</span></b></p>`
	d, err := htmlformat.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	check := func(doc document.Document) {
		t.Helper()
		n := doc.Children[0]
		if n.Text != "abcdef" || len(n.Inlines) != 0 {
			t.Fatal(n)
		}
		for i := 0; i < 6; i++ {
			fg, bg := document.ColorAt(n.Spans, i)
			want := color.NRGBA{R: 255, A: 255}
			if i >= 2 && i < 4 {
				want = color.NRGBA{B: 255, A: 255}
			}
			if fg != document.Color(want) || bg != document.Color(color.NRGBA{R: 255, G: 255, A: 255}) || !document.HasAttr(n.Spans, i, i+1, document.AttrBold) {
				t.Fatal(i, fg, bg, n)
			}
		}
	}
	check(d)
	for _, export := range []func(document.Document) (string, error){htmlformat.Export, markdown.Export} {
		out, err := export(d)
		if err != nil {
			t.Fatal(err)
		}
		back, err := markdown.Parse([]byte(out))
		if err != nil {
			t.Fatal(out, err)
		}
		check(back)
	}
	for _, css := range []string{"color:bogus", "color:red; margin:1px", "background:url(x)", "color:var(--x)"} {
		raw := `<span style="` + css + `">keep</span>`
		doc, err := htmlformat.Parse([]byte("<p>" + raw + "</p>"))
		if err != nil || len(doc.Children[0].Inlines) != 1 || doc.Children[0].Inlines[0].Text != raw {
			t.Fatal(raw, doc, err)
		}
	}
}
func TestMarkdownColoredLiteralAndCode(t *testing.T) {
	for _, text := range []string{"**literal** [not a link](x) & < >", "中文 two  spaces", "first\nsecond"} {
		d, _ := document.New(document.Node{Text: text, Spans: []document.Span{{Start: 0, End: len(text), Foreground: document.Color(color.NRGBA{R: 20, G: 40, B: 60, A: 127})}}})
		out, err := markdown.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		got, err := markdown.Parse([]byte(out))
		if err != nil || len(got.Children) != 1 || got.Children[0].Text != text {
			t.Fatal(out, got, err)
		}
		for i := 0; i < len(text); i++ {
			fg, _ := document.ColorAt(got.Children[0].Spans, i)
			if fg != d.Children[0].Spans[0].Foreground {
				t.Fatal(out, i, fg)
			}
		}
	}
}

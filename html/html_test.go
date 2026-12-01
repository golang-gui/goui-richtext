package html_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	htmlformat "github.com/golang-gui/goui-richtext/html"
	"github.com/golang-gui/goui-richtext/markdown"
)

func parse(t *testing.T, src string) document.Document {
	t.Helper()
	d, err := htmlformat.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func TestFormattingWhitespaceAndEntities(t *testing.T) {
	d := parse(t, "<p> A  &amp;\n B&nbsp; C <strong>bold <em>both</em></strong><br>tail<u>u</u></p>")
	n := d.Children[0]
	if n.Text != "A & B\u00a0 C bold both\ntailu" {
		t.Fatalf("wrong HTML text %q", n.Text)
	}
	for _, tc := range []struct {
		text string
		attr document.Attr
	}{{"bold", document.AttrBold}, {"both", document.AttrItalic}, {"u", document.AttrUnderline}} {
		start := strings.LastIndex(n.Text, tc.text)
		if !document.HasAttr(n.Spans, start, start+len(tc.text), tc.attr) {
			t.Fatalf("missing %v on %q: %+v", tc.attr, tc.text, n.Spans)
		}
	}
	if !reflect.DeepEqual(n.HardBreaks, []int{strings.IndexByte(n.Text, '\n')}) {
		t.Fatal(n.HardBreaks)
	}
	plain := parse(t, "<p>&amp;ouml; &lt;b&gt; &nbsp; &#x1f642;</p>").Children[0]
	if plain.Text != "&ouml; <b> \u00a0 🙂" {
		t.Fatalf("entities decoded twice: %q", plain.Text)
	}
}

func TestExportSeparatesSoftAndHardBreakPresentation(t *testing.T) {
	const soft = `<data value="&#10;"> </data>`
	for _, tc := range []struct {
		name, source, want string
	}{
		{"soft paragraph", "foo\nbaz\n", "<p>foo&#10;baz</p>\n"},
		{"hard paragraph", "foo  \nbaz\n", "<p>foo<br>baz</p>\n"},
		{"heading", "first\nsecond\n===\n", "<h1>first&#10;second</h1>\n"},
		{"tight list", "- first\n  second\n", "<ul>\n<li>first&#10;second</li>\n</ul>\n"},
		{"formatted and spaced", `<p style="white-space: pre-wrap"> <b>甲&#10;乙  丙<br>丁</b> </p>`,
			`<p style="white-space: pre-wrap"> <strong>甲` + soft + "乙  丙<br>丁</strong> </p>\n"},
		{"consecutive soft breaks", `<p style="white-space: pre-wrap">a&#10;&#10;b</p>`,
			`<p style="white-space: pre-wrap">a` + soft + soft + "b</p>\n"},
		{"aligned table cell", `<table><tr><td align="right" style="white-space: pre-wrap">a&#10;b  c<br>d</td></tr></table>`,
			"<table>\n<tr>" + `<td align="right" style="white-space: pre-wrap">a` + soft + "b  c<br>d</td></tr>\n</table>\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := markdown.Parse([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			out, err := htmlformat.Export(d)
			if err != nil || out != tc.want {
				t.Fatalf("HTML got %q, want %q, error %v", out, tc.want, err)
			}
			again := parse(t, out)
			if !markdown.EditingEquivalent(d, again) {
				t.Fatalf("HTML round trip changed the model\nbefore: %+v\nafter: %+v", d.Project().Leaves, again.Project().Leaves)
			}
		})
	}
}

func TestNewlineReferenceUsesNormalWhitespaceFlow(t *testing.T) {
	n := parse(t, `<p>&#10;alpha&#10;<strong> beta</strong> &amp;#10;<br>&#10;tail&#10;</p>`).Children[0]
	const want = "alpha\nbeta &#10;\ntail"
	if n.Text != want || !reflect.DeepEqual(n.HardBreaks, []int{len("alpha\nbeta &#10;")}) {
		t.Fatalf("normal HTML whitespace changed: %+v", n)
	}
	if !document.HasAttr(n.Spans, len("alpha\n"), len("alpha\nbeta"), document.AttrBold) {
		t.Fatalf("soft break displaced the bold range: %+v", n.Spans)
	}
}

func TestAlignedMarkdownKeepsSoftBreakProjection(t *testing.T) {
	const source = `<p align="center" style="white-space: pre-wrap">a&#10;b<br>c</p>`
	before, err := markdown.ParseEditing([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	out, err := markdown.ExportEditingCanonical(before)
	if err != nil {
		t.Fatal(err)
	}
	after, err := markdown.ParseEditing([]byte(out))
	if err != nil || !markdown.EditingEquivalent(before, after) {
		t.Fatalf("aligned Markdown changed the model: %q %+v %v", out, after, err)
	}
}

func TestUnknownRegionsRemainSource(t *testing.T) {
	for _, src := range []string{"<div class=\"custom\"><b>text</b></div>", "<script>window.alert('never execute')</script>", "<table><tr><td colspan=\"2\">x</td></tr></table>", "<p><b>unclosed</p>", "<!-- comment -->"} {
		d := parse(t, src)
		if len(d.Children) != 1 || d.Children[0].Kind != document.HTMLBlock || d.Children[0].Text != src {
			t.Fatalf("source not retained: %s -> %+v", src, d)
		}
		out, err := htmlformat.Export(d)
		if err != nil || strings.TrimSuffix(out, "\n") != src {
			t.Fatal(out, err)
		}
	}
	src := "<span style=\"color:red; font-variant:small-caps\">colored</span>"
	d := parse(t, "<p><b>before "+src+" after</b></p>")
	n := d.Children[0]
	if len(n.Inlines) != 1 || n.Inlines[0].Text != src {
		t.Fatal(n.Inlines)
	}
	at := n.Inlines[0].Offset
	if !document.HasAttr(n.Spans, at, at+len(document.ObjectText), document.AttrBold) {
		t.Fatal("unsupported child lost outer formatting", n)
	}
}
func TestPrePreservesLiteralWhitespace(t *testing.T) {
	for _, text := range []string{"x", "x\n", "x\n  y\n", "\tline\n\n"} {
		d := parse(t, "<pre><code>"+text+"</code></pre>")
		if d.Children[0].Kind != document.CodeBlock || d.Children[0].Text != text {
			t.Fatalf("pre text changed %q: %+v", text, d)
		}
		out, err := htmlformat.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "<code>"+text+"</code>") {
			t.Fatalf("pre export changed whitespace: %q", out)
		}
		md, err := markdown.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := markdown.Parse([]byte(md))
		if err != nil || !markdown.EditingEquivalent(d, again) {
			t.Fatalf("pre/Markdown text changed %q -> %q: %+v %v", text, md, again, err)
		}
	}
}
func TestLinksImagesAndExplicitUnderline(t *testing.T) {
	d := parse(t, `<p><u><a href="" title="empty">under</a></u> <img src="a&amp;b.png" alt="A &amp; B" title="pic"></p>`)
	n := d.Children[0]
	if !document.HasAttr(n.Spans, 0, 5, document.AttrLink) || !document.HasAttr(n.Spans, 0, 5, document.AttrUnderline) {
		t.Fatal(n.Spans)
	}
	if len(n.Inlines) != 1 || n.Inlines[0].Source != "a&b.png" || n.Inlines[0].Text != "A & B" {
		t.Fatal(n.Inlines)
	}
	e, err := document.NewEditor(d)
	if err != nil {
		t.Fatal(err)
	}
	id := n.ID
	if err = e.SetSelection(document.Selection{Anchor: document.Position{Node: id}, Caret: document.Position{Node: id, Offset: 5}}); err != nil {
		t.Fatal(err)
	}
	if err = e.SetLink("", ""); err != nil {
		t.Fatal(err)
	}
	if !document.HasAttr(e.Document().Children[0].Spans, 0, 5, document.AttrUnderline) {
		t.Fatal("link removal cleared explicit underline")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), d) {
		t.Fatal("link undo lost imported marks")
	}
}

func TestImageWithoutSourceRemainsSource(t *testing.T) {
	const source = `<img alt="unresolved">`
	n := parse(t, "<p>before "+source+" after</p>").Children[0]
	if len(n.Inlines) != 1 || n.Inlines[0].Kind != document.RawInline || n.Inlines[0].Text != source {
		t.Fatal("missing src was changed to an empty URL", n)
	}
}
func TestTableHeadersAndMarkdownFallback(t *testing.T) {
	for _, src := range []string{
		`<table><tr><td>a</td><td>b</td></tr><tr><td>c</td><td>d</td></tr></table>`,
		`<table><tr><th>a</th><td>b</td></tr><tr><th>c</th><td>d</td></tr></table>`,
		`<table><thead><tr><th align="left">a</th><th align="right">b</th></tr></thead><tbody><tr><td align="left">c</td><td align="right">d</td></tr></tbody></table>`,
	} {
		d := parse(t, src)
		table := d.Children[0]
		if table.Kind != document.Table {
			t.Fatal("simple table stayed source", d)
		}
		out, err := markdown.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := markdown.Parse([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		got := again.Children[0]
		for i, row := range table.Children {
			for j, cell := range row.Children {
				if got.Children[i].Children[j].Header != cell.Header || got.Children[i].Children[j].Text != cell.Text {
					t.Fatalf("table cell changed: %s", out)
				}
			}
		}
	}
}
func TestFileRetainsShellAndBodyCanBeEdited(t *testing.T) {
	prefix := `<!doctype html><html lang="zh"><head><title>Document &amp; title</title><style>p{color:red}</style></head><body class="article">`
	suffix := "</body></html>"
	f, err := htmlformat.ParseFile([]byte(prefix + "<p>body</p>" + suffix))
	if err != nil {
		t.Fatal(err)
	}
	if !f.HasMetadata() || f.Document.Children[0].Text != "body" {
		t.Fatal("file shell leaked into editable body", f)
	}
	e, err := document.NewEditor(f.Document)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.InsertText("new ", false); err != nil {
		t.Fatal(err)
	}
	out, err := f.Export(e.Document())
	if err != nil || out != prefix+"<p>new body</p>\n"+suffix {
		t.Fatalf("file shell changed: %q %v", out, err)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), f.Document) {
		t.Fatal("body edit undo failed")
	}
}

func FuzzHTMLRoundTrip(f *testing.F) {
	for _, s := range []string{"<p>x <u>under</u></p>", "<table><tr><td>x</td></tr></table>", "<script>1 < 2</script>", "<b>x</b>", `<p align="center"><img src="logo.svg" width="400"></p>`, `<div style="text-align:right"><h1>title</h1></div>`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 8192 {
			return
		}
		d, err := htmlformat.Parse([]byte(src))
		if err != nil {
			return
		}
		if err = d.Validate(); err != nil {
			t.Fatal(err)
		}
		out, err := htmlformat.Export(d)
		if err != nil {
			t.Fatal(err)
		}
		again, err := htmlformat.Parse([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		if err = again.Validate(); err != nil {
			t.Fatal(err)
		}
		second, err := htmlformat.Export(again)
		if err != nil {
			t.Fatal(err)
		}
		if second != out {
			t.Fatalf("HTML changes on repeated serialization: %q -> %q", out, second)
		}
	})
}

func TestTaskCheckboxesInsideLooseParagraphs(t *testing.T) {
	for _, src := range []string{`<ul><li><input disabled type="checkbox" checked> done</li></ul>`, `<ul><li>
<p><input disabled type="checkbox" checked> done</p></li></ul>`} {
		d := parse(t, src)
		if d.Children[0].Children[0].Task != document.TaskChecked || d.Children[0].Children[0].Children[0].Text != "done" {
			t.Fatal("HTML checkbox did not import as editable task", d)
		}
	}
}
func TestCellAlignmentStyleAndUnknownStylePreservation(t *testing.T) {
	d := parse(t, `<table><tr><td style="text-align:right">x</td></tr></table>`)
	if d.Children[0].Kind != document.Table || d.Children[0].Alignments[0] != document.AlignRight {
		t.Fatal(d)
	}
	src := `<table><tr><td style="text-align:right;color:red">x</td></tr></table>`
	d = parse(t, src)
	if d.Children[0].Kind != document.HTMLBlock || d.Children[0].Text != src {
		t.Fatal("unknown CSS was silently dropped", d)
	}
}

func TestCodeInfoAndShellSourceDoNotLoseMetadata(t *testing.T) {
	d := parse(t, `<pre><code class="language-go" data-markdoc-info="go &amp; options">x
</code></pre>`)
	if d.Children[0].Info != "go & options" {
		t.Fatal(d)
	}
	body, err := htmlformat.Export(d)
	if err != nil || !strings.Contains(body, `<code class="language-go" title="go &amp; options">`) {
		t.Fatalf("HTML lost the fence information: %q (%v)", body, err)
	}
	if got := parse(t, body).Children[0]; got.Info != d.Children[0].Info || got.Text != d.Children[0].Text {
		t.Fatalf("HTML changed the fence information or body: %+v", got)
	}
	md, err := markdown.Export(d)
	if err != nil {
		t.Fatal(err)
	}
	round, err := markdown.Parse([]byte(md))
	if err != nil || round.Children[0].Info != "go & options" {
		t.Fatal(md, round, err)
	}
	src := `<pre><code class="language-go" data-markdoc-info="other">x</code></pre>`
	if got := parse(t, src).Children[0]; got.Kind != document.HTMLBlock || got.Text != src {
		t.Fatal("conflicting metadata was rewritten", got)
	}
	src = `<p>outside</p><html><head></head><body><p>inside</p></body></html>`
	f, err := htmlformat.ParseFile([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.Export(f.Document)
	want := "<p>outside</p>\n<html><head></head><body><p>inside</p></body></html>\n"
	if err != nil || out != want || len(f.Document.Children) != 2 || f.Document.Children[0].Text != "outside" || f.Document.Children[1].Kind != document.HTMLBlock {
		t.Fatal("visible outer content was hidden", out, err)
	}
}

func TestBodyRangePreservesSourceByteOffsets(t *testing.T) {
	for _, tc := range []struct {
		prefix, body, suffix string
	}{
		{"<!doctype html><html><head><title>标题</title></head><body>", "\r\n<p>正文 🙂</p>\r\n", "</body></html>\r\n"},
		{"<body class=\"note\">", "", "</body>"},
		{"", "<p>fragment</p>", ""},
		{"", "<p>outside</p><body>text</body>", ""},
		{"", "<html><head></head><body>unclosed", ""},
	} {
		src := tc.prefix + tc.body + tc.suffix
		start, end := htmlformat.BodyRange(src)
		if start != len(tc.prefix) || end != len(tc.prefix)+len(tc.body) {
			t.Fatalf("body range for %q is [%d, %d)", src, start, end)
		}
	}
}

func TestExportBlockRetainsExplicitEmptyAndLiteralBlocks(t *testing.T) {
	const literal = "<unknown>source</unknown>\n"
	d, err := document.New(document.Node{Kind: document.Paragraph}, document.Node{Kind: document.HTMLBlock, Text: literal})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"<p></p>", literal} {
		if got, err := htmlformat.ExportBlock(d.Children[i]); err != nil || got != want {
			t.Fatalf("export block %d: got %q, want %q, error %v", i, got, want, err)
		}
	}
	invalid := parse(t, "<table><tr><td>text</td></tr></table>").Children[0]
	invalid.Alignments = nil
	if _, err := htmlformat.ExportBlock(invalid); err == nil {
		t.Fatal("export accepted a table with missing column alignments")
	}
}

func TestPlainTextAndInlineTextProjectTheSameLabel(t *testing.T) {
	const src = `<h2>&lt;b&gt;  <strong>标题</strong><br/> <!-- omitted --><img src="a.png" alt="图标 &amp;"> &amp;#65311;</h2>`
	const want = "<b> 标题 图标 & &#65311;"
	if got := htmlformat.PlainText(src); got != want {
		t.Fatalf("plain text %q, want %q", got, want)
	}
	n := parse(t, strings.Replace(src, "<!-- omitted -->", "", 1)).Children[0]
	if got := htmlformat.InlineText(n); got != want {
		t.Fatalf("inline text %q, want %q", got, want)
	}
}

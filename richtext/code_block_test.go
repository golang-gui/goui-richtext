package richtext

import (
	"image/color"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-sourceview/language"
	"github.com/golang-gui/goui-sourceview/scheme"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
	"github.com/golang-gui/goui/theme/modern"
)

func TestCodeTerminatingLinePreservesBlankRowsAndFullGeometry(t *testing.T) {
	for _, tc := range []struct {
		text            string
		lines           []typography.TextLine
		passive, active float32
	}{
		{"", []typography.TextLine{{Height: 20}}, 20, 20},
		{"x", []typography.TextLine{{Length: 1, Height: 20}}, 20, 20},
		{"x\n", []typography.TextLine{{Length: 2, Height: 20}, {Start: 2, Y: 20, Height: 20}}, 20, 40},
		{"\n", []typography.TextLine{{Length: 1, Height: 20}, {Start: 1, Y: 20, Height: 20}}, 20, 40},
		{"x\n\n", []typography.TextLine{{Length: 2, Height: 20}, {Start: 2, Length: 1, Y: 20, Height: 20}, {Start: 3, Y: 40, Height: 20}}, 40, 60},
	} {
		g := textedit.NewGeometry(tc.lines, nil, len(tc.text), 20)
		if got := codeDisplayHeight(tc.text, &g, tc.active, false); got != tc.passive {
			t.Fatalf("%q passive height=%g want %g", tc.text, got, tc.passive)
		}
		if got := codeDisplayHeight(tc.text, &g, tc.active, true); got != tc.active {
			t.Fatalf("%q caret row collapsed: %g", tc.text, got)
		}
		if len(tc.lines) > 1 {
			if p := g.Hit(geometry.Point{Y: tc.active}); p.Offset != len(tc.text) {
				t.Fatalf("%q terminal byte position lost: %+v", tc.text, p)
			}
		}
	}
}

func TestCodeSyntaxUsesFenceAndCarriesLineState(t *testing.T) {
	for _, tc := range []struct {
		info, text, sample string
		kind               language.Kind
	}{
		{"rust", "fn main() {}", "fn", language.KindKeyword},
		{"c", "int main() { return 0; }", "return", language.KindKeyword},
		{"cpp", "namespace example {}", "namespace", language.KindKeyword},
		{"json title=sample", `{"中文": true}`, "true", language.KindKeyword},
		{"xml", "<!-- start\ninside\n-->\n<a/>", "inside", language.KindComment},
		{"html", `<a class="card">text</a>`, "class", language.KindAttribute},
		{"jsonc", "{\n// note\n\"a\": 1,\n}", "note", language.KindComment},
		{"jsonlines", "{\"a\": 1}\n{\"b\": 2}\n", "\"b\"", language.KindProperty},
		{"toml", "value = \"\"\"start\ninside\nend\"\"\"", "inside", language.KindString},
		{"yml", "value: true\n", "true", language.KindKeyword},
		{"ini", "[section]\nkey = value\n", "[section]", language.KindTag},
		{"bash", "# comment\necho \"hi\"\n", "comment", language.KindComment},
		{"http", "POST /api HTTP/1.1\nHost: example.com\n\n{\"a\": 1}\n", "POST", language.KindKeyword},
		{"sql", "SELECT id FROM users;\n", "SELECT", language.KindKeyword},
		{"protobuf", "message User {\n  string name = 1;\n}\n", "message", language.KindKeyword},
		{"go", "package main\n\n/* start\ninside\n*/\nfunc main() {}\n", "inside", language.KindComment},
		{"python", "def greet(name):\n    return \"\"\"start\ninside\nend\"\"\"\n", "inside", language.KindString},
		{"javascript", "const s = `start\ninside\nend`;\n", "inside", language.KindString},
		{"typescript", "interface User { name: string }\n", "interface", language.KindKeyword},
		{"css", "a.card { color: red; }\n", "color", language.KindProperty},
		{"makefile", "all: build\n\t@echo done\n", "all", language.KindProperty},
		{"cmake", "add_executable(app main.c)\n", "add_executable", language.KindKeyword},
		{"nginx", "server {\n    listen 80;\n}\n", "listen", language.KindKeyword},
		{"dockerfile", "FROM alpine:3.20\n", "FROM", language.KindKeyword},
		{"md", "# Heading\n", "Heading", language.KindHeading},
	} {
		t.Run(tc.info, func(t *testing.T) {
			s := newCodeSyntax(tc.text, tc.info)
			s.advance(time.Time{})
			if s.err != nil || !s.done {
				t.Fatal("SourceView 词法分析失败", s.err)
			}
			at := strings.Index(tc.text, tc.sample)
			found, previous := false, 0
			for _, token := range s.tokens {
				if token.Start < previous || token.End > len(tc.text) || !utf8.ValidString(tc.text[:token.Start]) || !utf8.ValidString(tc.text[:token.End]) || strings.Contains(tc.text[token.Start:token.End], "\n") {
					t.Fatal("token 坐标不是块内 UTF-8 范围", token)
				}
				previous = token.End
				found = found || token.Start <= at && token.End >= at+len(tc.sample) && token.Kind == tc.kind
			}
			if !found {
				t.Fatal("没有复用正确的语言或跨行状态", tc.sample, s.tokens)
			}
		})
	}
	for _, info := range []string{"", "text", "txt", "plaintext", "unknown-language", "not-a-language"} {
		s := newCodeSyntax(`{"key": true}`, info)
		s.advance(time.Time{})
		if !s.done || s.err != nil || len(s.tokens) != 0 {
			t.Fatal("空／未知语言不能根据内容猜测高亮", info)
		}
	}
}

func TestCodeLanguageAliasesSelectCanonicalDefinitions(t *testing.T) {
	for _, tc := range []struct{ alias, canonical, text string }{
		{"sh", "shell", "echo hi\n"},
		{"bash", "shell", "echo hi\n"},
		{"yml", "yaml", "value: true\n"},
		{"md", "markdown", "# Heading\n"},
		{"js", "javascript", "const x = 1;\n"},
		{"ts", "typescript", "const x: number = 1;\n"},
		{"py", "python", "def f():\n    pass\n"},
		{"golang", "go", "package main\n"},
		{"proto", "protobuf", "message M {}\n"},
		{"make", "makefile", "all:\n"},
		{"docker", "dockerfile", "FROM scratch\n"},
		{"jsonl", "jsonlines", "{\"a\": 1}\n"},
		{"ndjson", "jsonlines", "{\"a\": 1}\n"},
	} {
		t.Run(tc.alias, func(t *testing.T) {
			alias, canonical := newCodeSyntax(tc.text, tc.alias), newCodeSyntax(tc.text, tc.canonical)
			alias.advance(time.Time{})
			canonical.advance(time.Time{})
			if alias.err != nil || canonical.err != nil || alias.languageID != canonical.languageID || !reflect.DeepEqual(alias.tokens, canonical.tokens) {
				t.Fatalf("别名没有选择同一 SourceView 定义：%+v / %+v", alias.tokens, canonical.tokens)
			}
		})
	}
	for _, info := range []string{"text", "txt", "plain", "plaintext", "TEXT"} {
		s := newCodeSyntax("func main() {}\n", info)
		s.advance(time.Time{})
		if s.languageID != language.Plain || !s.done || len(s.tokens) != 0 {
			t.Fatalf("纯文本别名仍参与高亮：%q", info)
		}
	}
	for info, want := range map[string]string{
		"JSON": "json", "Go": "go", "GOLANG": "go", "Py": "python",
		"JSONL": "jsonlines", "NDJSON": "jsonlines", " text ": "", "Rust": "rust",
	} {
		if got := CodeLanguageID(info); got != want {
			t.Fatalf("CodeLanguageID(%q)=%q want %q", info, got, want)
		}
	}
}

// HTML 内层脚本、样式由新版 SourceView 复用 JS/CSS 扫描器；MarkDoc 只消费 token。
func TestCodeSyntaxColorsHTMLScriptAndStyleBodies(t *testing.T) {
	for _, tc := range []struct {
		text, sample string
		kind         language.Kind
	}{
		{"<script>const x = 1;</script>", "const", language.KindKeyword},
		{"<style>a { color: red; }</style>", "color", language.KindProperty},
	} {
		s := newCodeSyntax(tc.text, "html")
		s.advance(time.Time{})
		at, found := strings.Index(tc.text, tc.sample), false
		for _, token := range s.tokens {
			found = found || token.Start <= at && token.End >= at+len(tc.sample) && token.Kind == tc.kind
		}
		if s.err != nil || !s.done || !found {
			t.Fatalf("HTML 内层语言没有着色：%q %+v %v", tc.sample, s.tokens, s.err)
		}
	}
}

// 截止时间已过时也只推进一个有界片段；再次调用可续扫，不能发布过期范围。
func TestCodeSyntaxResumesLongUnicodeLines(t *testing.T) {
	text := "{\"key\":\"" + strings.Repeat("世界e\u0301", 5000) + "\",\"valid\":true}\n"
	s := newCodeSyntax(text, "json")
	s.advance(time.Now().Add(-time.Second))
	if s.done || s.offset <= 0 || s.offset > 8192 || !utf8.ValidString(text[:s.offset]) {
		t.Fatal("一次分析没有遵守分块或 UTF-8 边界", s.offset, s.done)
	}
	for step := 0; !s.done && step < 100; step++ {
		s.advance(time.Now().Add(-time.Second))
	}
	if s.err != nil || !s.done || s.offset != len(text) {
		t.Fatal("分块扫描未收敛", s.offset, s.err)
	}
	for _, token := range s.tokens {
		if token.Kind == language.KindKeyword && text[token.Start:token.End] == "true" {
			return
		}
	}
	t.Fatal("长行末尾关键字丢失")
}

// 新语言同样沿用按行、按 UTF-8 边界分片的续扫；长原始字符串不能丢失状态。
func TestCodeSyntaxResumesLongGoRawString(t *testing.T) {
	text := "package main\n\nvar s = `" + strings.Repeat("世界e\u0301", 5000) + "`\n"
	s := newCodeSyntax(text, "go")
	s.advance(time.Now().Add(-time.Second))
	if s.done || s.offset <= 0 || s.offset > 8192 || !utf8.ValidString(text[:s.offset]) {
		t.Fatal("一次分析没有遵守分块或 UTF-8 边界", s.offset, s.done)
	}
	for step := 0; !s.done && step < 100; step++ {
		s.advance(time.Now().Add(-time.Second))
	}
	if s.err != nil || !s.done || s.offset != len(text) {
		t.Fatal("分块扫描未收敛", s.offset, s.err)
	}
	keyword, raw := false, false
	for _, token := range s.tokens {
		keyword = keyword || token.Kind == language.KindKeyword && text[token.Start:token.End] == "package"
		raw = raw || token.Kind == language.KindString && token.End-token.Start > 40000
	}
	if !keyword || !raw {
		t.Fatal("长原始字符串或关键字丢失", s.tokens)
	}
}

func TestCodeSyntaxHandlesEmptyLinesAndRetractsLongPrefixes(t *testing.T) {
	for _, info := range []string{
		"json", "xml", "html", "toml", "yaml", "shell", "markdown",
		"jsonc", "jsonlines", "http", "sql", "protobuf", "go", "python",
		"javascript", "typescript", "css", "ini", "makefile", "cmake", "nginx", "dockerfile",
	} {
		for _, text := range []string{"", "\n", "\n\n"} {
			s := newCodeSyntax(text, info)
			s.advance(time.Time{})
			if s.err != nil || !s.done || s.offset != len(text) {
				t.Fatal("空行状态没有正确结束", info, text, s.err)
			}
		}
	}
	key := strings.Repeat("世", 9000)
	s := newCodeSyntax(`{"`+key+`":true}`, "json")
	s.advance(time.Time{})
	if s.err != nil || !s.done {
		t.Fatal("长属性名分析失败", s.err)
	}
	for _, token := range s.tokens {
		if token.Start == 1 && token.End == len(key)+3 && token.Kind == language.KindProperty {
			return
		}
	}
	t.Fatal("属性名跨片段时没有撤回旧字符串范围", s.tokens)
}

type syntaxColorRange struct {
	start, length int
	color         color.NRGBA
}
type syntaxLayout struct {
	viewportLayout
	colors []syntaxColorRange
}

func (l *syntaxLayout) SetTextColor(start, length int, c color.Color) {
	l.colors = append(l.colors, syntaxColorRange{start, length, color.NRGBAModel.Convert(c).(color.NRGBA)})
}

func TestCodeHighlightUsesStylePartsAndPreservesState(t *testing.T) {
	previous := gui.App
	a := &appearanceApplication{sheet: modern.Sheet(modern.Options{})}
	gui.App = a
	t.Cleanup(func() { gui.App = previous })
	w := New()
	doc, _ := document.New(document.Node{Kind: document.CodeBlock, Info: "json", Text: `{"key": true}`})
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	before, selected, revision := w.Document(), w.Selection(), w.Revision()
	syntax := newCodeSyntax(doc.Children[0].Text, "json")
	l := &syntaxLayout{}
	c := &blockCache{syntax: syntax, layout: l}
	if w.highlightCode(c) || len(l.colors) == 0 {
		t.Fatal("短代码块未着色")
	}
	first := append([]syntaxColorRange(nil), l.colors...)
	if w.highlightCode(c) || !reflect.DeepEqual(first, l.colors) {
		t.Fatal("已完成的高亮每次绘制重复设置颜色")
	}
	var lightKeyword bool
	for _, r := range first {
		lightKeyword = lightKeyword || r.start == 8 && r.length == 4 && r.color == scheme.Light().Color(language.KindKeyword)
	}
	if !lightKeyword {
		t.Fatal("没有使用 SourceView 亮色前景", first)
	}
	a.sheet = modern.Sheet(modern.Options{Dark: true})
	w.StyleChanged()
	c.syntaxApplied, l.colors = false, nil
	w.highlightCode(c)
	if reflect.DeepEqual(first, l.colors) || c.syntax != syntax || !syntax.done || !reflect.DeepEqual(w.Document(), before) || w.Selection() != selected || w.Revision() != revision {
		t.Fatal("主题切换应仅重绘、复用词法缓存且保留编辑状态")
	}
	a.sheet = style.Sheet(style.Name(StyleCodeBlock).Part("keyword").ForegroundColor(color.NRGBA{R: 231, G: 42, A: 255}))
	c.syntaxApplied, l.colors = false, nil
	w.highlightCode(c)
	if len(l.colors) != 1 || l.colors[0].color.R != 231 {
		t.Fatal("用户不能通过 StyleName/Part 自定义高亮", l.colors)
	}
}

type syntaxTypography struct{ viewportTypography }

func (c *syntaxTypography) NewTextLayout(text string, f typography.TextFormat, width, height float32) (typography.TextLayout, error) {
	l, err := c.viewportTypography.NewTextLayout(text, f, width, height)
	if err != nil {
		return nil, err
	}
	return &syntaxLayout{viewportLayout: *l.(*viewportLayout)}, nil
}

// 经过实际缓存入口验证复用和失效，不能只手工复位 syntaxApplied。
func TestCodeSyntaxCacheFollowsBlockLayoutLifecycle(t *testing.T) {
	previous := gui.App
	context := &syntaxTypography{}
	gui.App = typographyApplication{context: context}
	w := New()
	t.Cleanup(func() {
		w.releaseAllLayouts()
		gui.App = previous
		if context.live != 0 {
			t.Fatal("高亮仍持有已销毁布局", context.live)
		}
	})
	doc, err := document.New(document.Node{Kind: document.CodeBlock, Info: "json", Text: `{"key": true}`})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	syntax, native := w.caches[0].syntax, w.caches[0].layout
	if syntax == nil || !syntax.done || !w.caches[0].syntaxApplied {
		t.Fatal("代码块没有建立高亮缓存")
	}
	w.Arrange(geometry.Rect(0, 0, 400, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if w.caches[0].layout == native || w.caches[0].syntax != syntax {
		t.Fatal("换宽应该重建原生布局，但复用分析结果")
	}
	w.StyleChanged()
	w.Measure(layout.Loose(geometry.Size{Width: 400, Height: 400}))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if w.caches[0].syntax != syntax || !w.caches[0].syntaxApplied {
		t.Fatal("主题变化丢失词法缓存或没有重新应用颜色")
	}
	if err = w.SetCodeLanguage(""); err != nil {
		t.Fatal(err)
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if w.caches[0].syntax == syntax || len(w.caches[0].layout.(*syntaxLayout).colors) != 0 {
		t.Fatal("纯文本沿用了旧 token 或着色")
	}
	if err = w.SetCodeLanguage("json"); err != nil {
		t.Fatal(err)
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	syntax = w.caches[0].syntax
	if err = w.InsertText(" "); err != nil {
		t.Fatal(err)
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if w.caches[0].syntax == syntax || w.caches[0].syntax.text != w.Document().Children[0].Text {
		t.Fatal("编辑后仍使用旧的语法范围")
	}
	w.releaseCache(&w.caches[0])
	if w.caches[0].syntax != nil || context.live != 0 {
		t.Fatal("块淘汰没有释放语法和原生资源")
	}
}

func TestCodeLanguagePreviewChangesOnlyPresentation(t *testing.T) {
	previous := gui.App
	context := &syntaxTypography{}
	gui.App = typographyApplication{context: context}
	w := New()
	t.Cleanup(func() {
		w.releaseAllLayouts()
		gui.App = previous
		if context.live != 0 {
			t.Fatal("preview retained native layouts", context.live)
		}
	})
	doc, err := document.New(document.Node{Kind: document.CodeBlock, Info: "go title=x", Text: "package main\n"}, document.Node{Kind: document.CodeBlock, Info: "json", Text: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.Arrange(geometry.Rect(0, 0, 600, 400))
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	selection, revision, second := w.Selection(), w.Revision(), w.caches[1].layout
	if !w.PreviewCodeBlockLanguage(doc.Children[0].ID, "py") {
		t.Fatal("valid preview was rejected")
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if got := w.caches[0].syntax.languageID; got != language.Python {
		t.Fatal("alias did not update the preview", got)
	}
	if !reflect.DeepEqual(w.Document(), doc) || w.Selection() != selection || w.Revision() != revision || w.caches[1].layout != second {
		t.Fatal("preview changed content, history, caret or another block")
	}
	if w.PreviewCodeBlockLanguage(doc.Children[0].ID, "bad name") || w.PreviewCodeBlockLanguage(999999, "go") {
		t.Fatal("invalid preview was accepted")
	}
	if !w.PreviewCodeBlockLanguage(0, "") {
		t.Fatal("preview could not be cleared")
	}
	w.LayoutVisible(w.Rect().Size, geometry.Point{})
	if got := w.caches[0].syntax.languageID; got != language.Go {
		t.Fatal("clearing the preview did not restore the original language", got)
	}
	if !w.PreviewCodeBlockLanguage(doc.Children[0].ID, "json") {
		t.Fatal("second preview was rejected")
	}
	if err := w.InsertText("x"); err != nil {
		t.Fatal(err)
	}
	if w.codePreviewNode != 0 {
		t.Fatal("document edit retained a stale preview")
	}
}

func TestOmittedNativeNewlinesRemainEditingBoundaries(t *testing.T) {
	lines := []typography.TextLine{{Length: 2, Height: 20, Width: 10}, {Start: 2, Length: 1, Y: 20, Height: 20}, {Start: 3, Y: 40, Height: 20}}
	clusters := []typography.TextCluster{{Start: 0, Length: 1, Width: 10, Height: 20}}
	g := textGeometry("x\n\n", lines, clusters, 20)
	for i := 0; i <= 3; i++ {
		if g.Snap(i, false) != i {
			t.Fatalf("newline boundary %d snapped away", i)
		}
	}
	if r := g.Caret(textedit.Position{Offset: 2}); r.Y != 20 {
		t.Fatal("middle blank line has no caret", r)
	}
	if p, ok := g.Visual(textedit.Position{Offset: 1}, true); !ok || p.Offset != 2 {
		t.Fatal("Right skipped blank line", p, ok)
	}
}

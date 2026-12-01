package ui_test

import (
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/richtext"
	richui "github.com/golang-gui/goui-richtext/ui"
)

// 类型别名保留方法、函数参数兼容性和所有权，不创建第二套编辑对象。
func TestDeclarativeTypesPreserveImperativeIdentity(t *testing.T) {
	for _, pair := range [][2]any{
		{(*richui.EditorWidget)(nil), (*richtext.Editor)(nil)},
		{(*richui.State)(nil), (*richtext.State)(nil)},
		{(*richui.ImageLoader)(nil), (*richtext.ImageLoader)(nil)},
		{(*richui.ScalableImage)(nil), (*richtext.ScalableImage)(nil)},
		{(*richui.Document)(nil), (*document.Document)(nil)},
		{(*richui.Node)(nil), (*document.Node)(nil)},
		{(*richui.Kind)(nil), (*document.Kind)(nil)},
		{(*richui.Position)(nil), (*document.Position)(nil)},
		{(*richui.Selection)(nil), (*document.Selection)(nil)},
		{(*richui.Link)(nil), (*document.Link)(nil)},
		{(*richui.Span)(nil), (*document.Span)(nil)},
		{(*richui.Attr)(nil), (*document.Attr)(nil)},
		{(*richui.MarkState)(nil), (*document.MarkState)(nil)},
		{(*richui.DocumentState)(nil), (*document.State)(nil)},
		{(*richui.Inline)(nil), (*document.Inline)(nil)},
		{(*richui.InlineKind)(nil), (*document.InlineKind)(nil)},
		{(*richui.TaskState)(nil), (*document.TaskState)(nil)},
		{(*richui.Alignment)(nil), (*document.Alignment)(nil)},
	} {
		if reflect.TypeOf(pair[0]) != reflect.TypeOf(pair[1]) {
			t.Fatalf("声明式类型 %T 与命令式类型 %T 的身份不同", pair[0], pair[1])
		}
	}

	// 原有命令式参数和回调不需要用户增加转换。
	v := richui.Editor()
	var setDocument func(*document.Document) *richui.EditorView = v.Document
	var onMounted func(func(*richtext.Editor)) *richui.EditorView = v.OnMounted
	var onSelection func(func(document.Selection)) *richui.EditorView = v.OnSelection
	var onOpenLink func(func(document.Link)) *richui.EditorView = v.OnOpenLink
	var onEditImage func(func(richtext.ImageTarget)) *richui.EditorView = v.OnEditImage
	_ = onEditImage
	var onReloadImage func(func(richtext.ImageTarget)) *richui.EditorView = v.OnReloadImage
	_ = onReloadImage
	var onEditLink func(func(document.Link)) *richui.EditorView = v.OnEditLink
	if setDocument(nil) != v || onMounted(nil) != v || onSelection(nil) != v || onOpenLink(nil) != v || onEditLink(nil) != v {
		t.Fatal("原有命令式参数或回调破坏了链式声明")
	}
}

func TestNewDocumentCopiesInputsAndValidates(t *testing.T) {
	nodes := []richui.Node{{Kind: richui.Paragraph, Text: "Hello", Spans: []richui.Span{{Start: 0, End: 5, Bold: true}}}}
	doc, err := richui.NewDocument(nodes...)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Validate(); err != nil || len(doc.Children) != 1 || doc.Children[0].ID == 0 {
		t.Fatal("构造没有分配有效节点身份", err)
	}
	nodes[0].Text = "changed"
	nodes[0].Spans[0].Bold = false
	if doc.Children[0].Text != "Hello" || !doc.Children[0].Spans[0].Attr(richui.AttrBold) {
		t.Fatal("文档没有按原有构造器契约隔离输入")
	}
	copy := doc.Clone()
	copy.Children[0].Text = "copy"
	if doc.Children[0].Text != "Hello" {
		t.Fatal("类型别名丢失了原有 Clone 方法的隔离语义")
	}
	if _, err := richui.NewDocument(richui.Node{Kind: richui.Heading, Level: 7, Text: "invalid"}); err == nil {
		t.Fatal("声明式构造器没有传回结构验证错误")
	}
	empty, err := richui.NewDocument()
	if err != nil || len(empty.Children) != 1 || empty.Children[0].Kind != richui.Paragraph {
		t.Fatal("空文档没有保留原有默认段落", err)
	}
}

func TestDeclarativeStyleNamesMatchControl(t *testing.T) {
	for _, pair := range [][2]string{
		{richui.StyleQuote, "markdoc-quote"},
		{richui.StyleCodeBlock, "markdoc-code"},
		{richui.StyleRule, "markdoc-rule"},
		{richui.StyleLink, "markdoc-link"},
		{richui.StyleInlineCode, "markdoc-inline-code"},
		{richui.StyleImageSelection, "markdoc-image-selection"},
		{richui.StyleTable, "markdoc-table"},
		{richui.StyleHeading, "markdoc-heading"},
		{richui.StyleTask, "markdoc-task"},
	} {
		if pair[0] != pair[1] {
			t.Errorf("声明式样式名 %q 与控件契约 %q 不一致", pair[0], pair[1])
		}
	}
}

package ui

import (
	"image"
	"testing"

	"github.com/golang-gui/goui/core/geometry"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/richtext"
	base "github.com/golang-gui/goui/ui"
)

type editorContext struct {
	base.BuildContext
	state any
	after []func()
}

func (c *editorContext) State() any            { return c.state }
func (c *editorContext) SetState(v any)        { c.state = v }
func (c *editorContext) AfterUpdate(fn func()) { c.after = append(c.after, fn) }

func TestImageReloadBindingUsesLatestHandlerAndDisconnects(t *testing.T) {
	doc, err := document.New(document.Node{Text: document.ObjectText, Inlines: []document.Inline{{Source: "image.png"}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &editorContext{}
	oldCalls, newCalls := 0, 0
	v := Editor().Document(&doc).OnReloadImage(func(ImageTarget) { oldCalls++ })
	w := v.Mount(ctx).(*richtext.Editor)
	v.Update(ctx, w)
	w.SetImageLoader(func(string) (image.Image, error) { return nil, nil })
	target, ok := w.ImageAt(w.Selection().Caret)
	if !ok {
		t.Fatal("image target missing")
	}
	if err := w.ReloadImage(target); err != nil {
		t.Fatal(err)
	}
	next := Editor().Document(&doc).OnReloadImage(func(got ImageTarget) {
		if got != target {
			t.Fatal("reload target changed")
		}
		newCalls++
	})
	next.Update(ctx, w)
	if err := w.ReloadImage(target); err != nil {
		t.Fatal(err)
	}
	next.Unmount(ctx, w)
	_ = w.ReloadImage(target)
	if oldCalls != 1 || newCalls != 1 {
		t.Fatal("reload kept a stale handler or notified after unmount", oldCalls, newCalls)
	}
}

func TestSearchDeclarationUpdatesAndDisconnects(t *testing.T) {
	doc, err := document.New(document.Node{Text: "one two one"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &editorContext{}
	oldCalls, newCalls := 0, 0
	v := Editor().Document(&doc).SearchQuery(SearchQuery{Text: "one"}).OnSearchChanged(func() { oldCalls++ })
	w := v.Mount(ctx).(*richtext.Editor)
	v.Update(ctx, w)
	if w.SearchState().Count != 2 || oldCalls == 0 {
		t.Fatal("查找声明未传递", w.SearchState(), oldCalls)
	}
	oldCallsBefore := oldCalls
	next := Editor().Document(&doc).SearchQuery(SearchQuery{Text: "two"}).OnSearchChanged(func() { newCalls++ })
	next.Update(ctx, w)
	if w.SearchState().Count != 1 || newCalls == 0 || oldCalls != oldCallsBefore {
		t.Fatal("查询更新保留旧回调")
	}
	omitted := Editor().Document(&doc).OnSearchChanged(func() { newCalls++ })
	omitted.Update(ctx, w)
	if w.SearchState().Query.Text != "two" {
		t.Fatal("省略声明清除了命令式查询")
	}
	calls := newCalls
	omitted.Unmount(ctx, w)
	if err := w.SetSearchQuery(SearchQuery{}); err != nil {
		t.Fatal(err)
	}
	if newCalls != calls {
		t.Fatal("卸载后仍连接查找信号")
	}
}

// 控件声明只参与 Mount/Update/Unmount，不再伪装成返回自身的组合声明。
func TestEditorViewUsesWidgetContractWithoutBuild(t *testing.T) {
	v := Editor()
	if _, ok := any(v).(base.WidgetView); !ok {
		t.Fatal("编辑器没有实现 WidgetView")
	}
	if _, ok := any(v).(base.ComposeView); ok {
		t.Fatal("编辑器错误地实现了 ComposeView")
	}
	if _, ok := any(v).(interface{ Build() base.View }); ok {
		t.Fatal("编辑器仍保留旧版 return-self Build 方法")
	}
}

func TestStateBindingReplacesCallbacksAndDisconnectsOnUnmount(t *testing.T) {
	ctx := &editorContext{}
	oldCalls, newCalls := 0, 0
	v := Editor().OnStateChanged(func() { oldCalls++ })
	w := v.Mount(ctx).(*richtext.Editor)
	v.Update(ctx, w)
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	next := Editor().OnStateChanged(func() { newCalls++ })
	next.Update(ctx, w)
	if err := w.Toggle(document.AttrItalic); err != nil {
		t.Fatal(err)
	}
	if oldCalls != 1 || newCalls != 1 {
		t.Fatal("declarative update retained a stale handler", oldCalls, newCalls)
	}
	next.Unmount(ctx, w)
	if err := w.Toggle(document.AttrStrike); err != nil {
		t.Fatal(err)
	}
	for _, fn := range ctx.after {
		fn()
	}
	if oldCalls != 1 || newCalls != 1 {
		t.Fatal("binding retained a callback after unmount")
	}
}

func TestPaddingDeclarationRestoresDefaultWhenOmitted(t *testing.T) {
	ctx := &editorContext{}
	v := Editor().Padding(0)
	w := v.Mount(ctx).(*richtext.Editor)
	v.Update(ctx, w)
	if w.Padding() != (geometry.Insets{}) {
		t.Fatal(w.Padding())
	}
	Editor().Padding(16).Update(ctx, w)
	if w.Padding() != geometry.UniformInsets(16) {
		t.Fatal(w.Padding())
	}
	padding := geometry.Insets{Left: 5, Top: 7, Right: 11, Bottom: 13}
	Editor().Paddings(padding).Update(ctx, w)
	if w.Padding() != padding {
		t.Fatal("四边内边距没有传递到命令式控件", w.Padding())
	}
	Editor().Update(ctx, w)
	if w.Padding() != geometry.UniformInsets(8) {
		t.Fatal("omitted padding lost control default", w.Padding())
	}
	v.Unmount(ctx, w)
}

// 挂载通知延迟到协调结束，只读取最新声明；卸载后待执行通知必须失效。
func TestMountedCallbackUsesLatestViewAndCancelsOnUnmount(t *testing.T) {
	for _, unmount := range []bool{false, true} {
		ctx := &editorContext{}
		oldCalls, newCalls := 0, 0
		v := Editor().OnMounted(func(*EditorWidget) { oldCalls++ })
		w := v.Mount(ctx)
		v.Update(ctx, w)
		next := Editor().OnMounted(func(got *EditorWidget) {
			if got != w {
				t.Fatal("通知返回了不同的命令式控件")
			}
			newCalls++
		})
		next.Update(ctx, w)
		if unmount {
			next.Unmount(ctx, w)
		}
		for _, fn := range ctx.after {
			fn()
		}
		want := 1
		if unmount {
			want = 0
		} else {
			next.Unmount(ctx, w)
		}
		if oldCalls != 0 || newCalls != want {
			t.Fatal("挂载通知使用旧回调或在卸载后执行", oldCalls, newCalls)
		}
	}
}

func TestContentMaxWidthDeclarationRestoresDefaultWhenOmitted(t *testing.T) {
	ctx := &editorContext{}
	v := Editor().ContentMaxWidth(880)
	w := v.Mount(ctx).(*richtext.Editor)
	defer v.Unmount(ctx, w)
	v.Update(ctx, w)
	if w.ContentMaxWidth() != 880 {
		t.Fatal("正文列宽未传递")
	}
	Editor().ContentMaxWidth(640).Update(ctx, w)
	if w.ContentMaxWidth() != 640 {
		t.Fatal("正文列宽未更新")
	}
	Editor().Update(ctx, w)
	if w.ContentMaxWidth() != 0 {
		t.Fatal("省略正文列宽未恢复不限宽")
	}
}

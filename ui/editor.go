// Package ui provides declarative bindings for the rich-text editor.
package ui

import (
	"github.com/golang-gui/goui-richtext/richtext"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	base "github.com/golang-gui/goui/ui"
)

type EditorView struct {
	base.ViewBase[EditorView]
	document            *Document
	readOnly            bool
	search              *SearchQuery
	onSearchChanged     func()
	padding             *geometry.Insets
	contentMaxWidth     float32
	inheritedBackground bool
	codeHeaders         richtext.CodeBlockHeaderDelegate
	codeOverlays        richtext.CodeBlockOverlayDelegate
	onMounted           func(*EditorWidget)
	onChange            func()
	onStateChanged      func()
	onSelection         func(Selection)
	onError             func(error)
	onOpenLink          func(Link)
	onEditLink          func(Link)
	onEditImage         func(ImageTarget)
	onReloadImage       func(ImageTarget)
}

func Editor() *EditorView { v := &EditorView{}; v.Self = v; return v }

// Document is an explicit reload declaration. Reusing its pointer preserves
// locally owned edits; nil leaves the current document alone.
func (v *EditorView) Document(d *Document) *EditorView { v.document = d; return v }
func (v *EditorView) ReadOnly(b bool) *EditorView      { v.readOnly = b; return v }

// SearchQuery declares a query. Omission leaves an imperative query alone;
// pass the zero value to clear search results.
func (v *EditorView) SearchQuery(q SearchQuery) *EditorView { v.search = &q; return v }
func (v *EditorView) OnSearchChanged(fn func()) *EditorView { v.onSearchChanged = fn; return v }

// ContentMaxWidth limits the centered content column, including padding, in DIP.
// Zero or omission restores the full viewport width.
func (v *EditorView) ContentMaxWidth(value float32) *EditorView {
	v.contentMaxWidth = value
	return v
}

// InheritedBackground lets the host supply the editor's opaque background.
func (v *EditorView) InheritedBackground(value bool) *EditorView {
	v.inheritedBackground = value
	return v
}

// Padding sets equal content insets on every edge.
func (v *EditorView) Padding(value float32) *EditorView {
	return v.Paddings(geometry.UniformInsets(value))
}

// Paddings sets the content inset on each edge. Omission restores the control default.
func (v *EditorView) Paddings(value geometry.Insets) *EditorView   { v.padding = &value; return v }
func (v *EditorView) OnMounted(fn func(*EditorWidget)) *EditorView { v.onMounted = fn; return v }
func (v *EditorView) OnChange(fn func()) *EditorView               { v.onChange = fn; return v }
func (v *EditorView) OnStateChanged(fn func()) *EditorView         { v.onStateChanged = fn; return v }
func (v *EditorView) OnSelection(fn func(Selection)) *EditorView {
	v.onSelection = fn
	return v
}
func (v *EditorView) OnError(fn func(error)) *EditorView             { v.onError = fn; return v }
func (v *EditorView) OnOpenLink(fn func(Link)) *EditorView           { v.onOpenLink = fn; return v }
func (v *EditorView) OnEditLink(fn func(Link)) *EditorView           { v.onEditLink = fn; return v }
func (v *EditorView) OnEditImage(fn func(ImageTarget)) *EditorView   { v.onEditImage = fn; return v }
func (v *EditorView) OnReloadImage(fn func(ImageTarget)) *EditorView { v.onReloadImage = fn; return v }

// CodeBlockHeaders installs optional controls in code-block header space.
func (v *EditorView) CodeBlockHeaders(delegate richtext.CodeBlockHeaderDelegate) *EditorView {
	v.codeHeaders = delegate
	v.codeOverlays = nil
	return v
}

// CodeBlockOverlays installs a control at the current code block's bottom-right
// edge without reserving document space. Only the document caret's block displays
// its overlay. Headers and overlays are alternatives.
func (v *EditorView) CodeBlockOverlays(delegate richtext.CodeBlockOverlayDelegate) *EditorView {
	v.codeOverlays, v.codeHeaders = delegate, nil
	return v
}

type state struct {
	view     *EditorView
	declared *Document
	handles  signal.Handles
	alive    bool
	padding  geometry.Insets
}

func (v *EditorView) Mount(ctx base.BuildContext) gui.Widget {
	w := richtext.New()
	s := &state{view: v, alive: true, padding: w.Padding()}
	ctx.SetState(s)
	s.handles = signal.Handles{
		w.ConnectSearchChanged(func() {
			if s.view.onSearchChanged != nil {
				s.view.onSearchChanged()
			}
		}),
		w.ConnectOpenLink(func(link Link) {
			if s.view.onOpenLink != nil {
				s.view.onOpenLink(link)
			}
		}),
		w.ConnectEditImage(func(target ImageTarget) {
			if s.view.onEditImage != nil {
				s.view.onEditImage(target)
			}
		}),
		w.ConnectReloadImage(func(target ImageTarget) {
			if s.view.onReloadImage != nil {
				s.view.onReloadImage(target)
			}
		}),
		w.ConnectEditLink(func(link Link) {
			if s.view.onEditLink != nil {
				s.view.onEditLink(link)
			}
		}),
		w.ConnectStateChanged(func() {
			if s.view.onStateChanged != nil {
				s.view.onStateChanged()
			}
		}),
		w.ConnectChange(func() {
			if s.view.onChange != nil {
				s.view.onChange()
			}
		}),
		w.ConnectSelection(func(sel Selection) {
			if s.view.onSelection != nil {
				s.view.onSelection(sel)
			}
		}),
		w.ConnectError(func(err error) {
			if s.view.onError != nil {
				s.view.onError(err)
			}
		}),
	}
	ctx.AfterUpdate(func() {
		if s.alive && s.view.onMounted != nil {
			s.view.onMounted(w)
		}
	})
	return w
}
func (v *EditorView) Update(ctx base.BuildContext, widget gui.Widget) {
	w := widget.(*EditorWidget)
	s := ctx.State().(*state)
	s.view = v
	w.SetReadOnly(v.readOnly)
	w.SetContentMaxWidth(v.contentMaxWidth)
	w.SetInheritedBackground(v.inheritedBackground)
	if v.codeOverlays != nil {
		w.SetCodeBlockOverlayDelegate(v.codeOverlays)
	} else {
		w.SetCodeBlockHeaderDelegate(v.codeHeaders)
	}
	if v.padding != nil {
		w.SetPadding(*v.padding)
	} else {
		w.SetPadding(s.padding)
	}
	if v.document != nil && v.document != s.declared {
		s.handles.Block()
		err := w.SetDocument(*v.document)
		s.handles.Unblock()
		s.declared = v.document
		if err != nil {
			ctx.AfterUpdate(func() {
				if s.alive && s.view.onError != nil {
					s.view.onError(err)
				}
			})
		}
	}
	if v.search != nil {
		if err := w.SetSearchQuery(*v.search); err != nil {
			ctx.AfterUpdate(func() {
				if s.alive && s.view.onError != nil {
					s.view.onError(err)
				}
			})
		}
	}
}
func (v *EditorView) Unmount(ctx base.BuildContext, _ gui.Widget) {
	s := ctx.State().(*state)
	s.alive = false
	s.handles.Disconnect()
	s.view = nil
	s.declared = nil
}

var _ base.WidgetView = (*EditorView)(nil)

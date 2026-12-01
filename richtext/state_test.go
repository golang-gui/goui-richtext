package richtext

import (
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/style"
)

// GOUI 样式状态与编辑格式状态各自可查询，样式标记不得变成文档格式。
func TestWidgetStyleAndEditingStateAreIndependent(t *testing.T) {
	w := New()
	w.SetState(style.Selected, true)
	if w.State()&style.Selected == 0 || w.EditingState().Bold != document.MarkOff {
		t.Fatal("样式状态与编辑状态混淆", w.State(), w.EditingState())
	}
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	if w.EditingState().Bold != document.MarkOn || w.State()&style.Selected == 0 {
		t.Fatal("编辑格式覆盖了控件样式", w.State(), w.EditingState())
	}
	w.SetEnabled(false)
	if w.State()&style.Disabled == 0 || w.EditingState().CanEdit {
		t.Fatal("禁用没有同步到两种状态", w.State(), w.EditingState())
	}
}

func TestPendingFormattingNotifiesStateWithoutChangingDocument(t *testing.T) {
	w := New()
	changes, selections, states := 0, 0, 0
	w.ConnectChange(func() { changes++ })
	w.ConnectSelection(func(document.Selection) { selections++ })
	w.ConnectStateChanged(func() { states++ })
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	if changes != 0 || selections != 0 || states != 1 || w.Revision() != 0 || w.EditingState().Bold != document.MarkOn || w.EditingState().CanUndo {
		t.Fatal("pending marks were silent or published a document edit", changes, selections, states, w.EditingState())
	}
	w.notifyStateChanged()
	if states != 1 {
		t.Fatal("unchanged state emitted duplicate notifications")
	}
	w.SetReadOnly(true)
	if states != 2 || w.EditingState().CanFormat || w.EditingState().Bold != document.MarkOn {
		t.Fatal("readonly lost formatting or did not disable commands")
	}
	w.SetReadOnly(true)
	w.SetReadOnly(false)
	w.SetEnabled(false)
	if states != 4 || w.EditingState().CanEdit {
		t.Fatal("readonly/enable transition did not notify exactly once", states)
	}
	w.SetEnabled(true)
	if states != 5 || !w.EditingState().CanFormat {
		t.Fatal("reenable did not restore command availability")
	}
}

func TestPointerSelectionAndHistoryPublishDerivedState(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.Paragraph, Text: "abcd", Spans: []document.Span{{Start: 0, End: 2, Bold: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	states := 0
	w.ConnectStateChanged(func() { states++ })
	// This is the same internal selection path used by pointer and navigation
	// events; native event routing is covered by tests/window/editor.
	w.setSelection(textedit.Selection{Anchor: 0, Caret: 4}, false, false)
	if states != 1 || w.EditingState().Bold != document.MarkMixed {
		t.Fatal("selection did not update mixed state")
	}
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	if states != 2 || w.EditingState().Bold != document.MarkOn || !w.EditingState().CanUndo {
		t.Fatal("format transaction did not publish history and formatting")
	}
	if !w.Undo() || states != 3 || w.EditingState().Bold != document.MarkMixed || !w.EditingState().CanRedo {
		t.Fatal("undo did not refresh command state")
	}
	if !w.Redo() || states != 4 || w.EditingState().Bold != document.MarkOn {
		t.Fatal("redo did not refresh command state")
	}
}

func TestStateCallbackCanReloadEditor(t *testing.T) {
	w := New()
	replacement, err := document.New(document.Node{Kind: document.CodeBlock, Text: "replacement"})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	w.ConnectStateChanged(func() {
		count++
		if count == 1 {
			if err := w.SetDocument(replacement); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err := w.Toggle(document.AttrBold); err != nil {
		t.Fatal(err)
	}
	if count != 2 || w.Text() != "replacement" || w.EditingState().CanFormat {
		t.Fatal("outer operation published stale state after callback reload", count)
	}
	w.notifyStateChanged()
	if count != 2 {
		t.Fatal("reentrant notification did not update its baseline")
	}
}

func TestUnavailableKeyboardFormattingDoesNotReportErrors(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.CodeBlock, Text: "code"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	w.ConnectError(func(err error) { t.Fatalf("unavailable shortcut reported: %v", err) })
	if !w.editingKey(events.KeyEvent{Key: events.KeyB, Modifiers: primaryModifier}) || w.EditingState().Bold != document.MarkOff {
		t.Fatal("code-block shortcut was not consumed without changing marks")
	}
	// Do not exercise navigation/Tab/undo on an unmounted widget; they intentionally
	// require a real event root, covered by native window verification.
}

func TestStructuralCapabilitiesFollowSelectionAndAvailability(t *testing.T) {
	w := New()
	d, err := document.New(document.Node{Text: document.ObjectText, Inlines: []document.Inline{{Kind: document.ImageInline, Source: "/keep"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(d); err != nil {
		t.Fatal(err)
	}
	s := w.EditingState()
	if s.CanSetCodeBlock || !s.CanSetTextBlock || !s.CanInsertRule || !s.CanInsertInline || !s.CanLink {
		t.Fatal("image command capabilities", s)
	}
	w.SetReadOnly(true)
	s = w.EditingState()
	if s.CanInsertRule || s.CanSetTextBlock || s.CanSetCodeBlock || s.CanInsertInline || s.CanLink {
		t.Fatal("read-only structure commands enabled", s)
	}
	w.SetReadOnly(false)
	w.SetEnabled(false)
	s = w.EditingState()
	if s.CanInsertRule || s.CanSetTextBlock || s.CanSetCodeBlock || s.CanInsertInline || s.CanLink {
		t.Fatal("disabled structure commands enabled", s)
	}
}

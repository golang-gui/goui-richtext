package richtext

import (
	"errors"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui"
)

type deferredClipboard struct {
	gui.Clipboard // The fixture implements the plain-text operations under test.

	pending       func(string, error)
	write         func()
	text          string
	err           error
	immediate     bool
	reads, writes int
}

func (c *deferredClipboard) SetText(text string) error {
	c.writes++
	if c.err != nil {
		return c.err
	}
	c.text = text
	if c.write != nil {
		c.write()
	}
	return nil
}
func (c *deferredClipboard) RequestText(fn func(string, error)) {
	c.reads++
	if c.immediate {
		fn(c.text, c.err)
	} else {
		c.pending = fn
	}
}

type clipboardApplication struct {
	gui.Application
	clip *deferredClipboard
}

func (a clipboardApplication) Clipboard() gui.Clipboard { return a.clip }

func TestPasteDiscardsResultsAfterSameTextReloadAndReadonlyChange(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.Paragraph, Text: "unchanged"})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	clip := &deferredClipboard{}
	previous := gui.App
	gui.App = clipboardApplication{clip: clip}
	t.Cleanup(func() { gui.App = previous })
	reports := 0
	w.ConnectError(func(error) { reports++ })
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	clip.pending("", errors.New("old request"))
	if reports != 0 {
		t.Fatal("stale clipboard error leaked into new document")
	}
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	w.SetReadOnly(true)
	w.SetReadOnly(false)
	clip.pending("", errors.New("readonly request"))
	if reports != 0 {
		t.Fatal("read-only transition retained pending paste")
	}
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	clip.pending("", errors.New("current request"))
	if reports != 1 {
		t.Fatal("current clipboard error was not reported")
	}
}

func clipboardFixture(t *testing.T) (*Editor, *deferredClipboard) {
	t.Helper()
	w := New()
	doc, err := document.New(document.Node{Kind: document.Paragraph, Text: "abc", Spans: []document.Span{{Start: 0, End: 2, Bold: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	id := w.Document().Project().Leaves[0].Node.ID
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: id, Offset: 2}, Caret: document.Position{Node: id}}); err != nil {
		t.Fatal(err)
	}
	c := &deferredClipboard{}
	previous := gui.App
	gui.App = clipboardApplication{clip: c}
	t.Cleanup(func() { gui.App = previous })
	return w, c
}

func TestEmptyPastePreservesRichDocumentSelectionAndHistory(t *testing.T) {
	w, c := clipboardFixture(t)
	before, sel, rev := w.Document(), w.Selection(), w.Revision()
	changes, reports := 0, 0
	w.ConnectChange(func() { changes++ })
	w.ConnectError(func(error) { reports++ })
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	c.pending("", nil)
	if !reflect.DeepEqual(w.Document(), before) || w.Selection() != sel || w.Revision() != rev || w.model.CanUndo() || changes != 0 || reports != 0 || w.pendingPaste != nil {
		t.Fatal("empty paste modified document, selection, history or notifications")
	}
	c.immediate, c.text = true, "中文"
	if err := w.Paste(); err != nil || w.Text() != "中文c" || w.pendingPaste != nil {
		t.Fatal("inline completion", err, w.Text())
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), before) || w.Selection() != sel {
		t.Fatal("paste undo lost rich content or reverse selection")
	}
}

func TestCutChecksFailureReentryAndReadonlyBeforeWriting(t *testing.T) {
	w, c := clipboardFixture(t)
	before, sel := w.Document(), w.Selection()
	c.err = errors.New("write failure")
	if err := w.Cut(); !errors.Is(err, c.err) || !reflect.DeepEqual(w.Document(), before) || w.model.CanUndo() {
		t.Fatal("failed cut deleted content", err)
	}
	c.err = nil
	c.write = func() {
		_ = w.SetSelection(document.Selection{Anchor: sel.Caret, Caret: sel.Caret})
		_ = w.SetSelection(sel)
	}
	if err := w.Cut(); err != nil || w.Text() != "abc" || w.model.CanUndo() {
		t.Fatal("selection round trip permitted stale cut", err)
	}
	c.write = func() { _ = w.SetDocument(before) }
	if err := w.Cut(); err != nil || w.Text() != "abc" {
		t.Fatal("reload permitted stale cut")
	}
	_ = w.SetSelection(sel)
	c.write = func() { w.SetReadOnly(true); w.SetReadOnly(false) }
	if err := w.Cut(); err != nil || w.Text() != "abc" {
		t.Fatal("readonly round trip permitted stale cut")
	}
	c.write = func() { w.SetEnabled(false); w.SetEnabled(true) }
	if err := w.Cut(); err != nil || w.Text() != "abc" {
		t.Fatal("enable round trip permitted stale cut")
	}
	c.write = nil
	w.SetReadOnly(true)
	writes := c.writes
	if w.Cut() == nil || c.writes != writes {
		t.Fatal("readonly cut wrote clipboard")
	}
	if err := w.Copy(); err != nil || c.text != "ab" {
		t.Fatal("readonly copy", err, c.text)
	}
	w.SetReadOnly(false)
	if err := w.Cut(); err != nil || w.Text() != "c" || c.text != "ab" {
		t.Fatal("cut", err, w.Text())
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), before) || w.Selection() != sel {
		t.Fatal("cut undo lost structure/selection")
	}
}

func TestPasteCancellationReleasesOwnersAndLatestRequestWins(t *testing.T) {
	w, c := clipboardFixture(t)
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	old, reply := w.pendingPaste, c.pending
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	if old.editor != nil || old.state.model != nil {
		t.Fatal("superseded request retained owner")
	}
	reply("old", nil)
	c.pending("new", nil)
	if w.Text() != "newc" {
		t.Fatal("latest paste did not win", w.Text())
	}
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	pending := w.pendingPaste
	w.handleUnmount()
	if pending.editor != nil || pending.state.model != nil || w.pendingPaste != nil {
		t.Fatal("unmount retained pending owners")
	}
	c.pending("late", errors.New("late error"))
	if w.Text() != "newc" {
		t.Fatal("late paste modified unmounted editor")
	}
}

func TestCutAndPasteAcrossNeutralHTMLBoundary(t *testing.T) {
	w, c := clipboardFixture(t)
	d, err := document.New(document.Node{Text: "before today after", Spans: []document.Span{{Start: 7, End: 12, RawHTMLOpen: `<time datetime="2026">`, RawHTMLClose: `</time>`}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetDocument(d); err != nil {
		t.Fatal(err)
	}
	id := w.Document().Children[0].ID
	selection := document.Selection{Anchor: document.Position{Node: id, Offset: 5}, Caret: document.Position{Node: id, Offset: 10}}
	if err := w.SetSelection(selection); err != nil {
		t.Fatal(err)
	}
	before := w.Document()
	w.ConnectError(func(err error) { t.Fatalf("ordinary clipboard edit reported an error: %v", err) })
	if err := w.Cut(); err != nil || w.Text() != "beforay after" || c.text != "e tod" {
		t.Fatal("cross-wrapper cut failed", err, w.Text(), c.text)
	}
	cut := w.Document()
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	c.pending(c.text, nil)
	if w.Text() != "before today after" || len(w.Document().Children[0].Spans) != 1 {
		t.Fatal("paste lost surviving wrapper", w.Document())
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), cut) || !w.Undo() || !reflect.DeepEqual(w.Document(), before) || w.Selection() != selection {
		t.Fatal("clipboard undo did not restore exact document/selection")
	}
}

func TestClipboardPasteCreatesParagraphsAtomically(t *testing.T) {
	w, c := clipboardFixture(t)
	before, sel := w.Document(), w.Selection()
	c.immediate, c.text = true, "one\n\ntwo"
	if err := w.Paste(); err != nil {
		t.Fatal(err)
	}
	after := w.Document()
	leaves := after.Project().Leaves
	if len(leaves) != 2 || leaves[0].Node.Text != "one" || leaves[1].Node.Text != "twoc" {
		t.Fatal("paste flattened paragraphs", after)
	}
	if !w.Undo() || w.model.CanUndo() || !reflect.DeepEqual(w.Document(), before) || w.Selection() != sel || !w.Redo() || !reflect.DeepEqual(w.Document(), after) {
		t.Fatal("paste history")
	}
	p := w.Document().Project()
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: p.Leaves[0].Node.ID}, Caret: document.Position{Node: p.Leaves[1].Node.ID, Offset: 4}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Copy(); err != nil || c.text != "one\n\ntwoc" {
		t.Fatal("copy lost paragraph boundaries", c.text, err)
	}
}

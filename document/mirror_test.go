package document

import "testing"

type hostHistory struct {
	undo, redo int
	u, r       func() bool
}

func (h *hostHistory) CanUndo() bool { return h.undo > 0 }
func (h *hostHistory) CanRedo() bool { return h.redo > 0 }
func (h *hostHistory) Undo() bool {
	if !h.CanUndo() {
		return false
	}
	h.undo--
	h.redo++
	return h.u()
}
func (h *hostHistory) Redo() bool {
	if !h.CanRedo() {
		return false
	}
	h.undo++
	h.redo--
	return h.r()
}
func TestHostHistoryAndMirrorSelection(t *testing.T) {
	original, _ := New(Node{Kind: Paragraph, Text: "abc中"})
	e, _ := NewEditor(original)
	_ = e.SetSelection(Selection{Position{original.Children[0].ID, 3}, Position{original.Children[0].ID, 6}})
	host := &hostHistory{undo: 1}
	e.SetHistory(host)
	next := original.Clone()
	next.Children[0].Text = "中文"
	host.u = func() bool { return e.ApplyDocument(next) == nil }
	host.r = func() bool { return e.ApplyDocument(original) == nil }
	if !e.Undo() || e.CanUndo() || !e.CanRedo() {
		t.Fatal("external history was not used")
	}
	if e.Selection().Anchor.Offset != 3 || e.Selection().Caret.Offset != 6 {
		t.Fatal("surviving node lost UTF-8 selection")
	}
	if !e.Redo() || e.Document().Children[0].Text != "abc中" {
		t.Fatal("external redo failed")
	}
	revision := e.Revision()
	if e.ApplyDocument(Document{Children: []Node{{ID: 1, Kind: Heading, Level: 9}}}) == nil || e.Revision() != revision {
		t.Fatal("invalid mirror published")
	}
}

func TestHostNormalizationPreservesTypingPolicy(t *testing.T) {
	d, _ := New(Node{Text: "body"})
	e, _ := NewEditor(d)
	if e.NormalizeEdit(d) != ErrUnavailable {
		t.Fatal("normalization without a host can discard local history")
	}
	e.SetHistory(&hostHistory{})
	_ = e.InsertText("x", true)
	next := e.Document()
	next.Children[0].Text += "\n"
	if err := e.NormalizeEdit(next); err != nil || !e.TypingGroup() || !e.HistoryBoundary() {
		t.Fatal("normalization broke the current edit group", err)
	}
	_ = e.InsertText("y", true)
	if e.HistoryBoundary() {
		t.Fatal("typing after normalization started a new group")
	}
}

func TestLeafEditDescribesOnlyCurrentConfinedReplacement(t *testing.T) {
	d, _ := New(Node{Text: "first"}, Node{Text: "second", Spans: []Span{{Start: 0, End: 6, Bold: true}}})
	e, _ := NewEditor(d)
	pos := Position{Node: d.Children[1].ID, Offset: 3}
	_ = e.SetSelection(Selection{Anchor: pos, Caret: pos})
	if err := e.InsertText("X", true); err != nil {
		t.Fatal(err)
	}
	change, ok := e.LastLeafEdit()
	if !ok || change.Revision != e.Revision() || change.Root != 1 || change.Before.Text != "second" || change.After.Text != "secXond" {
		t.Fatal("incorrect leaf change", change, ok)
	}
	change.After.Spans[0].End = 0
	if current, _ := e.LastLeafEdit(); current.After.Spans[0].End == 0 {
		t.Fatal("returned leaf aliases editor state")
	}
	if err := e.Split(); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.LastLeafEdit(); ok {
		t.Fatal("structural edit retained stale leaf change")
	}
}

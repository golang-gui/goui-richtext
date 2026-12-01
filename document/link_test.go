package document

import (
	"errors"
	"reflect"
	"testing"
)

func TestLinkAtJoinsFormattingRunsAndResolvesBoundaries(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "中文abcd!", Spans: []Span{
		{Start: 0, End: 6, Link: "first", LinkTitle: "title", Bold: true},
		{Start: 6, End: 8, Link: "first", LinkTitle: "title", Italic: true},
		{Start: 8, End: 10, Link: "second"},
	}})
	id := e.Projection().Leaves[0].Node.ID
	first := Link{Node: id, Start: 0, End: 8, URL: "first", Title: "title"}
	for _, off := range []int{0, 3, 6, 7} {
		if got, ok := e.LinkAt(Position{id, off}); !ok || got != first {
			t.Fatal("fragmented link query", off, got, ok)
		}
	}
	for _, off := range []int{8, 9, 10} {
		if got, ok := e.LinkAt(Position{id, off}); !ok || got.URL != "second" || got.Start != 8 || got.End != 10 {
			t.Fatal("right boundary preference or left affinity", off, got)
		}
	}
	for _, pos := range []Position{{id, 1}, {id, -1}, {id, 11}, {id + 100, 0}} {
		if _, ok := e.LinkAt(pos); ok {
			t.Fatal("invalid/non-link position matched", pos)
		}
	}
	if e.CanUndo() || e.Revision() != 0 {
		t.Fatal("query changed history")
	}
}

func TestUpdateLinkPreservesSelectionOtherMarksAndAtomicHistory(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "abcde", Spans: []Span{
		{Start: 0, End: 2, Link: "old", LinkTitle: "old title", Bold: true},
		{Start: 2, End: 4, Link: "old", LinkTitle: "old title", Italic: true},
		{Start: 4, End: 5, Link: "next"},
	}})
	selectLeaf(t, e, 0, 3, 1) // A reverse selection inside the link must survive.
	before, selection := e.Document(), e.Selection()
	link, _ := e.LinkAt(selection.Caret)
	must(t, e.UpdateLink(link, "old", "old title"))
	if e.CanUndo() {
		t.Fatal("unchanged link created history")
	}
	must(t, e.UpdateLink(link, "new", "new title"))
	n := e.Document().Children[0]
	updated, _ := e.LinkAt(Position{link.Node, 2})
	if n.Text != "abcde" || e.Selection() != selection || updated != (Link{link.Node, 0, 4, "new", "new title"}) ||
		!HasAttr(n.Spans, 0, 2, AttrBold) || !HasAttr(n.Spans, 2, 4, AttrItalic) {
		t.Fatal("update changed text, marks, range or selection", n, updated)
	}
	if next, _ := e.LinkAt(Position{link.Node, 4}); next.URL != "next" {
		t.Fatal("adjacent link changed")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
		t.Fatal("link edit did not undo as one transaction")
	}
	if !e.Redo() {
		t.Fatal("missing redo")
	}
	must(t, e.UpdateLink(updated, "", ""))
	n = e.Document().Children[0]
	if HasAttr(n.Spans, 0, 4, AttrLink) || !HasAttr(n.Spans, 0, 2, AttrBold) || e.Selection() != selection {
		t.Fatal("remove lost other marks/selection")
	}
	if !e.Undo() {
		t.Fatal("remove history missing")
	}
}

func TestUpdateLinkRejectsStaleTargetsAndInvalidInputAtomically(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "text", Spans: []Span{{Start: 0, End: 4, Link: "old"}}})
	link, _ := e.LinkAt(e.Selection().Caret)
	must(t, e.UpdateLink(link, "new", ""))
	before, rev, sel := e.Document(), e.Revision(), e.Selection()
	for _, target := range []Link{link, {Node: 999, Start: 0, End: 4, URL: "new"}, {Node: link.Node, Start: 1, End: 4, URL: "new"}} {
		if err := e.UpdateLink(target, "bad", ""); !errors.Is(err, ErrUnavailable) {
			t.Fatal("stale target accepted", target, err)
		}
	}
	current, _ := e.LinkAt(sel.Caret)
	for _, value := range []string{"line\nbreak", "\xff"} {
		if e.UpdateLink(current, value, "") == nil || e.UpdateLink(current, "valid", value) == nil {
			t.Fatal("invalid link accepted")
		}
		if e.SetLink(value, "") == nil {
			t.Fatal("invalid pending link accepted")
		}
	}
	if !reflect.DeepEqual(e.Document(), before) || e.Revision() != rev || e.Selection() != sel {
		t.Fatal("failure changed editor")
	}
}

func TestVisibleLinkInsertionAndRenameAreAtomic(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "before after"})
	selectLeaf(t, e, 0, 7, 7)
	before, selection := e.Document(), e.Selection()
	must(t, e.InsertLink("中文", "https://example.test", "提示"))
	if e.Projection().Text != "before 中文after" || e.Selection().Caret.Offset != 13 {
		t.Fatal(e.Projection().Text, e.Selection())
	}
	link, ok := e.LinkAt(e.Selection().Caret)
	if !ok || link.Start != 7 || link.End != 13 || link.Title != "提示" {
		t.Fatal(link)
	}
	if !e.Undo() || e.CanUndo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection {
		t.Fatal("insert must undo atomically")
	}
	if !e.Redo() {
		t.Fatal("redo")
	}
	must(t, e.InsertText("!", false))
	if HasAttr(e.Document().Children[0].Spans, 13, 14, AttrLink) {
		t.Fatal("typing after insert inherited link")
	}
	e.Undo()
	before = e.Document()
	must(t, e.EditLink(link, "renamed", "https://new.test", "new hint"))
	if e.Projection().Text != "before renamedafter" {
		t.Fatal(e.Projection().Text)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("rename must undo atomically")
	}
}

func TestVisibleLinkPreservesRichSelectionAndAdjacentTitles(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "abc", Spans: []Span{{Start: 0, End: 3, Link: "same"}, {Start: 1, End: 2, Bold: true}}})
	selectLeaf(t, e, 0, 1, 2)
	must(t, e.InsertLink("b", "same", "middle only"))
	n := e.Document().Children[0]
	if !HasAttr(n.Spans, 1, 2, AttrBold) {
		t.Fatal("lost rich marks")
	}
	for _, tc := range []struct {
		offset int
		title  string
	}{{0, ""}, {1, "middle only"}, {2, ""}} {
		link, _ := e.LinkAt(Position{n.ID, tc.offset})
		if link.Title != tc.title {
			t.Fatal("title crossed selected boundary", link)
		}
	}
	e = editorFor(t, Node{Kind: Paragraph, Text: "one", Spans: []Span{{Start: 0, End: 3, Bold: true}}}, Node{Kind: Paragraph, Text: "two"})
	p := e.Projection()
	must(t, e.SetSelection(Selection{Position{p.Leaves[0].Node.ID, 0}, Position{p.Leaves[1].Node.ID, 3}}))
	before := e.Document()
	if !errors.Is(e.InsertLink("flatten", "url", ""), ErrUnavailable) || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("multi-block rename accepted")
	}
	must(t, e.InsertLink(p.Text, "url", "hint"))
	if len(e.Document().Children) != 2 || !HasAttr(e.Document().Children[0].Spans, 0, 3, AttrBold) {
		t.Fatal("lost structure")
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("rich selection undo")
	}
}

func TestVisibleLinkMetadataAndInvalidInput(t *testing.T) {
	e := editorFor(t, Node{Kind: Paragraph, Text: "text", Spans: []Span{{Start: 0, End: 4, Bold: true, Link: "old"}}})
	selectLeaf(t, e, 0, 2, 2)
	selection := e.Selection()
	link, _ := e.LinkAt(selection.Caret)
	must(t, e.EditLink(link, "text", "new", "hint"))
	if e.Selection() != selection || !HasAttr(e.Document().Children[0].Spans, 0, 4, AttrBold) {
		t.Fatal("metadata edit changed selection/formatting")
	}
	before, rev := e.Document(), e.Revision()
	if !errors.Is(e.EditLink(link, "stale", "url", ""), ErrUnavailable) {
		t.Fatal("stale link accepted")
	}
	for _, txt := range []string{"", "line\nbreak", ObjectText, "\xff"} {
		if e.InsertLink(txt, "url", "") == nil {
			t.Fatal("invalid text accepted", txt)
		}
	}
	if e.InsertLink("text", "", "") == nil || e.InsertLink("text", "url", "bad\nhint") == nil {
		t.Fatal("invalid metadata accepted")
	}
	if e.Revision() != rev || !reflect.DeepEqual(e.Document(), before) {
		t.Fatal("invalid operation mutated document")
	}
}

package document

import (
	"reflect"
	"testing"
)

func TestUnderlineTypingSelectionAndHistory(t *testing.T) {
	d, _ := New(Node{Text: " ab"})
	e, _ := NewEditor(d)
	if err := e.Toggle(AttrUnderline); err != nil {
		t.Fatal(err)
	}
	if e.State().Underline != MarkOn || e.Revision() != 0 {
		t.Fatal("pending underline dirtied document")
	}
	if err := e.InsertText("u", false); err != nil {
		t.Fatal(err)
	}
	if !HasAttr(e.Document().Children[0].Spans, 0, 1, AttrUnderline) {
		t.Fatal(e.Document())
	}
	before := e.Document()
	p := e.Projection()
	if err := e.SetSelection(Selection{p.Position(0), p.Position(4)}); err != nil {
		t.Fatal(err)
	}
	if e.State().Underline != MarkMixed {
		t.Fatal(e.State())
	}
	if err := e.Toggle(AttrUnderline); err != nil {
		t.Fatal(err)
	}
	if !HasAttr(e.Document().Children[0].Spans, 0, 4, AttrUnderline) {
		t.Fatal("range underline incomplete")
	}
	if !e.Undo() || !reflect.DeepEqual(before, e.Document()) {
		t.Fatal("underline history lost structure")
	}
}
func TestInlineMetadataKindsAreConsistent(t *testing.T) {
	for _, in := range []Inline{{Kind: LinkInline, Text: "label"}, {Kind: RawInline}, {Kind: RawInline, Text: "<x>", AltOmitted: true}, {Kind: ImageInline, Text: "label", AltOmitted: true}} {
		if _, err := New(Node{Text: ObjectText, Inlines: []Inline{in}}); err == nil {
			t.Fatal("inconsistent metadata accepted", in)
		}
	}
}

func retainedHTMLFixture(t *testing.T) *Editor {
	t.Helper()
	d, err := New(Node{Kind: Paragraph, Text: "before today after", Spans: []Span{{Start: 7, End: 12, RawHTMLOpen: `<time datetime='2026'>`, RawHTMLClose: `</time>`}}})
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEditor(d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRetainedHTMLTextEditsAndHistory(t *testing.T) {
	e := retainedHTMLFixture(t)
	id := e.Document().Children[0].ID
	selectRange := func(start, end int) {
		t.Helper()
		must(t, e.SetSelection(Selection{Position{id, start}, Position{id, end}}))
	}
	selectRange(9, 9)
	must(t, e.InsertText("!", false))
	n := e.Document().Children[0]
	if n.Text != "before to!day after" || len(n.Spans) != 1 || n.Spans[0].Start != 7 || n.Spans[0].End != 13 {
		t.Fatal("interior edit lost wrapper", n)
	}
	before := e.Document()
	selectRange(5, 10)
	selected := e.Selection()
	must(t, e.InsertText("x", false))
	after := e.Document()
	n = after.Children[0]
	if n.Text != "beforxday after" || len(n.Spans) != 1 || n.Spans[0].Start != 6 || n.Spans[0].End != 9 || n.Spans[0].RawHTMLOpen != `<time datetime='2026'>` {
		t.Fatal("partial crossing did not retain the surviving wrapper", n)
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selected {
		t.Fatal("partial replacement undo")
	}
	if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
		t.Fatal("partial replacement redo")
	}
	if !e.Undo() {
		t.Fatal("undo")
	}
	selectRange(7, 13)
	must(t, e.InsertText("", false))
	if e.Document().Children[0].Text != "before  after" || len(e.Document().Children[0].Spans) != 0 {
		t.Fatal("whole selected wrapper could not be deleted", e.Document())
	}
}

func TestRetainedHTMLSupportsStructureSplitsAndCodeConversion(t *testing.T) {
	for name, op := range map[string]func(*Editor) error{
		"split": func(e *Editor) error { return e.Split() },
		"rule":  func(e *Editor) error { return e.InsertRule() },
		"table": func(e *Editor) error { return e.InsertTable(2, 2) },
		"code":  func(e *Editor) error { return e.SetBlock(CodeBlock, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			e := retainedHTMLFixture(t)
			id := e.Document().Children[0].ID
			pos := Position{id, 9}
			must(t, e.SetSelection(Selection{pos, pos}))
			before, selection := e.Document(), e.Selection()
			if !e.State().CanInsertTable || !e.State().CanInsertRule || !e.State().CanSetCodeBlock {
				t.Fatal("text wrapper disabled ordinary operations")
			}
			must(t, op(e))
			after := e.Document()
			must(t, after.Validate())
			if name == "code" {
				n := after.Children[0]
				if n.Kind != CodeBlock || n.Text != "before today after" || len(n.Spans) != 0 {
					t.Fatal("code conversion lost visible text", n)
				}
			} else {
				left, right := after.Children[0], after.Children[len(after.Children)-1]
				if left.Text != "before to" || right.Text != "day after" || len(left.Spans) != 1 || len(right.Spans) != 1 || left.Spans[0].Start != 7 || left.Spans[0].End != 9 || right.Spans[0].Start != 0 || right.Spans[0].End != 3 || left.Spans[0].RawHTMLOpen != right.Spans[0].RawHTMLOpen {
					t.Fatal("split lost text or wrapper attributes", after)
				}
			}
			if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() {
				t.Fatal("structure undo")
			}
			if !e.Redo() || !reflect.DeepEqual(e.Document(), after) {
				t.Fatal("structure redo")
			}
		})
	}
}

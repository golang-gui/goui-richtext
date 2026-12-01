package markdown

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

// Ordinary input is always defined. Structure commands are attempted only when
// their advertised capability permits them; an enabled command may never use
// ErrUnavailable as an escape hatch. Cases include interior offsets, not only
// the endpoints exercised by the original synchronization sequence tests.
func TestRichEditingContract(t *testing.T) {
	fixtures := []string{
		"## Title\n- **one**\n- two\n",
		"before <time datetime='2026'>today</time> after\n\nlast\n",
		"<span title='outer'><time datetime='2026'><span title='inner'>**word**</span></time></span> after\n\nlast\n",
		"- [x] one\n  - nested\n- two\n\n> quote\n>\n> tail\n",
		"```go\ncode\n```\n\ntext ![alt](/img) after\n",
		"<script>x</script>\n\ntext ![alt](/img) after\n",
		"first\n\n| H |\n| --- |\n| <time datetime='2026'>cell</time> ![alt](/img) |\n\nlast\n",
		"first\n\n---\n\nlast\n",
		"before <unknown> after\n\nlast\n",
		"\n\n[unused]: /keep\n\n",
	}
	type operation struct {
		name    string
		allowed func(document.State) bool
		run     func(*document.Editor) error
	}
	always := func(document.State) bool { return true }
	commands := []operation{
		{"enter", always, func(e *document.Editor) error { return e.Split() }},
		{"backspace", always, func(e *document.Editor) error { return e.Delete(false) }},
		{"delete", always, func(e *document.Editor) error { return e.Delete(true) }},
		{"typing", always, func(e *document.Editor) error { return e.InsertText("X", false) }},
		{"paste-paragraphs", always, func(e *document.Editor) error { return e.PasteText("one\n\ntwo\nline\n\nthree") }},
		{"hardbreak", always, func(e *document.Editor) error { return e.InsertText("\n", false) }},
		{"rule", func(s document.State) bool { return s.CanInsertRule }, func(e *document.Editor) error { return e.InsertRule() }},
		{"table", func(s document.State) bool { return s.CanInsertTable }, func(e *document.Editor) error { return e.InsertTable(2, 2) }},
		{"code", func(s document.State) bool { return s.CanSetCodeBlock }, func(e *document.Editor) error { return e.SetBlock(document.CodeBlock, 0) }},
		{"heading", func(s document.State) bool { return s.CanSetTextBlock }, func(e *document.Editor) error { return e.SetBlock(document.Heading, 2) }},
		{"paragraph", func(s document.State) bool { return s.CanSetTextBlock }, func(e *document.Editor) error { return e.SetBlock(document.Paragraph, 0) }},
		{"bold", func(s document.State) bool { return s.CanFormat }, func(e *document.Editor) error { return e.Toggle(document.AttrBold) }},
		{"list", func(s document.State) bool { return s.CanInsertList }, func(e *document.Editor) error { return e.InsertList(document.BulletList, false) }},
		{"align", func(s document.State) bool { return s.CanAlign }, func(e *document.Editor) error { return e.SetParagraphAlignment(document.AlignRight) }},
		{"image", func(s document.State) bool { return s.CanInsertInline }, func(e *document.Editor) error {
			return e.InsertInline(document.Inline{Kind: document.ImageInline, Source: "/keep", Text: "alt"})
		}},
	}
	for fixture, raw := range fixtures {
		t.Run(fmt.Sprint(fixture), func(t *testing.T) {
			d, err := ParseEditing([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			leaves := d.Project().Leaves
			type position struct{ leaf, offset int }
			var positions []position
			for i, l := range leaves {
				for at := range l.Node.Text {
					positions = append(positions, position{i, at})
				}
				positions = append(positions, position{i, len(l.Node.Text)})
			}
			for first, a := range positions {
				for last := first; last < len(positions); last++ {
					b := positions[last]
					if first != last && last%5 != 0 && b.offset != 0 && b.offset != len(leaves[b.leaf].Node.Text) {
						continue
					}
					for _, command := range commands {
						e, err := document.NewEditor(d)
						if err != nil {
							t.Fatal(err)
						}
						selection := document.Selection{Anchor: document.Position{Node: leaves[a.leaf].Node.ID, Offset: a.offset}, Caret: document.Position{Node: leaves[b.leaf].Node.ID, Offset: b.offset}}
						if err := e.SetSelection(selection); err != nil {
							t.Fatal(err)
						}
						if !command.allowed(e.State()) {
							continue
						}
						context := fmt.Sprintf("%s %d:%d-%d:%d", command.name, a.leaf, a.offset, b.leaf, b.offset)
						if command.name == "typing" || command.name == "hardbreak" {
							text := "X"
							if command.name == "hardbreak" {
								text = "\n"
							}
							preview, _, err := e.Preview(text)
							if err != nil {
								t.Fatalf("%s: input composition failed: %v", context, err)
							}
							if err := preview.Validate(); err != nil {
								t.Fatalf("%s: invalid input preview: %v", context, err)
							}
							if !reflect.DeepEqual(e.Document(), d) || e.Selection() != selection || e.CanUndo() {
								t.Fatalf("%s: input preview modified committed state", context)
							}
						}
						if err := command.run(e); err != nil {
							t.Fatalf("%s: enabled/ordinary operation failed: %v", context, err)
						}
						after, caret := e.Document(), e.Selection()
						assertCanonical(t, after)

						if e.CanUndo() {
							if !e.Undo() || !reflect.DeepEqual(e.Document(), d) || e.Selection() != selection || e.CanUndo() {
								t.Fatalf("%s: atomic undo lost content/selection", context)
							}
							if !e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != caret {
								t.Fatalf("%s: redo lost content/selection", context)
							}
						}
					}
				}
			}
		})
	}
}

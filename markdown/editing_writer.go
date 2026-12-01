package markdown

import (
	"slices"
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
)

// EditingBreaks is the single root-spacing contract for the writer and its
// source projection. Each Enter is a paragraph boundary (two LF), including
// empty paragraphs. Odd imported gaps are accepted without inventing a second
// empty paragraph; untouched source spelling remains the host's responsibility.
func EditingBreaks(left, right bool, blanks int) int {
	if left && right {
		return 2 + 2*blanks
	}
	if !left && !right {
		return max(0, 2*(blanks-1))
	}
	if left && blanks > 0 {
		return 2*blanks - 1 // the writer supplies the content terminator
	}
	return 2 * blanks
}

// EditingEquivalent compares visible/editable structure. Identities and list
// marker spelling are source details. Tightness affects spacing between items;
// a one-item list has no such spacing and may not expose it in Markdown.
func EditingEquivalent(a, b document.Document) bool { return editingNodesEqual(a.Children, b.Children) }

// EditingProjectionEquivalent also accepts the Markdown display projection of
// adjacent compatible list groups. Ordered starts must continue in sequence;
// explicit restarts remain independent. Deleting a separator must not
// invent a different marker merely to preserve editor-local container IDs.
// Items, nesting, text, objects and marks must still match exactly.
func EditingProjectionEquivalent(a, b document.Document) bool {
	if EditingEquivalent(a, b) {
		return true
	}
	return editingNodesEqual(coalesceEditingLists(a.Children), coalesceEditingLists(b.Children))
}

func coalesceEditingLists(nodes []document.Node) []document.Node {
	out := make([]document.Node, 0, len(nodes))
	for _, n := range nodes {
		n.Children = coalesceEditingLists(n.Children)
		if n.Kind.IsList() {
			for _, item := range n.Children {
				if item.BlankBefore {
					n.Tight = false
				}
				for _, child := range item.Children {
					if child.BlankBefore {
						n.Tight = false
					}
				}
			}
		}
		if len(out) > 0 && n.Kind.IsList() {
			previous := &out[len(out)-1]
			continuation := n.Kind == document.BulletList || n.Start == previous.Start+len(previous.Children)
			if previous.Kind == n.Kind && listMarker(*previous) == listMarker(n) && continuation {
				previous.Children = append(previous.Children, n.Children...)
				previous.Tight = false // the ordinary separator is a loose boundary
				continue
			}
		}
		out = append(out, n)
	}
	return out
}
func editingNodesEqual(a, b []document.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		p, q := &a[i], &b[i]
		if p.Kind != q.Kind || p.Level != q.Level || !editingTextEqual(*p, *q) || p.Info != q.Info || p.Task != q.Task || p.Header != q.Header || p.Alignment != q.Alignment || p.Kind == document.OrderedList && p.Start != q.Start ||
			p.Kind.IsList() && len(p.Children) > 1 && p.Tight != q.Tight ||
			!slices.Equal(p.HardBreaks, q.HardBreaks) || !slices.Equal(p.Alignments, q.Alignments) || !slices.Equal(p.Inlines, q.Inlines) || !editingSpansEqual(p.Text, p.Spans, q.Spans) || !editingNodesEqual(p.Children, q.Children) {
			return false
		}
	}
	return true
}

func editingSpansEqual(text string, a, b []document.Span) bool {
	if slices.Equal(a, b) || slices.Equal(document.NormalizeSpans(text, a), document.NormalizeSpans(text, b)) {
		return true
	}
	// HTML import may combine overlapping attributes into one span (bold +
	// link, for example). Compare their complete effective mark runs as well
	// as the common identical/normalized representation.
	return htmlconv.Inline(document.Node{Text: text, Spans: a}) == htmlconv.Inline(document.Node{Text: text, Spans: b})
}

// ExportEditingCanonical writes every valid edit using the format's own
// serializer. Parsing is a display projection, not a condition for committing
// an edit. Never encode editor-only structure as private HTML.
func ExportEditingCanonical(d document.Document) (string, error) {
	return ExportEditing(d)
}

// A nonempty fence needs a terminating LF before its closing delimiter. That
// syntax terminator is distinct from an additional user-entered blank line.
func editingTextEqual(a, b document.Node) bool {
	if a.Text == b.Text {
		return true
	}
	return a.Kind == document.CodeBlock && b.Kind == document.CodeBlock && a.Text != "" && b.Text != "" && strings.TrimSuffix(a.Text, "\n") == strings.TrimSuffix(b.Text, "\n")
}

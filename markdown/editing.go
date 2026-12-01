package markdown

import (
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/yuin/goldmark/ast"
)

type editingRange struct{ start, end, first, count int }

// A quote marker-only line is blank within that quote, but a marker for a
// deeper quote is content at this level. Whitespace before markers can be the
// indentation of an enclosing list item.
func quoteBlankLine(line string, depth int) bool {
	s := strings.TrimSuffix(line, "\n")
	for range depth {
		s = strings.TrimLeft(s, " \t")
		if !strings.HasPrefix(s, ">") {
			return false
		}
		s = s[1:]
	}
	return strings.Trim(s, " \t") == ""
}

func containerEditingBlanks(parent ast.Node, raw string, start, end int, nodes []document.Node, ranges []editingRange) []document.Node {
	_, quote := parent.(*ast.Blockquote)
	_, item := parent.(*ast.ListItem)
	if !quote && !item {
		return nodes
	}
	depth := 0
	for n := parent; n != nil; n = n.Parent() {
		if _, ok := n.(*ast.Blockquote); ok {
			depth++
		}
	}
	isBlank := func(line string) bool {
		// Item ranges inside quotes still contain their enclosing '>' markers.
		// Strip those before counting empty continuation paragraphs as well.
		if depth > 0 {
			return quoteBlankLine(line, depth)
		}
		return strings.Trim(line, " \t\n") == ""
	}
	count := func(a, b int, left, right bool) int {
		if a < 0 || b > len(raw) || a >= b {
			return 0
		}
		// Definitions and other non-rendered material are anchors, rather than
		// whitespace. Preserve one separating line on either side of an anchor.
		type line struct{ blank bool }
		var lines []line
		for p := a; p < b; {
			q := min(b, sourceLineEnd(raw, p))
			lines = append(lines, line{isBlank(raw[p:q])})
			p = q
		}
		result := 0
		for i := 0; i < len(lines); {
			if !lines[i].blank {
				left = true
				i++
				continue
			}
			j := i
			for j < len(lines) && lines[j].blank {
				j++
			}
			n := j - i
			if left && (j < len(lines) || right) {
				n--
			}
			if left && j == len(lines) && !right {
				result += (max(0, n) + 1) / 2
			} else {
				result += max(0, n) / 2
			}
			i = j
		}
		return result
	}
	add := func(out []document.Node, n int) []document.Node {
		for range n {
			out = append(out, document.Node{Kind: document.Paragraph})
		}
		return out
	}
	if len(ranges) == 0 {
		if quote {
			lines := 0
			for p := start; p < end; {
				q := min(end, sourceLineEnd(raw, p))
				if isBlank(raw[p:q]) {
					lines++
				}
				p = q
			}
			return add(nil, max(1, (lines+1)/2))
		}
		if item {
			// A marker-only item has no Goldmark child ranges. Its indented blank
			// lines still own continuation paragraphs, just as in a nonempty item.
			return add([]document.Node{{Kind: document.Paragraph}}, count(start, end, false, false))
		}
		return nodes
	}
	var out []document.Node
	previous := start
	for i, r := range ranges {
		if item && i == 0 && r.start >= sourceLineEnd(raw, start) && containerMarkerOnly(raw[start:sourceLineEnd(raw, start)]) && nodes[r.first].Kind != document.BulletList && nodes[r.first].Kind != document.OrderedList {
			out = add(out, 1+count(sourceLineEnd(raw, start), r.start, true, true))
		}
		if quote || i > 0 {
			out = add(out, count(previous, r.start, i > 0, true))
		}
		out = append(out, nodes[r.first:r.first+r.count]...)
		previous = r.end
	}
	if quote || item {
		trailing := count(previous, end, true, false)
		// Typora also writes a final bare '>' as a syntax terminator. An
		// editable empty quote line has the explicit '> ' marker. Count the
		// former as a separator, keeping actual additional blank slots.
		if quote && trailing > 0 {
			last := strings.TrimSuffix(raw[:end], "\n")
			last = last[sourceLineStart(last, len(last)):]
			if strings.HasSuffix(last, ">") && quoteBlankLine(last, depth) {
				trailing--
			}
		}
		out = add(out, trailing)
	}
	return out
}

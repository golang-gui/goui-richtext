package markdown

import (
	"bytes"
	"strconv"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// CommonMark disallows an empty list interrupting a paragraph. While editing,
// an indented empty item is a real child list, before the user types its text.
// Nested ordered lists may also start at another number, as Typora permits.
// Delegate every other rule (and all source offsets) to Goldmark.
type editingListParser struct{ parser.BlockParser }
type editingListContext struct {
	parser.Context
	parent ast.Node
}

func (c editingListContext) LastOpenedBlock() parser.Block { return parser.Block{Node: c.parent} }
func (p editingListParser) Open(parent ast.Node, r text.Reader, c parser.Context) (ast.Node, parser.State) {
	line, _ := r.PeekLine()
	if parent.Kind() == ast.KindListItem && ast.IsParagraph(c.LastOpenedBlock().Node) && nestedListMarker(line) {
		return p.BlockParser.Open(parent, r, editingListContext{c, parent})
	}
	return p.BlockParser.Open(parent, r, c)
}
func nestedListMarker(line []byte) bool {
	s := bytes.TrimLeft(line, " ")
	if len(line)-len(s) > 3 || len(s) == 0 {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' || s[0] == '*' {
		i = 1
	} else {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 || i > 9 || i >= len(s) || s[i] != '.' && s[i] != ')' {
			return false
		}
		i++
	}
	return len(bytes.Trim(s[i:], " \t\r\n")) == 0 || s[0] >= '0' && s[0] <= '9' && (i == len(s) || s[i] == ' ' || s[i] == '\t' || s[i] == '\n')
}

// An empty item's explicitly indented continuation belongs to that item even
// after blank lines. CommonMark's display parser otherwise closes the list.
func (p editingListParser) Continue(n ast.Node, r text.Reader, c parser.Context) parser.State {
	line, segment := r.PeekLine()
	if last, ok := n.LastChild().(*ast.ListItem); ok {
		indent, _ := util.IndentWidth(line, r.LineOffset())
		if indent < last.Offset && editingListLine(line) && separatedEditingList(n, r.Source(), segment.Start) {
			return parser.Close
		}
		// An explicit restart after a separator is a new editing group.
		// Repeated "1." markers without a decreasing number keep ordinary
		// Markdown list semantics; an indented child never closes its parent.
		if indent == 0 && n.(*ast.List).IsOrdered() && orderedEditingRestart(last, line, r.Source(), segment.Start) {
			return parser.Close
		}
	}
	state := p.BlockParser.Continue(n, r, c)
	if state&parser.Continue != 0 {
		return state
	}
	last, ok := n.LastChild().(*ast.ListItem)
	if !ok || last.ChildCount() != 0 {
		return state
	}
	line, _ = r.PeekLine()
	indent, _ := util.IndentWidth(line, r.LineOffset())
	if indent >= last.Offset {
		return parser.Continue | parser.HasChildren
	}
	return state
}

func editingOrderedNumber(line []byte) (int, bool) {
	s := bytes.TrimSpace(line)
	for len(s) > 0 && s[0] == '>' {
		s = bytes.TrimSpace(s[1:])
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i > 9 || i >= len(s) || s[i] != '.' && s[i] != ')' {
		return 0, false
	}
	n, err := strconv.Atoi(string(s[:i]))
	return n, err == nil
}

func orderedEditingRestart(last *ast.ListItem, line, src []byte, at int) bool {
	next, ok := editingOrderedNumber(line)
	if !ok {
		return false
	}
	begin := bytes.LastIndexByte(src[:at], '\n') + 1
	if begin == 0 {
		return false
	}
	previous := bytes.LastIndexByte(src[:begin-1], '\n') + 1
	blank := bytes.TrimSpace(src[previous : begin-1])
	for len(blank) > 0 && blank[0] == '>' {
		blank = bytes.TrimSpace(blank[1:])
	}
	if len(blank) != 0 {
		return false
	}
	pos := max(0, min(last.Pos(), len(src)))
	start := bytes.LastIndexByte(src[:pos], '\n') + 1
	end := len(src)
	if lf := bytes.IndexByte(src[start:], '\n'); lf >= 0 {
		end = start + lf
	}
	old, ok := editingOrderedNumber(src[start:end])
	return ok && next < old
}

func editingListLine(line []byte) bool {
	s := bytes.TrimLeft(line, " ")
	if len(s) == 0 || len(line)-len(s) > 3 {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' || s[0] == '*' {
		i = 1
	} else {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 || i > 9 || i >= len(s) || s[i] != '.' && s[i] != ')' {
			return false
		}
		i++
	}
	return i == len(s) || s[i] == ' ' || s[i] == '\t' || s[i] == '\n'
}

// Three unindented blank lines express an actual empty paragraph between
// editing list groups. Indented blank continuations remain inside their item.
// A single blank separator retains ordinary loose-list parsing.
func separatedEditingList(n ast.Node, src []byte, at int) bool {
	depth, ownedIndent := 0, 0
	for a := n; a != nil; a = a.Parent() {
		if a.Kind() == ast.KindBlockquote {
			depth++
		}
		if item, ok := a.(*ast.ListItem); ok {
			ownedIndent += item.Offset
		}
	}
	last, ok := n.LastChild().(*ast.ListItem)
	if !ok {
		return false
	}
	ownedIndent += last.Offset
	start := bytes.LastIndexByte(src[:at], '\n') + 1
	count := 0
	for end := start; end > 0; {
		begin := bytes.LastIndexByte(src[:end-1], '\n') + 1
		line := src[begin : end-1]
		for range depth {
			line = bytes.TrimLeft(line, " \t")
			if len(line) == 0 || line[0] != '>' {
				return false
			}
			line = line[1:]
			if len(line) > 0 && line[0] == ' ' {
				line = line[1:]
			}
		}
		width, _ := util.IndentWidth(line, 0)
		if len(bytes.TrimSpace(line)) != 0 || width >= ownedIndent {
			break
		}
		count++
		if count >= 3 {
			return true
		}
		end = begin
	}
	return false
}

package markdown

import (
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// SourceRange maps a source block or editable blank to consecutive rich roots.
// Offsets address UTF-8/LF-normalized source. The ParseWithSourceMap functions
// leave reference definitions and whitespace gaps outside their ranges;
// ProjectEditingSource additionally returns ranges for editable blank lines.
type SourceRange struct{ Start, End, First, Count int }

// ParseWithSourceMap shares the ordinary parser/converter, retaining block
// ranges for editing hosts. It resolves references in the complete document.
func ParseWithSourceMap(source []byte) (document.Document, []SourceRange, error) {
	doc, ranges, _, err := ParseWithSourceMapAndReferences(source)
	return doc, ranges, err
}

// ParseWithSourceMapAndReferences collects the full document's reference
// context during the same parse used for the editable source ranges. The
// returned ranges use normalized LF offsets, like ParseWithSourceMap.
func ParseWithSourceMapAndReferences(source []byte) (document.Document, []SourceRange, []Reference, error) {
	return parseWithSourceMapAndReferences(source, false)
}

// ParseEditingWithSourceMapAndReferences also retains unambiguous editable
// blank paragraphs inside Markdown containers. Root-level gaps are left to
// the editing host, together with the source ranges and reference definitions.
func ParseEditingWithSourceMapAndReferences(source []byte) (document.Document, []SourceRange, []Reference, error) {
	return parseWithSourceMapAndReferences(source, true)
}

func parseWithSourceMapAndReferences(source []byte, editing bool) (document.Document, []SourceRange, []Reference, error) {
	raw := strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "\r", "\n")
	src := []byte(raw)
	ctx := parser.NewContext()
	options := []goldmark.Option{goldmark.WithExtensions(extension.GFM)}
	if editing {
		blocks := parser.DefaultBlockParsers()
		for i := range blocks {
			if blocks[i].Value == parser.NewListParser() {
				blocks[i].Value = editingListParser{parser.NewListParser()}
			}
		}
		options = append(options, goldmark.WithParser(parser.NewParser(
			parser.WithBlockParsers(blocks...),
			parser.WithInlineParsers(parser.DefaultInlineParsers()...),
			parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
		)))
	}
	md := goldmark.New(options...)
	root := md.Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	references := contextReferences(ctx)
	var nodes []document.Node
	var ranges []SourceRange
	cursor := 0
	for n := root.FirstChild(); n != nil; {
		following := n.NextSibling()
		start, end := nodeSourceRange(n, raw, cursor)
		start = min(len(raw), max(cursor, start))
		end = min(len(raw), max(start, end))
		root.RemoveChild(root, n)
		holder := ast.NewDocument()
		holder.AppendChild(holder, n)
		ns, err := convertBlocks(holder, src, raw, editing, start, end)
		if err == nil && editing {
			_, err = document.New(ns...)
		}
		if err != nil {
			if !editing {
				return document.Document{}, nil, nil, err
			}
			// A failed display adapter affects this source block only. Keep its exact
			// text available as a literal editing region rather than rejecting source.
			ns = []document.Node{{Kind: document.HTMLBlock, Text: strings.TrimSuffix(raw[start:end], "\n")}}
		}
		if len(ns) > 0 {
			ranges = append(ranges, SourceRange{start, end, len(nodes), len(ns)})
			nodes = append(nodes, ns...)
		}
		cursor = max(cursor, end)
		n = following
	}
	doc, err := document.New(nodes...)
	return doc, ranges, references, err
}
func sourceLineStart(raw string, at int) int {
	if at <= 0 {
		return 0
	}
	return strings.LastIndexByte(raw[:min(at, len(raw))], '\n') + 1
}
func sourceLineEnd(raw string, at int) int {
	if at >= len(raw) {
		return len(raw)
	}
	if i := strings.IndexByte(raw[at:], '\n'); i >= 0 {
		return at + i + 1
	}
	return len(raw)
}

// A container can start with marker-only ancestors that have no Goldmark
// text segment. Include them without absorbing preceding source definitions.
func containerMarkerOnly(line string) bool {
	s := strings.TrimSpace(line)
	quoted := false
	for strings.HasPrefix(s, ">") {
		quoted = true
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return quoted
	}
	for s != "" {
		if s[0] == '>' {
			s = strings.TrimSpace(s[1:])
			continue
		}
		if s == "[ ]" || s == "[x]" || s == "[X]" {
			return true
		}
		// A thematic break also has no text segments.
		compact := strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "\t", "")
		if len(compact) >= 3 && (compact[0] == '-' || compact[0] == '*' || compact[0] == '_') && strings.Trim(compact, string(compact[0])) == "" {
			return true
		}
		// Empty ATX headings have no text segments, just like empty list
		// parents. They still belong to the containing root's source range.
		if s[0] == '#' {
			i := 0
			for i < len(s) && s[i] == '#' {
				i++
			}
			return i <= 6 && (i == len(s) || s[i] == ' ' || s[i] == '\t') && strings.Trim(s, "# \t") == ""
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
		if i < len(s) && s[i] != ' ' && s[i] != '\t' {
			return false
		}
		s = strings.TrimSpace(s[i:])
	}
	return true
}

func quoteMarkerDepth(line string) int {
	depth := 0
	for {
		line = strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(line, ">") {
			return depth
		}
		depth++
		line = line[1:]
	}
}

func quoteNodeDepth(node ast.Node) int {
	depth := 0
	for n := node; n != nil; n = n.Parent() {
		if _, ok := n.(*ast.Blockquote); ok {
			depth++
		}
	}
	return depth
}

func markerOnlyCount(line string) (int, bool) {
	s := strings.TrimSpace(line)
	for strings.HasPrefix(s, ">") {
		s = strings.TrimSpace(s[1:])
	}
	count := 0
	for s != "" {
		i := 0
		if s[0] == '-' || s[0] == '+' || s[0] == '*' {
			i = 1
		} else {
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			if i == 0 || i > 9 || i >= len(s) || (s[i] != '.' && s[i] != ')') {
				return 0, false
			}
			i++
		}
		if i < len(s) && s[i] != ' ' && s[i] != '\t' {
			return 0, false
		}
		count++
		s = strings.TrimSpace(s[i:])
	}
	return count, true
}

func trailingEmptyItems(n ast.Node) int {
	trailing := 0
	_ = ast.Walk(n, func(c ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter || c.Type() == ast.TypeInline {
			return ast.WalkContinue, nil
		}
		if c.Lines().Len() != 0 {
			trailing = 0
		}
		if item, ok := c.(*ast.ListItem); ok {
			_, nestedFirst := item.FirstChild().(*ast.List)
			if item.FirstChild() == nil || nestedFirst {
				trailing++
			}
		}
		return ast.WalkContinue, nil
	})
	return trailing
}

func nodeSourceRange(n ast.Node, raw string, cursor int) (int, int) {
	start, end := len(raw), 0
	_ = ast.Walk(n, func(c ast.Node, enter bool) (ast.WalkStatus, error) {
		if enter && c.Type() != ast.TypeInline {
			if c != n {
				switch c.(type) {
				case *ast.FencedCodeBlock, *ast.HTMLBlock:
					a, b := nodeSourceRange(c, raw, cursor)
					start = min(start, a)
					end = max(end, b)
				}
			}
			for i := 0; i < c.Lines().Len(); i++ {
				segment := c.Lines().At(i)
				start = min(start, segment.Start)
				end = max(end, segment.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	if h, ok := n.(*ast.HTMLBlock); ok && h.HasClosure() {
		end = max(end, h.ClosureLine.Stop)
	}
	if fence, ok := n.(*ast.FencedCodeBlock); ok {
		if fence.Pos() >= 0 && fence.Pos() < len(raw) {
			// The opening position also exists for an empty fence inside a
			// list/quote. Inferring it from a parent's cursor can leave the
			// fence outside its root range and mistake it for hidden metadata.
			start = fence.Pos()
		} else if fence.Info != nil {
			start = min(start, fence.Info.Segment.Start)
		} else if start < len(raw) {
			start = sourceLineStart(raw, max(0, sourceLineStart(raw, start)-1))
		}
		if start == len(raw) {
			start = cursor
			for start < len(raw) && strings.TrimSpace(raw[start:sourceLineEnd(raw, start)]) == "" {
				start = sourceLineEnd(raw, start)
			}
		}
		start = sourceLineStart(raw, start)
		opening := strings.TrimSpace(raw[start:sourceLineEnd(raw, start)])
		if at := strings.IndexAny(opening, "`~"); at >= 0 {
			opening = opening[at:]
			marker := opening[0]
			count := 0
			for count < len(opening) && opening[count] == marker {
				count++
			}
			at := sourceLineEnd(raw, start)
			end = len(raw)
			for at < len(raw) {
				next := sourceLineEnd(raw, at)
				line := strings.TrimSpace(raw[at:next])
				for strings.HasPrefix(line, ">") {
					line = strings.TrimSpace(line[1:])
				}
				if len(line) >= count && strings.Trim(line, string(marker)) == "" {
					end = next
					break
				}
				at = next
			}
		}
	} else if start == len(raw) {
		start = cursor
		for start < len(raw) && strings.TrimSpace(raw[start:sourceLineEnd(raw, start)]) == "" {
			start = sourceLineEnd(raw, start)
		}
		end = sourceLineEnd(raw, start)
	} else {
		start = sourceLineStart(raw, start)
		if end > 0 && raw[end-1] == '\n' {
		} else {
			end = sourceLineEnd(raw, end)
		}
	}
	if n.Kind() == ast.KindListItem && n.Pos() >= 0 && n.Pos() < len(raw) {
		start = min(start, sourceLineStart(raw, n.Pos()))
	}
	_, isList := n.(*ast.List)
	_, isQuote := n.(*ast.Blockquote)
	quoteDepth := quoteNodeDepth(n)
	if isList || isQuote {
		scan, candidate := start, start
		for scan > cursor {
			previous := sourceLineStart(raw, scan-1)
			if previous < cursor {
				break
			}
			line := raw[previous:scan]
			if containerMarkerOnly(line) {
				if isList && quoteDepth > 0 && quoteBlankLine(line, quoteDepth) {
					scan = previous
					continue // enclosing quote gap, not an empty list item
				}
				if isQuote && quoteMarkerDepth(line) < quoteDepth {
					break // the marker belongs to an enclosing quote
				}
				candidate = previous
			} else if strings.TrimSpace(line) != "" {
				break
			}
			scan = previous
		}
		start = candidate
	}
	// Empty list items have no text segments. Include exactly the marker-only
	// items following the last segment, including nested and mixed lists.
	remaining := trailingEmptyItems(n)
	for scan := end; remaining > 0 && scan < len(raw); {
		next := sourceLineEnd(raw, scan)
		count, ok := markerOnlyCount(raw[scan:next])
		if !ok || count > remaining {
			break
		}
		if count > 0 {
			remaining -= count
			end = next
		}
		scan = next
	}
	// Quote marker-only lines can also be empty paragraphs.
	if _, ok := n.(*ast.Blockquote); ok {
		for end < len(raw) {
			next := sourceLineEnd(raw, end)
			if quoteMarkerDepth(raw[end:next]) < quoteDepth {
				break
			}
			end = next
		}
	}
	// Only indented whitespace belongs to a trailing list paragraph. Unindented
	// separators remain root gaps; an outer continuation cannot enter a child.
	if n.Kind() == ast.KindList || n.Kind() == ast.KindListItem {
		for scan := end; scan < len(raw); {
			next := sourceLineEnd(raw, scan)
			line := raw[scan:next]
			if strings.TrimSpace(line) != "" && (quoteDepth == 0 || !quoteBlankLine(line, quoteDepth)) {
				break
			}
			if listOwnsBlank(n, line) {
				end = next
			}
			scan = next
		}
	}
	if _, ok := n.(*east.Table); ok {
		// A header-only table also owns its delimiter row, which has no cell AST.
		delimiter := sourceLineEnd(raw, sourceLineEnd(raw, start))
		end = max(end, delimiter)
	}
	return min(start, len(raw)), min(max(start, end), len(raw))
}

func listOwnsBlank(n ast.Node, line string) bool {
	if list, ok := n.(*ast.List); ok {
		n = list.LastChild()
	}
	if n == nil || n.Kind() != ast.KindListItem {
		return false
	}
	indent, quotes := 0, 0
	for a := n; a != nil; a = a.Parent() {
		if item, ok := a.(*ast.ListItem); ok {
			indent += item.Offset
		}
		if a.Kind() == ast.KindBlockquote {
			quotes++
		}
	}
	for range quotes {
		line = strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(line, ">") {
			return false
		}
		line = line[1:]
		if strings.HasPrefix(line, " ") {
			line = line[1:]
		}
	}
	if strings.Trim(line, " \t\r\n") != "" {
		return false
	}
	width := 0
	for _, c := range line {
		if c == ' ' {
			width++
		} else if c == '\t' {
			width += 4 - width%4
		}
	}
	return indent > 0 && width >= indent
}

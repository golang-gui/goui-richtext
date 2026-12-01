// Package markdown imports and exports rich-text documents. It does not handle
// keystrokes or live Markdown input rules. Simple HTML shares the rich model.
package markdown

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	rendererhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

var ErrUnsupported = errors.New("markdown: unsupported content")

type UnsupportedError struct{ Kind string }

func (e *UnsupportedError) Error() string { return fmt.Sprintf("markdown: unsupported %s", e.Kind) }
func (e *UnsupportedError) Unwrap() error { return ErrUnsupported }

// Parse imports CommonMark and GFM elements into the structured document.
// Supported HTML becomes editable structure; other regions retain their source.
func Parse(src []byte) (document.Document, error) {
	return ParseWithReferences(src, nil)
}

// Reference is a resolved Markdown reference definition from a complete file.
type Reference struct{ Label, Destination, Title string }

// References collects definitions using the same GFM parser as Parse.
func References(src []byte) []Reference {
	src = []byte(strings.ReplaceAll(strings.ReplaceAll(string(src), "\r\n", "\n"), "\r", "\n"))
	ctx := parser.NewContext()
	goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	return contextReferences(ctx)
}

func contextReferences(ctx parser.Context) []Reference {
	refs := ctx.References()
	result := make([]Reference, 0, len(refs))
	for _, ref := range refs {
		result = append(result, Reference{string(ref.Label()), string(ref.Destination()), string(ref.Title())})
	}
	return result
}

// ParseWithReferences parses a fragment in the context of a complete file's
// definitions, without adding those definitions to the returned document.
func ParseWithReferences(src []byte, references []Reference) (document.Document, error) {
	src = []byte(strings.ReplaceAll(strings.ReplaceAll(string(src), "\r\n", "\n"), "\r", "\n"))
	ctx := parser.NewContext()
	for _, ref := range references {
		ctx.AddReference(parser.NewReference([]byte(ref.Label), []byte(ref.Destination), []byte(ref.Title)))
	}
	root := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(src), parser.WithContext(ctx))
	nodes, err := blocks(root, src)
	if err != nil {
		return document.Document{}, err
	}
	return document.New(nodes...)
}
func blocks(parent ast.Node, src []byte) ([]document.Node, error) {
	return convertBlocks(parent, src, "", false, 0, len(src))
}

// convertBlocks optionally retains surplus blank lines inside editable
// containers. Ordinary Markdown imports keep CommonMark's block semantics.
func convertBlocks(parent ast.Node, src []byte, raw string, editing bool, start, end int) ([]document.Node, error) {
	var out []document.Node
	var ranges []editingRange
	cursor := start
	syntheticNested := false
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		a, z := 0, 0
		if editing {
			a, z = nodeSourceRange(n, raw, cursor)
			cursor = max(cursor, z)
		}
		first := len(out)
		b := document.Node{}
		switch t := n.(type) {
		case *ast.LinkReferenceDefinition:
			continue // Goldmark has already resolved reference links.
		case *ast.Paragraph, *ast.TextBlock:
			b.Kind = document.Paragraph
		case *ast.Heading:
			b.Kind = document.Heading
			b.Level = t.Level
		case *ast.ThematicBreak:
			b.Kind = document.Rule
		case *ast.CodeBlock:
			b.Kind = document.CodeBlock
			b.Text = rawLines(n, src)
		case *ast.FencedCodeBlock:
			b.Kind = document.CodeBlock
			b.Text = rawLines(n, src)
			if t.Info != nil {
				b.Info = decodeInlineText(t.Info.Text(src))
			}
		case *ast.Blockquote:
			b.Kind = document.Quote
		case *ast.List:
			b.Kind = document.BulletList
			b.Tight = t.IsTight
			b.Marker = t.Marker
			if t.IsOrdered() {
				b.Kind = document.OrderedList
				b.Start = max(0, t.Start)
			}
		case *ast.ListItem:
			b.Kind = document.ListItem
			if first := t.FirstChild(); first != nil {
				if box, ok := first.FirstChild().(*east.TaskCheckBox); ok {
					b.Task = document.TaskUnchecked
					if box.IsChecked {
						b.Task = document.TaskChecked
					}
				}
			}
		case *east.Table:
			b.Kind = document.Table
			for _, a := range t.Alignments {
				align := document.AlignDefault
				switch a {
				case east.AlignLeft:
					align = document.AlignLeft
				case east.AlignCenter:
					align = document.AlignCenter
				case east.AlignRight:
					align = document.AlignRight
				}
				b.Alignments = append(b.Alignments, align)
			}
		case *east.TableHeader, *east.TableRow:
			b.Kind = document.TableRow
		case *east.TableCell:
			b.Kind = document.TableCell
			b.Header = n.Parent().Kind() == east.KindTableHeader
		case *ast.HTMLBlock:
			b.Kind = document.HTMLBlock
			var raw strings.Builder
			for i := 0; i < t.Lines().Len(); i++ {
				line := t.Lines().At(i)
				raw.Write(line.Value(src))
			}
			if t.HasClosure() {
				raw.Write(t.ClosureLine.Value(src))
			}
			b.Text = strings.TrimSuffix(raw.String(), "\n")
			converted, err := htmlconv.MarkdownBlock(b.Text)
			if err != nil {
				return nil, err
			}
			if len(converted) > 0 {
				out = append(out, converted...)
				if editing {
					ranges = append(ranges, editingRange{a, z, first, len(converted)})
				}
				continue
			}
		default:
			return nil, &UnsupportedError{n.Kind().String()}
		}
		if b.Container() {
			children, err := convertBlocks(n, src, raw, editing, a, z)
			if err != nil {
				return nil, err
			}
			b.Children = children
			if editing && b.Kind.IsList() && EditingListRequiresLoose(b) {
				b.Tight = false
			}
			if len(b.Children) == 0 {
				b.Children = []document.Node{{Kind: document.Paragraph}}
			}
		} else if b.Kind != document.CodeBlock && b.Kind != document.Rule && b.Kind != document.HTMLBlock {
			if level := taskHeading(n, src); level != 0 {
				b.Kind, b.Level = document.Heading, level
			}
			var err error
			b.Text, b.Spans, b.HardBreaks, b.Inlines, err = inline(n, src)
			if err != nil {
				return nil, err
			}
		}
		if syntheticNested && b.Kind == document.BulletList && b.Marker == '-' {
			// A marker-only '-' was a setext underline to the display parser.
			// Its following sibling list is the same tight editing child list.
			last := &out[len(out)-1]
			last.Children = append(last.Children, b.Children...)
			ranges[len(ranges)-1].end = z
			syntheticNested = false
			continue
		}
		syntheticNested = false
		if editing && len(ranges) > 0 && (parent.Kind() == ast.KindList || parent.Kind() == ast.KindListItem) {
			previous := ranges[len(ranges)-1]
			b.BlankBefore = listSourceBlankBetween(raw, previous.end, a, quoteNodeDepth(parent))
		}
		out = append(out, b)
		if editing && emptyNestedListUnderline(n, src) {
			// Typora treats an indented single '-' beneath a list paragraph
			// as an empty child item, rather than a Setext heading underline.
			syntheticNested = true
			out[len(out)-1].Kind, out[len(out)-1].Level = document.Paragraph, 0
			out = append(out, document.Node{Kind: document.BulletList, Tight: true, Marker: '-', Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Paragraph}}}}})
		}
		if editing {
			ranges = append(ranges, editingRange{a, z, first, len(out) - first})
		}
	}
	if editing {
		out = containerEditingBlanks(parent, raw, start, end, out, ranges)
	}
	return out, nil
}

// Item separators and item-internal separators are independent source details.
// A loose list can contain a blank before Beta without a blank before Gamma.
func listSourceBlankBetween(raw string, start, end, depth int) bool {
	for start < end {
		stop := min(end, sourceLineEnd(raw, start))
		line := raw[start:stop]
		if depth > 0 && quoteBlankLine(line, depth) || depth == 0 && strings.TrimSpace(line) == "" {
			return true
		}
		start = stop
	}
	return false
}

// Typora writes a heading in a task item as "- [x] ### Title". GFM's
// task extension sees a paragraph because the checkbox precedes the heading.
// Recognize this explicit, unescaped prefix before collecting inline ranges;
// literal hashes emitted by the rich writer are escaped and stay ordinary text.
func taskHeading(n ast.Node, src []byte) int {
	if n.Kind() != ast.KindParagraph && n.Kind() != ast.KindTextBlock || n.Lines().Len() != 1 {
		return 0
	}
	box, ok := n.FirstChild().(*east.TaskCheckBox)
	if !ok {
		return 0
	}
	first, ok := box.NextSibling().(*ast.Text)
	if !ok {
		return 0
	}
	line := n.Lines().At(0)
	raw := bytes.TrimRight(src[first.Segment.Start:line.Stop], "\r\n")
	level := 0
	for level < len(raw) && raw[level] == '#' {
		level++
	}
	if level < 1 || level > 6 || level < len(raw) && raw[level] != ' ' && raw[level] != '\t' {
		return 0
	}
	start := level
	for start < len(raw) && (raw[start] == ' ' || raw[start] == '\t') {
		start++
	}
	contentStart := first.Segment.Start + start
	for child := box.NextSibling(); child != nil; child = child.NextSibling() {
		t, ok := child.(*ast.Text)
		if !ok || t.Segment.Start >= contentStart {
			break
		}
		t.Segment.Start = min(t.Segment.Stop, contentStart)
	}
	return level
}

func emptyNestedListUnderline(n ast.Node, src []byte) bool {
	h, ok := n.(*ast.Heading)
	if !ok || h.Level != 2 || h.Lines().Len() == 0 || n.Parent().Kind() != ast.KindListItem {
		return false
	}
	first, last := h.Lines().At(0), h.Lines().At(h.Lines().Len()-1)
	if n.Pos() < first.Start && bytes.Contains(src[n.Pos():first.Start], []byte("#")) {
		return false
	}
	start := last.Stop
	if lf := bytes.IndexByte(src[start:], '\n'); lf >= 0 {
		start += lf + 1
	} else {
		return false
	}
	if start >= len(src) {
		return false
	}
	end := len(src)
	if lf := bytes.IndexByte(src[start:], '\n'); lf >= 0 {
		end = start + lf + 1
	}
	line := string(src[start:end])
	for range quoteNodeDepth(n) {
		line = strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(line, ">") {
			return false
		}
		line = line[1:]
		if strings.HasPrefix(line, " ") {
			line = line[1:]
		}
	}
	return len(line)-len(strings.TrimLeft(line, " \t")) >= 2 && strings.TrimSpace(line) == "-"
}
func rawLines(n ast.Node, src []byte) string {
	var b bytes.Buffer
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		s := lines.At(i)
		b.Write(s.Value(src))
	}
	return b.String()
}

func inline(parent ast.Node, src []byte) (string, []document.Span, []int, []document.Inline, error) {
	var out strings.Builder
	var spans []document.Span
	var hard []int
	var inlines []document.Inline
	var failure error
	var visit func(ast.Node)
	children := func(n ast.Node) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			visit(c)
		}
	}
	visit = func(n ast.Node) {
		start := out.Len()
		sp := document.Span{}
		switch t := n.(type) {
		case *ast.Text:
			value := t.Segment.Value(src)
			if !t.IsRaw() {
				value = []byte(decodeInlineText(value))
			}
			out.Write(value)
			if t.HardLineBreak() {
				hard = append(hard, out.Len())
				out.WriteByte('\n')
			} else if t.SoftLineBreak() {
				out.WriteByte('\n')
			}
			return
		case *ast.String:
			out.Write(t.Value)
			return
		case *ast.CodeSpan:
			var code strings.Builder
			for c := t.FirstChild(); c != nil; c = c.NextSibling() {
				code.Write(c.Text(src))
			}
			out.WriteString(strings.ReplaceAll(code.String(), "\n", " "))
			sp.Code = true
		case *ast.Emphasis:
			children(t)
			if t.Level == 2 {
				sp.Bold = true
			} else {
				sp.Italic = true
			}
		case *east.Strikethrough:
			children(t)
			sp.Strike = true
		case *ast.Link:
			children(t)
			sp.Link = decodeInlineText(t.Destination)
			sp.LinkPresent = sp.Link == ""
			sp.LinkTitle = decodeInlineText(t.Title)
			if out.Len() == start {
				inlines = append(inlines, document.Inline{Offset: start, Kind: document.LinkInline, Source: sp.Link, Title: sp.LinkTitle})
				out.WriteString(document.ObjectText)
				return
			}
		case *ast.AutoLink:
			out.Write(t.Label(src))
			sp.Link = string(t.URL(src))
			if t.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(sp.Link, "mailto:") {
				sp.Link = "mailto:" + sp.Link
			}
		case *east.TaskCheckBox:
			return
		case *ast.Image:
			alt, _, _, objects, err := inline(t, src)
			if err != nil {
				failure = err
				return
			}
			for i := range objects {
				if objects[i].Kind == document.RawInline {
					objects[i].Text = ""
				}
			}
			altDoc := document.Document{Children: []document.Node{{Text: alt, Inlines: objects}}}
			projection := altDoc.Project()
			alt = projection.PlainText(0, len(projection.Text))
			inlines = append(inlines, document.Inline{Offset: start, Kind: document.ImageInline, Source: decodeInlineText(t.Destination), Title: decodeInlineText(t.Title), Text: strings.ReplaceAll(alt, "\n", " ")})
			out.WriteString(document.ObjectText)
			return
		case *ast.RawHTML:
			raw := string(t.Segments.Value(src))
			if parent.Kind() == east.KindTableCell && (strings.EqualFold(raw, "<br>") || strings.EqualFold(raw, "<br/>") || strings.EqualFold(raw, "<br />")) {
				hard = append(hard, out.Len())
				out.WriteByte('\n')
				return
			}
			inlines = append(inlines, document.Inline{Offset: start, Kind: document.RawInline, Text: raw})
			out.WriteString(document.ObjectText)
			return
		default:
			failure = &UnsupportedError{n.Kind().String()}
			return
		}
		sp.Start, sp.End = start, out.Len()
		if sp.End > sp.Start {
			spans = append(spans, sp)
		}
	}
	children(parent)
	node := document.Node{Text: out.String(), Spans: document.NormalizeSpans(out.String(), spans), HardBreaks: hard, Inlines: inlines}
	if converted, ok := htmlconv.MixedInline(node); ok {
		node = converted
	}
	return node.Text, node.Spans, node.HardBreaks, node.Inlines, failure
}

func Export(d document.Document) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	return writeBlocks(d.Children), nil
}

// ExportEditing preserves the additional blank paragraphs used by an editing
// host. Export remains the ordinary Markdown interchange serialization.
func ExportEditing(d document.Document) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	body, nonempty := writeEditingBody(d.Children)
	if nonempty {
		body += "\n"
	}
	return body, nil
}

func isEmptyEditingParagraph(n document.Node) bool {
	return n.Kind == document.Paragraph && n.Text == "" && len(n.Inlines) == 0 && n.Alignment == document.AlignDefault
}

// The returned body has no implicit terminating newline. A separator between
// nonempty blocks takes two newlines; each empty paragraph adds another pair.
func writeEditingBody(ns []document.Node) (string, bool) {
	body, previous, _ := writeEditingBodyWithSlots(ns)
	return body, previous
}

func writeEditingBodyWithSlots(ns []document.Node) (string, bool, map[int]bool) {
	return writeEditingBodyInContext(ns, false)
}

func writeEditingBodyInContext(ns []document.Node, inQuote bool) (string, bool, map[int]bool) {
	var out strings.Builder
	previous, empties := false, 0
	line := 0
	var slots map[int]bool
	addSlots := func() {
		if previous && empties > 0 {
			if slots == nil {
				slots = map[int]bool{}
			}
			for i := 0; i < empties; i++ {
				slots[line+2*(i+1)] = true
			}
		}
	}
	for _, n := range ns {
		if isEmptyEditingParagraph(n) {
			empties++
			continue
		}
		addSlots()
		breaks := EditingBreaks(previous, true, empties)
		out.WriteString(strings.Repeat("\n", breaks))
		line += breaks
		piece := writeNodeInContext(n, true, inQuote)
		out.WriteString(piece)
		line += strings.Count(piece, "\n")
		previous, empties = true, 0
	}
	addSlots()
	out.WriteString(strings.Repeat("\n", EditingBreaks(previous, false, empties)))
	return out.String(), previous, slots
}

func writeBlocks(ns []document.Node) string {
	var parts []string
	for _, n := range ns {
		parts = append(parts, writeNode(n))
	}
	return strings.Join(parts, "\n\n") + trailing(ns)
}
func trailing(ns []document.Node) string {
	if len(ns) > 0 {
		return "\n"
	}
	return ""
}
func writeNode(n document.Node) string {
	return writeNodeForEditing(n, false)
}

func writeNodeForEditing(n document.Node, editing bool) string {
	return writeNodeInContext(n, editing, false)
}

func writeNodeInContext(n document.Node, editing, inQuote bool) string {
	if n.Alignment != document.AlignDefault {
		return htmlconv.Block(n)
	}
	switch n.Kind {
	case document.Paragraph:
		return emitInlineElements(n.Text, n.Spans, n.HardBreaks, n.Inlines)
	case document.Heading:
		if strings.ContainsRune(n.Text, '\n') && n.Level <= 2 {
			underline := "==="
			if n.Level == 2 {
				underline = "---"
			}
			return emitInlineElements(n.Text, n.Spans, n.HardBreaks, n.Inlines) + "\n" + underline
		}
		return strings.Repeat("#", n.Level) + " " + strings.ReplaceAll(emitInlineElements(n.Text, n.Spans, nil, n.Inlines), "\n", "&#10;")
	case document.Rule:
		return "---"
	case document.HTMLBlock:
		return n.Text
	case document.Table:
		if !htmlconv.MarkdownTable(n) {
			return htmlconv.Block(n)
		}
		if editing {
			return writeEditingTable(n)
		}
		return writeTable(n)
	case document.CodeBlock:
		char := "`"
		if strings.Contains(n.Info, "`") {
			char = "~"
		}
		longest, run := 2, 0
		for _, c := range n.Text {
			if string(c) == char {
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
		}
		f := strings.Repeat(char, longest+1)
		body := n.Text
		if body != "" && !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		info := strings.NewReplacer("\\", "\\\\", "&", "&amp;").Replace(n.Info)
		return f + info + "\n" + body + f
	case document.Quote:
		var text string
		var slots map[int]bool
		nestedOnly := editing && len(n.Children) == 1 && n.Children[0].Kind == document.Quote
		if nestedOnly {
			for _, child := range n.Children[0].Children {
				if child.Kind != document.Paragraph {
					nestedOnly = false
					break
				}
			}
		}
		if editing {
			text, _, slots = writeEditingBodyInContext(n.Children, true)
			if len(n.Children) > 1 && isEmptyEditingParagraph(n.Children[len(n.Children)-1]) {
				text += "\n"
			}
			if nestedOnly {
				text += "\n"
			}
		} else {
			text = strings.TrimSuffix(writeBlocks(n.Children), "\n")
		}
		lines := strings.Split(text, "\n")
		for i := range lines {
			if editing && lines[i] == "" && (nestedOnly || i < len(lines)-1) && !slots[i] {
				lines[i] = ">"
			} else {
				lines[i] = "> " + lines[i]
			}
		}
		return strings.Join(lines, "\n")
	case document.BulletList, document.OrderedList:
		var items []string
		// A marker-only nested list cannot interrupt a paragraph in CommonMark;
		// '-' is instead a setext underline. A loose parent preserves both.
		loose := !n.Tight || ListRequiresLooseParent(n)
		if editing {
			loose = !n.Tight || EditingListRequiresLoose(n)
		}
		for i, item := range n.Children {
			marker := "- "
			if n.Marker == '+' || n.Marker == '*' {
				marker = string(n.Marker) + " "
			}
			if n.Kind == document.OrderedList {
				delimiter := byte('.')
				if n.Marker == ')' {
					delimiter = ')'
				}
				marker = fmt.Sprintf("%d%c ", max(0, n.Start)+i, delimiter)
			}
			var children []string
			for _, child := range item.Children {
				value := writeNodeInContext(child, editing, inQuote)
				if len(children) == 0 && child.Kind == document.Rule {
					value = "* * *"
				}
				children = append(children, value)
			}
			uniformBody := false
			for j, child := range item.Children {
				if j > 0 && child.Kind == document.Paragraph && (child.Text != "" || j == len(item.Children)-1 && item.Children[j-1].Kind.IsList()) {
					uniformBody = true
				}
			}
			var content strings.Builder
			ownedBlanks := map[int]bool{}
			line := 0
			for j, child := range children {
				if j > 0 {
					gap := "\n"
					previous, current := item.Children[j-1], item.Children[j]
					paragraphGap := current.Kind == document.Paragraph || j > 1 && previous.Kind == document.Paragraph
					listGap := previous.Kind.IsList() && current.Kind.IsList()
					if !editing && loose || editing && (uniformBody || current.BlankBefore || paragraphGap || listGap) {
						gap = "\n\n"
					}
					// An empty paragraph between child lists owns its indentation.
					// Ordinary gaps around a text continuation stay unindented.
					emptyBeforeList := emptyListParagraph(current) && previous.Kind.IsList() && j+1 < len(item.Children) && item.Children[j+1].Kind.IsList()
					emptyAfterList := emptyListParagraph(previous) && j > 1 && item.Children[j-2].Kind.IsList() && current.Kind.IsList()
					if editing && (listGap || emptyBeforeList || emptyAfterList) {
						for k := 1; k < len(gap); k++ {
							ownedBlanks[line+k] = true
						}
					}
					content.WriteString(gap)
					line += len(gap)
				}
				if editing && emptyListParagraph(item.Children[j]) {
					ownedBlanks[line] = true
				}
				content.WriteString(child)
				line += strings.Count(child, "\n")
			}
			body := content.String()
			if item.Task != document.NotTask {
				mark := "[ ] "
				if item.Task == document.TaskChecked {
					mark = "[x] "
				}
				body = mark + body
			}
			indent := len(marker)
			if item.Task == document.NotTask && len(item.Children) > 1 && item.Children[0].Kind == document.Paragraph && item.Children[0].Text == "" && item.Children[1].Kind.IsList() && (loose || listMarker(n) != listMarker(item.Children[1])) {
				// An empty item followed by a different list marker needs enough
				// indentation to prevent the child becoming a new root list.
				indent = max(indent, 4)
			}
			lines := strings.Split(body, "\n")
			for j := range lines {
				if j == 0 {
					lines[j] = marker + lines[j]
				} else if editing && !inQuote && lines[j] == "" && j < len(lines)-1 && !ownedBlanks[j] {
					lines[j] = ""
				} else {
					lines[j] = strings.Repeat(" ", indent) + lines[j]
				}
			}
			items = append(items, strings.Join(lines, "\n"))
		}
		sep := "\n"
		if loose && (!editing || !editingItemGaps(n)) {
			sep = "\n\n"
		}
		var result strings.Builder
		for i, item := range items {
			if i > 0 {
				if editing && n.Children[i].BlankBefore {
					result.WriteString("\n\n")
				} else {
					result.WriteString(sep)
				}
			}
			result.WriteString(item)
		}
		return result.String()
	}
	return ""
}

func emptyListParagraph(n document.Node) bool {
	return n.Kind == document.Paragraph && n.Text == "" && len(n.Inlines) == 0
}

func editingItemGaps(list document.Node) bool {
	for i, item := range list.Children {
		if i > 0 && item.BlankBefore {
			return true
		}
		for j, child := range item.Children {
			if j == 0 {
				continue
			}
			previous := item.Children[j-1]
			if child.BlankBefore || previous.Kind.IsList() && child.Kind.IsList() {
				return true
			}
			// Exiting the final child list makes a uniform loose group. An
			// interior empty continuation changes only its own item spacing.
			trailingChildExit := child.Text == "" && j == len(item.Children)-1 && previous.Kind.IsList()
			if child.Kind == document.Paragraph && !trailingChildExit {
				return true
			}
		}
	}
	return false
}

func listMarker(list document.Node) byte {
	if list.Kind == document.OrderedList {
		if list.Marker == ')' {
			return ')'
		}
		return '.'
	}
	if list.Marker == '+' || list.Marker == '*' {
		return list.Marker
	}
	return '-'
}

// ListRequiresLooseParent reports the CommonMark ambiguity where an empty
// nested list immediately follows a paragraph. A blank separator is necessary
// to retain the child list instead of parsing a heading or continuation text.
func ListRequiresLooseParent(list document.Node) bool {
	if !list.Kind.IsList() {
		return false
	}
	for _, item := range list.Children {
		for i := 1; i < len(item.Children); i++ {
			previous, child := item.Children[i-1], item.Children[i]
			if previous.Kind == document.Paragraph && child.Kind == document.Paragraph {
				return true
			}
			if previous.Kind != document.Paragraph || previous.Text == "" || !child.Kind.IsList() || len(child.Children) == 0 {
				continue
			}
			first := child.Children[0]
			if first.Task == document.NotTask && len(first.Children) > 0 && first.Children[0].Kind == document.Paragraph && first.Children[0].Text == "" && first.Children[0].Alignment == document.AlignDefault && len(first.Children[0].Inlines) == 0 {
				return true
			}
		}
	}
	return false
}

// Goldmark's writer resolves escapes and entities in one pass. Resolving them
// separately would turn an escaped ampersand into an unintended character entity.
func decodeInlineText(source []byte) string {
	// Goldmark's writer and HTML unescaping leave ordinary text untouched.
	// Avoid allocating a buffered writer for every such inline node.
	if !bytes.ContainsAny(source, "\\&\x00") {
		return string(source)
	}
	var out bytes.Buffer
	writer := bufio.NewWriter(&out)
	rendererhtml.DefaultWriter.Write(writer, source)
	_ = writer.Flush()
	return stdhtml.UnescapeString(out.String())
}

// EditingListRequiresLoose describes paragraph boundaries, independently of
// marker-only child lists accepted by the editing parser.
func EditingListRequiresLoose(list document.Node) bool {
	if !list.Kind.IsList() {
		return false
	}
	for at, item := range list.Children {
		if at > 0 && item.BlankBefore {
			return true
		}
		for i, n := range item.Children {
			if i > 0 && (n.Kind == document.Paragraph || n.BlankBefore) {
				return true
			}
		}
	}
	return false
}

package htmlconv

import (
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/yuin/goldmark/util"
)

func attribute(name, value string) string {
	return " " + name + "=\"" + html.EscapeString(value) + "\""
}

type mark struct{ open, close string }

func inlineURL(value string, escapeURLs bool) string {
	if escapeURLs {
		return string(util.URLEscape([]byte(value), false))
	}
	return value
}

func marks(n document.Node, a, b int, escapeURLs bool) []mark {
	var bold, italic, strike, underline, code bool
	var link *document.Span
	var colors document.Span
	var retained []document.Span
	for i := range n.Spans {
		s := &n.Spans[i]
		if s.Start <= a && s.End >= b {
			if s.RawHTMLOpen != "" {
				retained = append(retained, *s)
			}
			if s.Foreground.Set {
				colors.Foreground = s.Foreground
			}
			if s.Background.Set {
				colors.Background = s.Background
			}
			bold = bold || s.Bold
			italic = italic || s.Italic
			strike = strike || s.Strike
			underline = underline || s.Underline
			code = code || s.Code
			if s.HasLink() {
				link = s
			}
		}
	}
	var out []mark
	slices.SortStableFunc(retained, func(a, b document.Span) int { return a.RawHTMLDepth - b.RawHTMLDepth })
	for _, s := range retained {
		out = append(out, mark{s.RawHTMLOpen, s.RawHTMLClose})
	}
	if link != nil {
		open := "<a" + attribute("href", inlineURL(link.Link, escapeURLs))
		if link.LinkTitle != "" {
			open += attribute("title", link.LinkTitle)
		}
		out = append(out, mark{open + ">", "</a>"})
	}
	if colors.Foreground.Set || colors.Background.Set {
		out = append(out, mark{ColorOpen(colors), "</span>"})
	}
	for _, v := range []struct {
		on  bool
		tag string
	}{{bold, "strong"}, {italic, "em"}, {strike, "del"}, {underline, "u"}, {code, "code"}} {
		if v.on {
			out = append(out, mark{"<" + v.tag + ">", "</" + v.tag + ">"})
		}
	}
	return out
}

const softBreakEntity = "&#10;"

// In preserved whitespace, the data value keeps the LF and the visible text
// supplies a literal space.
const softBreakHTML = `<data value="` + softBreakEntity + `"> </data>`

// Inline emits normalized HTML from the same mark set used by native painting.
func Inline(n document.Node) string {
	return writeInline(n, true)
}

func writeInline(n document.Node, escapeURLs bool) string {
	points := []int{0, len(n.Text)}
	for _, s := range n.Spans {
		points = append(points, s.Start, s.End)
	}
	objects := map[int]document.Inline{}
	for _, in := range n.Inlines {
		points = append(points, in.Offset, in.Offset+len(document.ObjectText))
		objects[in.Offset] = in
	}
	slices.Sort(points)
	points = slices.Compact(points)
	hard := map[int]bool{}
	for _, p := range n.HardBreaks {
		hard[p] = true
	}
	softBreak := softBreakEntity
	if strings.ContainsRune(n.Text, '\n') && needsPreservedSpace(n.Text) {
		softBreak = softBreakHTML
	}
	var out strings.Builder
	var stack []mark
	for i := 0; i+1 < len(points); i++ {
		a, b := points[i], points[i+1]
		if a == b {
			continue
		}
		next := marks(n, a, b, escapeURLs)
		same := 0
		for same < len(stack) && same < len(next) && stack[same] == next[same] {
			same++
		}
		for j := len(stack) - 1; j >= same; j-- {
			out.WriteString(stack[j].close)
		}
		stack = stack[:same]
		for _, m := range next[same:] {
			out.WriteString(m.open)
			stack = append(stack, m)
		}
		if in, ok := objects[a]; ok {
			if in.Kind == document.LinkInline {
				out.WriteString("<a" + attribute("href", inlineURL(in.Source, escapeURLs)))
				if in.Title != "" {
					out.WriteString(attribute("title", in.Title))
				}
				out.WriteString("></a>")
			} else if in.Kind == document.RawInline {
				out.WriteString(in.Text)
			} else {
				out.WriteString(writeImage(in, escapeURLs))
			}
			continue
		}
		for at := a; at < b; {
			lf := strings.IndexByte(n.Text[at:b], '\n')
			if lf < 0 {
				out.WriteString(escapeText(n.Text[at:b]))
				break
			}
			end := at + lf
			out.WriteString(escapeText(n.Text[at:end]))
			if hard[end] {
				out.WriteString("<br>")
			} else {
				out.WriteString(softBreak)
			}
			at = end + 1
		}
	}
	for j := len(stack) - 1; j >= 0; j-- {
		out.WriteString(stack[j].close)
	}
	return out.String()
}

func Image(in document.Inline) string {
	return writeImage(in, true)
}

func writeImage(in document.Inline, escapeURLs bool) string {
	out := "<img" + attribute("src", inlineURL(in.Source, escapeURLs))
	if in.Width > 0 {
		out += attribute("width", strconv.Itoa(in.Width))
	}
	if in.Height > 0 {
		out += attribute("height", strconv.Itoa(in.Height))
	}
	if !in.AltOmitted {
		out += attribute("alt", in.Text)
	}
	if in.Title != "" {
		out += attribute("title", in.Title)
	}
	return out + ">"
}

func Blocks(ns []document.Node) string {
	if len(ns) == 1 && ns[0].Kind == document.Paragraph && ns[0].Text == "" && ns[0].Alignment == document.AlignDefault {
		return ""
	}
	var out strings.Builder
	for _, n := range ns {
		value := Block(n)
		out.WriteString(value)
		if !strings.HasSuffix(value, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
func Block(n document.Node) string {
	literal := n.Text
	if n.Kind == document.CodeBlock {
		literal = escapeText(literal)
	}
	switch n.Kind {
	case document.Paragraph:
		return "<p" + presentationAttributes(n) + ">" + Inline(n) + "</p>"
	case document.Heading:
		tag := "h" + strconv.Itoa(n.Level)
		return "<" + tag + presentationAttributes(n) + ">" + Inline(n) + "</" + tag + ">"
	case document.Rule:
		return "<hr>"
	case document.HTMLBlock:
		return n.Text
	case document.CodeBlock:
		attrs := ""
		if fields := strings.Fields(n.Info); len(fields) > 0 {
			attrs = attribute("class", "language-"+fields[0])
			if n.Info != fields[0] {
				attrs += attribute("title", n.Info)
			}
		}
		return "<pre><code" + attrs + ">" + literal + "</code></pre>"
	case document.Quote:
		return "<blockquote>\n" + Blocks(n.Children) + "</blockquote>"
	case document.BulletList, document.OrderedList:
		tag, attrs := "ul", ""
		if n.Kind == document.OrderedList {
			tag = "ol"
			if n.Start != 1 {
				attrs = attribute("start", strconv.Itoa(n.Start))
			}
		}
		var out strings.Builder
		out.WriteString("<" + tag + attrs + ">\n")
		for _, item := range n.Children {
			out.WriteString("<li>")
			if item.Task != document.NotTask {
				out.WriteString("<input type=\"checkbox\" disabled")
				if item.Task == document.TaskChecked {
					out.WriteString(" checked")
				}
				out.WriteString("> ")
			}
			for i, child := range item.Children {
				if len(item.Children) == 1 && child.Kind == document.Paragraph && child.Text == "" {
					continue
				}
				if i == 0 && child.Kind == document.Paragraph && child.Text == "" && child.Alignment == document.AlignDefault && len(child.Inlines) == 0 && len(item.Children) > 1 && item.Children[1].Kind.IsList() {
					continue // Editable placeholder for a marker-only parent item.
				}
				if n.Tight && child.Kind == document.Paragraph {
					out.WriteString(Inline(child))
				} else {
					out.WriteString(Block(child))
					out.WriteByte('\n')
				}
			}
			out.WriteString("</li>\n")
		}
		out.WriteString("</" + tag + ">")
		return out.String()
	case document.Table:
		var out strings.Builder
		out.WriteString("<table>\n")
		for _, row := range n.Children {
			out.WriteString("<tr>")
			for i, cell := range row.Children {
				tag := "td"
				if cell.Header {
					tag = "th"
				}
				out.WriteString("<" + tag)
				align := ""
				switch n.Alignments[i] {
				case document.AlignLeft:
					align = "left"
				case document.AlignCenter:
					align = "center"
				case document.AlignRight:
					align = "right"
				}
				if align != "" {
					out.WriteString(attribute("align", align))
				}
				out.WriteString(presentationAttributes(cell) + ">" + Inline(cell) + "</" + tag + ">")
			}
			out.WriteString("</tr>\n")
		}
		out.WriteString("</table>")
		return out.String()
	}
	return ""
}

// MarkdownTable reports whether GFM can represent every header cell exactly.
func MarkdownTable(n document.Node) bool {
	for r, row := range n.Children {
		for _, cell := range row.Children {
			if cell.Header != (r == 0) {
				return false
			}
		}
	}
	return true
}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escapeText(s string) string { return textEscaper.Replace(s) }

func alignmentAttribute(a document.Alignment) string {
	switch a {
	case document.AlignLeft:
		return attribute("align", "left")
	case document.AlignCenter:
		return attribute("align", "center")
	case document.AlignRight:
		return attribute("align", "right")
	}
	return ""
}

func presentationAttributes(n document.Node) string {
	attrs := alignmentAttribute(n.Alignment)
	if needsPreservedSpace(n.Text) {
		attrs += attribute("style", "white-space: pre-wrap")
	}
	return attrs
}

func needsPreservedSpace(text string) bool {
	return strings.ContainsRune(text, '\t') || strings.Contains(text, "  ") ||
		strings.Contains(text, " \n") || strings.Contains(text, "\n ") ||
		strings.Contains(text, "\n\n") || strings.Trim(text, " \n") != text
}

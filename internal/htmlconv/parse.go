// Package htmlconv implements the shared, bounded HTML interchange vocabulary.
// It owns no GUI state. Unsupported subtrees retain their source as atomic data.
package htmlconv

import (
	"errors"
	"image/color"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"golang.org/x/net/html"
)

type element struct {
	name                string
	text                string
	attrs               []html.Attribute
	children            []*element
	start, end          int
	openEnd, closeStart int
	textNode            bool
}

var errUnsupported = errors.New("html: unsupported region")

func isVoid(name string) bool {
	return strings.Contains(" area base br col embed hr img input link meta param source track wbr ", " "+name+" ")
}
func isBlock(name string) bool {
	return strings.Contains(" p div h1 h2 h3 h4 h5 h6 pre blockquote ul ol li hr table thead tbody tfoot tr th td script style html head body ", " "+name+" ")
}

// The tokenizer gives decoded values and exact source slices. Requiring balanced
// regions avoids silently accepting DOM repairs that discard or move source.
func tree(src string) ([]*element, error) {
	z := html.NewTokenizer(strings.NewReader(src))
	root := &element{}
	stack := []*element{root}
	at := 0
	for {
		kind := z.Next()
		start := at
		at += len(z.Raw())
		if kind == html.ErrorToken {
			if z.Err() != io.EOF {
				return nil, z.Err()
			}
			if len(stack) != 1 {
				return nil, errUnsupported
			}
			return root.children, nil
		}
		t := z.Token()
		if kind == html.SelfClosingTagToken && !isVoid(t.Data) {
			return nil, errUnsupported
		}
		if kind == html.EndTagToken {
			if len(stack) == 1 || stack[len(stack)-1].name != t.Data {
				return nil, errUnsupported
			}
			stack[len(stack)-1].end = at
			stack[len(stack)-1].closeStart = start
			stack = stack[:len(stack)-1]
			continue
		}
		n := &element{name: t.Data, attrs: t.Attr, start: start, end: at, openEnd: at, closeStart: at}
		if kind == html.TextToken {
			n.name = ""
			n.text = t.Data
			n.textNode = true
		}
		if kind == html.CommentToken || kind == html.DoctypeToken {
			n.name = "!raw"
		}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, n)
		if kind == html.StartTagToken && !isVoid(n.name) {
			stack = append(stack, n)
		}
	}
}

func attr(n *element, name string) string {
	for _, a := range n.attrs {
		if a.Namespace == "" && a.Key == name {
			return a.Val
		}
	}
	return ""
}
func attrsOnly(n *element, names ...string) bool {
	seen := map[string]bool{}
	for _, a := range n.attrs {
		if a.Namespace != "" || seen[a.Key] {
			return false
		}
		seen[a.Key] = true
		ok := false
		for _, name := range names {
			ok = ok || name == a.Key
		}
		if !ok {
			return false
		}
	}
	return true
}
func raw(src string, n *element) string { return src[n.start:n.end] }
func normalize(src string) string {
	return strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
}

// Parse imports a body fragment. A malformed or unrepresentable whole fragment
// stays source; individual unsupported, balanced subtrees also stay source.
func Parse(src string) ([]document.Node, error) {
	if !utf8.ValidString(src) {
		return nil, errors.New("html: invalid UTF-8")
	}
	src = normalize(src)
	ns, err := tree(src)
	if err != nil {
		return []document.Node{{Kind: document.HTMLBlock, Text: src}}, nil
	}
	return blocks(src, ns), nil
}

// MarkdownBlock only converts complete, supported HTML roots. Source text
// following a raw HTML root belongs to that same CommonMark HTML block and
// must not accidentally become a new Markdown paragraph or directive.
func MarkdownBlock(src string) ([]document.Node, error) {
	ns, err := tree(src)
	if err != nil {
		return []document.Node{{Kind: document.HTMLBlock, Text: src}}, nil
	}
	for _, n := range ns {
		if n.textNode {
			if !htmlSpace(n.text) {
				return []document.Node{{Kind: document.HTMLBlock, Text: src}}, nil
			}
			continue
		}
		if n.name == "!raw" || n.name == "script" || n.name == "style" {
			return []document.Node{{Kind: document.HTMLBlock, Text: src}}, nil
		}
	}
	return Parse(src)
}

func blocks(src string, ns []*element) []document.Node {
	var out []document.Node
	var group []*element
	flush := func() {
		if len(group) == 0 {
			return
		}
		b := inlineNodes(src, group, false)
		group = nil
		if b.Text != "" {
			out = append(out, b)
		}
	}
	for _, n := range ns {
		if !isBlock(n.name) && (n.textNode || inlineTag(n.name)) {
			group = append(group, n)
			continue
		}
		flush()
		converted, err := block(src, n)
		if err != nil {
			out = append(out, document.Node{Kind: document.HTMLBlock, Text: raw(src, n)})
		} else {
			out = append(out, converted...)
		}
	}
	flush()
	return out
}
func block(src string, n *element) ([]document.Node, error) {
	if n.textNode {
		return []document.Node{inlineNodes(src, []*element{n}, false)}, nil
	}
	b := document.Node{}
	switch n.name {
	case "p", "div":
		align, ok := blockAlignment(n)
		if !ok {
			return nil, errUnsupported
		}
		if n.name == "div" {
			children := blocks(src, n.children)
			if len(children) == 0 {
				children = []document.Node{{Kind: document.Paragraph}}
			}
			if !inheritAlignment(children, align) {
				return nil, errUnsupported
			}
			return children, nil
		}
		for _, c := range n.children {
			if isBlock(c.name) {
				return nil, errUnsupported
			}
		}
		b = inlineNodes(src, n.children, preservesSpace(n))
		b.Alignment = align
	case "h1", "h2", "h3", "h4", "h5", "h6":
		align, ok := blockAlignment(n)
		if !ok {
			return nil, errUnsupported
		}
		for _, c := range n.children {
			if isBlock(c.name) {
				return nil, errUnsupported
			}
		}
		b = inlineNodes(src, n.children, preservesSpace(n))
		b.Kind = document.Heading
		b.Level = int(n.name[1] - '0')
		b.Alignment = align
	case "hr":
		if !attrsOnly(n) {
			return nil, errUnsupported
		}
		b.Kind = document.Rule
	case "blockquote":
		if !attrsOnly(n) {
			return nil, errUnsupported
		}
		b.Kind = document.Quote
		b.Children = blocks(src, n.children)
		if len(b.Children) == 0 {
			b.Children = []document.Node{{Kind: document.Paragraph}}
		}
	case "ul", "ol":
		if !attrsOnly(n, "start", "data-markdoc-tight") {
			return nil, errUnsupported
		}
		b.Kind = document.BulletList
		b.Marker = '-'
		if n.name == "ol" {
			b.Kind = document.OrderedList
			b.Marker = '.'
			b.Start = 1
			if attr(n, "start") != "" {
				v, err := strconv.Atoi(attr(n, "start"))
				if err != nil || v < 0 || v > 999999999 {
					return nil, errUnsupported
				}
				b.Start = v
			}
		} else if hasAttr(n, "start") {
			return nil, errUnsupported
		}
		b.Tight = true
		for _, c := range n.children {
			if c.textNode && htmlSpace(c.text) {
				continue
			}
			if c.name != "li" || !attrsOnly(c) {
				return nil, errUnsupported
			}
			item := document.Node{Kind: document.ListItem}
			children, task := taskChildren(c.children)
			item.Task = task

			item.Children = blocks(src, children)
			if len(item.Children) == 0 {
				item.Children = []document.Node{{Kind: document.Paragraph}}
			}
			for _, child := range children {
				if child.name == "p" {
					b.Tight = false
				}
			}
			b.Children = append(b.Children, item)
		}
		if len(b.Children) == 0 {
			return nil, errUnsupported
		}
		if value := attr(n, "data-markdoc-tight"); value != "" {
			if value != "true" && value != "false" {
				return nil, errUnsupported
			}
			b.Tight = value == "true"
			if !b.Tight {
				for i := 1; i < len(b.Children); i++ {
					b.Children[i].BlankBefore = true
				}
			}
		}
	case "pre":
		if !attrsOnly(n, "data-markdoc-html") {
			return nil, errUnsupported
		}
		b.Kind = document.CodeBlock
		children := n.children
		if len(children) == 1 && children[0].name == "code" {
			code := children[0]
			if !attrsOnly(code, "class", "title", "data-markdoc-info") {
				return nil, errUnsupported
			}
			class := attr(code, "class")
			if class != "" {
				if !strings.HasPrefix(class, "language-") || len(strings.Fields(class)) != 1 {
					return nil, errUnsupported
				}
				b.Info = strings.TrimPrefix(class, "language-")
				if b.Info == "" {
					return nil, errUnsupported
				}
			}
			info := attr(code, "data-markdoc-info")
			if info == "" {
				info = attr(code, "title")
			}
			if info != "" {
				if strings.ContainsAny(info, "\r\n") {
					return nil, errUnsupported
				}
				fields := strings.Fields(info)
				if len(fields) == 0 || class != "language-"+fields[0] {
					return nil, errUnsupported
				}
				b.Info = info
			}
			children = code.children
		}
		for _, c := range children {
			if !c.textNode {
				return nil, errUnsupported
			}
			b.Text += c.text
		}
		// HTML ignores one immediate newline after a pre opening tag.
		if len(n.children) > 0 && n.children[0].textNode {
			b.Text = strings.TrimPrefix(b.Text, "\n")
		}
		if value := attr(n, "data-markdoc-html"); value != "" {
			if value != "true" {
				return nil, errUnsupported
			}
			b.Kind, b.Info = document.HTMLBlock, ""
		}
	case "table":
		return table(src, n)
	default:
		return nil, errUnsupported
	}
	return []document.Node{b}, nil
}
func hasAttr(n *element, key string) bool {
	for _, a := range n.attrs {
		if a.Key == key {
			return true
		}
	}
	return false
}
func checkbox(n *element) bool {
	return n.name == "input" && attrsOnly(n, "type", "checked", "disabled") && strings.EqualFold(attr(n, "type"), "checkbox") && hasAttr(n, "disabled")
}
func inlineTag(name string) bool {
	return strings.Contains(" strong b em i del s strike u code span font time data a img br ", " "+name+" ")
}

type inlineBuilder struct {
	node         document.Node
	preserve     bool
	pendingSpace string
	pendingMark  document.Span
	markupDepth  int
}

func (b *inlineBuilder) text(s string, sp document.Span) {
	if b.preserve {
		b.append(s, sp)
		return
	}
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			b.space(" ", sp)
			continue
		}
		b.flush()
		b.append(string(r), sp)
	}
}

func (b *inlineBuilder) space(value string, sp document.Span) {
	if b.pendingSpace == "" && b.node.Text != "" && !strings.HasSuffix(b.node.Text, "\n") {
		b.pendingSpace, b.pendingMark = value, sp
	}
}

func (b *inlineBuilder) sourceText(src string, n *element, sp document.Span) {
	spelling := raw(src, n)
	if b.preserve || !strings.ContainsRune(n.text, '\n') || !strings.Contains(spelling, softBreakEntity) {
		b.text(n.text, sp)
		return
	}
	// A newline reference in ordinary flow is collapsible whitespace. Keep
	// its LF when it supplies the space between two visible runs.
	for {
		part, rest, found := strings.Cut(spelling, softBreakEntity)
		b.text(html.UnescapeString(part), sp)
		if !found {
			return
		}
		b.space("\n", sp)
		spelling = rest
	}
}
func (b *inlineBuilder) append(s string, sp document.Span) {
	if s == "" {
		return
	}
	sp.Start = len(b.node.Text)
	b.node.Text += s
	sp.End = len(b.node.Text)
	b.node.Spans = append(b.node.Spans, sp)
}
func (b *inlineBuilder) flush() {
	if b.pendingSpace != "" {
		b.append(b.pendingSpace, b.pendingMark)
		b.pendingSpace = ""
	}
}
func (b *inlineBuilder) object(in document.Inline, sp document.Span) {
	b.flush()
	in.Offset = len(b.node.Text)
	b.node.Inlines = append(b.node.Inlines, in)
	b.append(document.ObjectText, sp)
}
func (b *inlineBuilder) visit(src string, n *element, sp document.Span) {
	if n.textNode {
		b.sourceText(src, n, sp)
		return
	}
	if n.name == "code" && attr(n, "data-markdoc-raw") == "true" && attrsOnly(n, "data-markdoc-raw") {
		var literal strings.Builder
		valid := true
		for _, child := range n.children {
			valid = valid && child.textNode
			literal.WriteString(child.text)
		}
		if valid && literal.Len() > 0 {
			b.object(document.Inline{Kind: document.RawInline, Text: literal.String()}, sp)
			return
		}
	}
	valid := true
	retainMarkup := false
	markupOpen := src[n.start:n.openEnd]
	parentMarks := sp
	switch n.name {
	case "strong", "b":
		valid = attrsOnly(n)
		sp.Bold = true
	case "em", "i":
		valid = attrsOnly(n)
		sp.Italic = true
	case "del", "s", "strike":
		valid = attrsOnly(n)
		sp.Strike = true
	case "u":
		valid = attrsOnly(n)
		sp.Underline = true
	case "span":
		valid = attrsOnly(n, "style", "title")
		if hasAttr(n, "style") {
			valid = valid && applyColorStyle(attr(n, "style"), &sp)
			if hasAttr(n, "title") {
				// Keep neutral metadata independently of visual marks so that
				// clearing color cannot restore it from a retained style attribute.
				retainMarkup = true
				markupOpen = `<span title="` + html.EscapeString(attr(n, "title")) + `">`
			}
		} else {
			retainMarkup = true
		}
	case "mark":
		valid = attrsOnly(n)
		sp.Foreground = document.Color(color.NRGBA{A: 255})
		sp.Background = document.Color(color.NRGBA{R: 255, G: 255, A: 255})
	case "font":
		valid = attrsOnly(n, "color")
		if hasAttr(n, "color") {
			color, ok := fontColor(attr(n, "color"))
			valid = valid && ok
			if ok {
				sp.Foreground = document.Color(color)
			}
		} else {
			retainMarkup = true
		}
	case "time":
		valid = attrsOnly(n, "datetime", "title")
		retainMarkup = true
	case "data":
		if attr(n, "value") == "\n" && attrsOnly(n, "value") && len(n.children) == 1 && n.children[0].text == " " {
			b.flush()
			b.append("\n", sp)
			return
		}
		valid = attrsOnly(n, "value", "title")
		retainMarkup = true
	case "code":
		valid = attrsOnly(n)
		for _, c := range n.children {
			valid = valid && c.textNode && !strings.ContainsRune(c.text, '\n')
		}
		sp.Code = true
	case "a":
		valid = attrsOnly(n, "href", "title") && !sp.HasLink() && hasAttr(n, "href")
		valid = valid && !strings.ContainsAny(attr(n, "href")+attr(n, "title"), "\r\n")
		sp.Link = attr(n, "href")
		sp.LinkPresent = sp.Link == ""
		sp.LinkTitle = attr(n, "title")
		if valid && len(n.children) == 0 {
			b.object(document.Inline{Kind: document.LinkInline, Source: sp.Link, Title: sp.LinkTitle}, parentMarks)
			return
		}
	case "img":
		w, wok := imageDimension(n, "width")
		h, hok := imageDimension(n, "height")
		if attrsOnly(n, "src", "alt", "title", "width", "height") && hasAttr(n, "src") && wok && hok && !strings.ContainsAny(attr(n, "src")+attr(n, "title"), "\r\n") {
			b.object(document.Inline{Kind: document.ImageInline, Source: attr(n, "src"), Text: attr(n, "alt"), Title: attr(n, "title"), AltOmitted: !hasAttr(n, "alt"), Width: w, Height: h}, sp)
			return
		}
		valid = false
	case "br":
		if attrsOnly(n) {
			b.pendingSpace = ""
			b.node.HardBreaks = append(b.node.HardBreaks, len(b.node.Text))
			b.append("\n", sp)
			return
		}
		valid = false
	default:
		valid = false
	}
	if isBlock(n.name) {
		valid = false
	}
	if !valid || len(n.children) == 0 {
		b.object(document.Inline{Kind: document.RawInline, Text: raw(src, n)}, parentMarks)
		return
	}
	if retainMarkup {
		before := *b
		b.flush()
		start, depth := len(b.node.Text), b.markupDepth
		b.markupDepth++
		for _, c := range n.children {
			b.visit(src, c, sp)
		}
		b.markupDepth--
		if start == len(b.node.Text) {
			// Empty/whitespace-only wrappers have no representable text range.
			// Preserve their entire source instead of losing their attributes.
			*b = before
			b.object(document.Inline{Kind: document.RawInline, Text: raw(src, n)}, parentMarks)
			return
		}
		b.node.Spans = append(b.node.Spans, document.Span{
			Start: start, End: len(b.node.Text),
			RawHTMLOpen: markupOpen, RawHTMLClose: src[n.closeStart:n.end], RawHTMLDepth: depth,
		})
		return
	}
	for _, c := range n.children {
		b.visit(src, c, sp)
	}
}
func inlineNodes(src string, ns []*element, preserve bool) document.Node {
	b := inlineBuilder{node: document.Node{Kind: document.Paragraph}, preserve: preserve}
	for _, n := range ns {
		b.visit(src, n, document.Span{})
	}
	b.node.Spans = document.NormalizeSpans(b.node.Text, b.node.Spans)
	return b.node
}

// MixedInline reuses the same converter for Markdown inline trees. Existing
// Markdown text/soft breaks are preserved; unmatched tags stay original atoms.
func MixedInline(n document.Node) (document.Node, bool) {
	found := false
	for _, in := range n.Inlines {
		if in.Kind == document.RawInline {
			if !strings.HasPrefix(in.Text, "<") {
				return n, false
			}
			found = true
		}
	}
	if !found {
		return n, false
	}
	// This HTML is only an internal bridge for adapting inline tags. Retain
	// Markdown destinations byte-for-byte; URL encoding here would change
	// image/link metadata merely because another run contains an HTML tag.
	src := writeInline(n, false)
	ns, err := tree(src)
	if err != nil {
		return n, false
	}
	var unsafeDirective func([]*element) bool
	unsafeDirective = func(nodes []*element) bool {
		for _, c := range nodes {
			// Comments have an exact token boundary. Other directives (notably
			// CDATA-like input) can be split by HTML tokenization, so leave the
			// original Markdown inline atoms alone in that case.
			if (c.name == "!raw" && !strings.HasPrefix(raw(src, c), "<!--")) || unsafeDirective(c.children) {
				return true
			}
		}
		return false
	}
	if unsafeDirective(ns) {
		return n, false
	}
	for _, c := range ns {
		if isBlock(c.name) {
			return n, false
		}
	}
	out := inlineNodes(src, ns, true)
	out.Kind = n.Kind
	out.Level = n.Level
	out.Header = n.Header
	out.Alignment = n.Alignment
	return out, true
}

func imageDimension(n *element, key string) (int, bool) {
	if !hasAttr(n, key) {
		return 0, true
	}
	v := strings.TrimSpace(attr(n, key))
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	value, err := strconv.Atoi(v)
	return value, err == nil && value > 0 && value <= 1<<20
}

func blockAlignment(n *element) (document.Alignment, bool) {
	if !attrsOnly(n, "align", "style", "data-markdoc-preserve") {
		return 0, false
	}
	value := strings.ToLower(strings.TrimSpace(attr(n, "align")))
	if hasAttr(n, "style") {
		var ok bool
		cssValue, valid := CellStyle(attr(n, "style"))
		ok = valid
		if cssValue != "" {
			value = cssValue
		}
		if !ok {
			return 0, false
		}
	}
	switch value {
	case "":
		return document.AlignDefault, !hasAttr(n, "align")
	case "left":
		return document.AlignLeft, true
	case "center":
		return document.AlignCenter, true
	case "right":
		return document.AlignRight, true
	}
	return 0, false
}

func inheritAlignment(ns []document.Node, align document.Alignment) bool {
	if align == document.AlignDefault {
		return true
	}
	for i := range ns {
		n := &ns[i]
		switch n.Kind {
		case document.Paragraph, document.Heading:
			if n.Alignment == document.AlignDefault {
				n.Alignment = align
			}
		case document.Quote, document.BulletList, document.OrderedList, document.ListItem:
			if !inheritAlignment(n.Children, align) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func table(src string, n *element) ([]document.Node, error) {
	if !attrsOnly(n) {
		return nil, errUnsupported
	}
	var rows []*element
	for _, c := range n.children {
		if c.textNode && htmlSpace(c.text) {
			continue
		}
		if c.name == "thead" || c.name == "tbody" || c.name == "tfoot" {
			if !attrsOnly(c) {
				return nil, errUnsupported
			}
			for _, r := range c.children {
				if r.textNode && htmlSpace(r.text) {
					continue
				}
				rows = append(rows, r)
			}
		} else {
			rows = append(rows, c)
		}
	}
	b := document.Node{Kind: document.Table}
	for _, r := range rows {
		if r.name != "tr" || !attrsOnly(r) {
			return nil, errUnsupported
		}
		row := document.Node{Kind: document.TableRow}
		var aligns []document.Alignment
		for _, c := range r.children {
			if c.textNode && htmlSpace(c.text) {
				continue
			}
			if c.name != "td" && c.name != "th" || !attrsOnly(c, "align", "style", "data-markdoc-preserve") {
				return nil, errUnsupported
			}
			for _, child := range c.children {
				if isBlock(child.name) {
					return nil, errUnsupported
				}
			}
			cell := inlineNodes(src, c.children, preservesSpace(c))
			cell.Kind = document.TableCell
			cell.Header = c.name == "th"
			align := document.AlignDefault
			value := strings.ToLower(attr(c, "align"))
			if css := attr(c, "style"); css != "" {
				var ok bool
				styleValue, valid := CellStyle(css)
				ok = valid
				if styleValue != "" {
					value = styleValue
				}
				if !ok {
					return nil, errUnsupported
				}
			}
			switch value {
			case "":
			case "left":
				align = document.AlignLeft
			case "center":
				align = document.AlignCenter
			case "right":
				align = document.AlignRight
			default:
				return nil, errUnsupported
			}
			aligns = append(aligns, align)
			row.Children = append(row.Children, cell)
		}
		if len(row.Children) == 0 {
			return nil, errUnsupported
		}
		if len(b.Children) == 0 {
			b.Alignments = aligns
		} else {
			if len(aligns) != len(b.Alignments) {
				return nil, errUnsupported
			}
			for i, a := range aligns {
				if a != b.Alignments[i] {
					return nil, errUnsupported
				}
			}
		}
		b.Children = append(b.Children, row)
	}
	if len(b.Children) == 0 {
		return nil, errUnsupported
	}
	return []document.Node{b}, nil
}

func htmlSpace(s string) bool { return strings.Trim(s, " \t\r\n\f") == "" }

// CellStyle accepts alignment and the standard whitespace presentation needed
// by explicitly formatted HTML. Unsupported CSS stays literal source.
func CellStyle(css string) (string, bool) {
	value := ""
	space := false
	for _, part := range strings.Split(css, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		key, v, ok := strings.Cut(part, ":")
		if !ok {
			return "", false
		}
		key = strings.ToLower(strings.TrimSpace(key))
		v = strings.ToLower(strings.TrimSpace(v))
		if key == "white-space" && (v == "pre-wrap" || v == "pre" || v == "break-spaces") {
			space = true
			continue
		}
		if key != "text-align" || value != "" || (v != "left" && v != "center" && v != "right") {
			return "", false
		}
		value = v
	}
	return value, value != "" || space
}

func taskChildren(children []*element) ([]*element, document.TaskState) {
	first := 0
	for first < len(children) && children[first].textNode && htmlSpace(children[first].text) {
		first++
	}
	if first == len(children) {
		return children, document.NotTask
	}
	n := children[first]
	if n.name == "p" && attrsOnly(n) {
		inner, task := taskChildren(n.children)
		if task == document.NotTask {
			return children, task
		}
		copy := *n
		copy.children = inner
		out := append([]*element{}, children...)
		out[first] = &copy
		return out, task
	}
	if !checkbox(n) {
		return children, document.NotTask
	}
	task := document.TaskUnchecked
	if hasAttr(n, "checked") {
		task = document.TaskChecked
	}
	out := append([]*element{}, children[first+1:]...)
	if len(out) > 0 && out[0].textNode {
		copy := *out[0]
		copy.text = strings.TrimPrefix(copy.text, " ")
		out[0] = &copy
	}
	return out, task
}

func preservesSpace(n *element) bool {
	if attr(n, "data-markdoc-preserve") == "true" {
		return true
	}
	for _, decl := range strings.Split(attr(n, "style"), ";") {
		k, v, ok := strings.Cut(decl, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "white-space") {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "pre", "pre-wrap", "break-spaces":
				return true
			}
		}
	}
	return false
}

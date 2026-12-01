package main

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// richSemantic is a separate, explicitly bounded comparison. The original
// exact/duplicate-mark comparison stays intact. This recognizes HTML formatting
// aliases, implicit paragraphs, ASCII prose whitespace and table row groups;
// it still compares every character in pre, attributes and cell/header kinds.
func richSemantic(src string) string {
	return inspectHTML(src, nil, nil).content
}

func modelHTMLMatches(reference, exported string, d document.Document) bool {
	actual := inspectHTML(exported, nil, nil)
	want := inspectHTML(reference, actual.spacePreservingBlocks, nil)
	if actual.content == want.content {
		return true
	}

	// The reference renderer can omit the options following a fence language.
	// Accept additional title metadata only when it matches the document.
	codeInfo := map[string]bool{}
	for _, leaf := range d.Project().Leaves {
		node := leaf.Node
		if node.Kind == document.CodeBlock {
			if fields := strings.Fields(node.Info); len(fields) > 0 && node.Info != fields[0] {
				codeInfo[node.Info] = true
			}
		}
	}
	return len(codeInfo) > 0 && inspectHTML(exported, nil, &fenceTitles{codeInfo, want.codeHasTitle}).content == want.content
}

type htmlDescription struct {
	content               string
	spacePreservingBlocks []bool
	codeHasTitle          []bool
}

type fenceTitles struct {
	info         map[string]bool
	referenceHas []bool
}

type whiteSpaceMode uint8

const (
	collapseSpace whiteSpaceMode = iota
	preserveSpace
	preserveSourceSpace
)

func inspectHTML(src string, sourceSpaces []bool, extraTitles *fenceTitles) htmlDescription {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		panic(err)
	}
	var body *html.Node
	var locate func(*html.Node)
	locate = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "body" {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			locate(c)
		}
	}
	locate(root)
	var description htmlDescription
	var normalize func(*html.Node)
	normalize = func(n *html.Node) {
		if n.Type == html.ElementNode && len(n.Attr) == 0 {
			switch n.Data {
			case "b":
				n.Data = "strong"
			case "i":
				n.Data = "em"
			case "s", "strike":
				n.Data = "del"
			case "div":
				inline := true
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && blockElement(c.Data) {
						inline = false
					}
				}
				if inline {
					n.Data = "p"
				}
			}
		}
		if n.Type == html.ElementNode {
			if n.Data == "th" || n.Data == "td" {
				for i, a := range n.Attr {
					if a.Key == "style" {
						// HTML presentation align and this single CSS declaration
						// have the same supported table-cell alignment semantics.
						key, value, ok := strings.Cut(strings.TrimSpace(a.Val), ":")
						if ok && key == "text-align" && (value == "left" || value == "center" || value == "right") {
							n.Attr[i].Key = "align"
							n.Attr[i].Val = value
						}
					}
				}
			}
			if n.Data == "code" && n.Parent.Data == "pre" {
				class, info, title := "", "", ""
				hasTitle := false
				for _, a := range n.Attr {
					if a.Key == "class" {
						class = a.Val
					}
					if a.Key == "data-markdoc-info" {
						info = a.Val
					}
					if a.Key == "title" {
						title = a.Val
						hasTitle = true
					}
				}
				index := len(description.codeHasTitle)
				description.codeHasTitle = append(description.codeHasTitle, hasTitle)
				legacy := matchesLanguage(class, info)
				fenceTitle := extraTitles != nil && index < len(extraTitles.referenceHas) &&
					!extraTitles.referenceHas[index] && extraTitles.info[title] && matchesLanguage(class, title)
				if legacy || fenceTitle {
					var attrs []html.Attribute
					for _, a := range n.Attr {
						if !(legacy && a.Key == "data-markdoc-info" || fenceTitle && a.Key == "title") {
							attrs = append(attrs, a)
						}
					}
					n.Attr = attrs
				}
			}
			sort.Slice(n.Attr, func(i, j int) bool {
				a, b := n.Attr[i], n.Attr[j]
				if a.Namespace != b.Namespace {
					return a.Namespace < b.Namespace
				}
				return a.Key < b.Key
			})
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			normalize(c)
		}
	}
	normalize(body)
	// Root inline flow has an implicit paragraph in a rich-text document.
	for c := body.FirstChild; c != nil; {
		if c.Type == html.CommentNode || c.Type == html.TextNode && asciiSpace(c.Data) {
			c = c.NextSibling
			continue
		}
		if c.Type == html.ElementNode && blockElement(c.Data) {
			c = c.NextSibling
			continue
		}
		p := &html.Node{Type: html.ElementNode, Data: "p", DataAtom: atom.P}
		body.InsertBefore(p, c)
		for c != nil && !(c.Type == html.ElementNode && blockElement(c.Data)) {
			next := c.NextSibling
			body.RemoveChild(c)
			p.AppendChild(c)
			c = next
		}
	}
	type token struct{ Boundary, Text, Marks string }
	var tokens []token
	appendText := func(text string, marks []string) {
		if text == "" {
			return
		}
		key := strings.Join(marks, "|")
		if len(tokens) > 0 && tokens[len(tokens)-1].Boundary == "" && tokens[len(tokens)-1].Marks == key {
			tokens[len(tokens)-1].Text += text
		} else {
			tokens = append(tokens, token{Text: text, Marks: key})
		}
	}
	var walk func(*html.Node, []string, bool, whiteSpaceMode)
	var pending bool
	var pendingMarks []string
	lineStart := true
	afterBreak := false
	flush := func() {
		if pending && !lineStart {
			appendText(" ", pendingMarks)
		}
		pending = false
	}
	walk = func(n *html.Node, marks []string, pre bool, whiteSpace whiteSpaceMode) {
		if n.Type == html.CommentNode || n.Type == html.DoctypeNode {
			return
		}
		if n.Type == html.TextNode {
			if pre || whiteSpace == preserveSpace {
				appendText(n.Data, marks)
				return
			}
			if whiteSpace == preserveSourceSpace {
				value := n.Data
				if afterBreak {
					// HTML renderers emit a source LF just after a <br>.
					value = strings.TrimPrefix(value, "\n")
				}
				if value != "" {
					appendText(strings.ReplaceAll(value, "\n", " "), marks)
					afterBreak = false
				}
				return
			}
			for _, r := range n.Data {
				if strings.ContainsRune(" \t\r\n\f", r) {
					if !pending {
						pendingMarks = marks
					}
					pending = true
					continue
				}
				flush()
				appendText(string(r), marks)
				lineStart = false
			}
			return
		}
		if n.Type != html.ElementNode {
			return
		}
		if transparentHTML(n) {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, marks, pre, whiteSpace)
			}
			return
		}
		attributes := n.Attr
		if spacePreservingElement(n.Data) {
			var explicit bool
			attributes, explicit = takePreWrap(n.Attr)
			index := len(description.spacePreservingBlocks)
			description.spacePreservingBlocks = append(description.spacePreservingBlocks, explicit)
			if explicit {
				whiteSpace = preserveSpace
			} else if index < len(sourceSpaces) && sourceSpaces[index] {
				// Compare the exported layout with the reference's original
				// horizontal spaces and its soft line breaks rendered as spaces.
				whiteSpace = preserveSourceSpace
			}
		}
		attrs, _ := json.Marshal(attributes)
		key := n.Data + string(attrs)
		inline := n.Data == "strong" || n.Data == "em" || n.Data == "del" || n.Data == "u" || n.Data == "a" || n.Data == "code" && !pre
		if inline {
			// Empty anchors still own a destination; do not erase their
			// attributes just because no text token carries the mark.
			if n.FirstChild == nil {
				flush()
				tokens = append(tokens, token{Boundary: "<" + key + ">", Marks: strings.Join(marks, "|")}, token{Boundary: "</" + n.Data + ">", Marks: strings.Join(marks, "|")})
				return
			}
			copy := append([]string{}, marks...)
			found := false
			for _, m := range copy {
				found = found || m == key
			}
			if !found {
				copy = append(copy, key)
			}
			sort.Strings(copy)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, copy, pre, whiteSpace)
			}
			return
		}
		block := blockElement(n.Data)
		if block || n.Data == "br" {
			pending = false
			lineStart = true
			afterBreak = n.Data == "br"
		} else {
			flush()
			afterBreak = false
		}
		tokens = append(tokens, token{Boundary: "<" + key + ">", Marks: strings.Join(marks, "|")})
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, marks, pre || n.Data == "pre", whiteSpace)
		}
		if block || n.Data == "br" {
			pending = false
			lineStart = true
		} else {
			lineStart = false
		}
		tokens = append(tokens, token{Boundary: "</" + n.Data + ">", Marks: strings.Join(marks, "|")})
	}
	walk(body, nil, false, collapseSpace)
	out, _ := json.Marshal(tokens)
	description.content = string(out)
	return description
}

func matchesLanguage(class, info string) bool {
	fields := strings.Fields(info)
	return len(fields) > 0 && class == "language-"+fields[0]
}

func transparentHTML(n *html.Node) bool {
	if len(n.Attr) == 0 {
		switch n.Data {
		case "thead", "tbody", "tfoot", "span":
			return true
		}
	}
	return n.Data == "data" && len(n.Attr) == 1 &&
		n.Attr[0] == (html.Attribute{Key: "value", Val: "\n"}) &&
		n.FirstChild != nil && n.FirstChild == n.LastChild &&
		n.FirstChild.Type == html.TextNode && n.FirstChild.Data == " "
}

func spacePreservingElement(tag string) bool {
	switch tag {
	case "p", "h1", "h2", "h3", "h4", "h5", "h6", "td", "th":
		return true
	}
	return false
}

func takePreWrap(attrs []html.Attribute) ([]html.Attribute, bool) {
	for i, a := range attrs {
		if a == (html.Attribute{Key: "style", Val: "white-space: pre-wrap"}) {
			var rest []html.Attribute
			rest = append(rest, attrs[:i]...)
			rest = append(rest, attrs[i+1:]...)
			return rest, true
		}
	}
	return attrs, false
}
func asciiSpace(s string) bool { return strings.Trim(s, " \t\r\n\f") == "" }
func blockElement(s string) bool {
	return strings.Contains(" body p div h1 h2 h3 h4 h5 h6 blockquote pre ul ol li table thead tbody tfoot tr th td hr ", " "+s+" ")
}

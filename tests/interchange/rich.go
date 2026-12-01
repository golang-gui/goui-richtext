package main

import (
	"encoding/json"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// richSemantic is a separate, explicitly bounded comparison. The original
// exact/duplicate-mark comparison stays intact. This recognizes HTML formatting
// aliases, implicit paragraphs, ASCII prose whitespace and table row groups;
// it still compares every character in pre, attributes and cell/header kinds.
func richSemantic(src string) string {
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
			if n.Data == "code" {
				class, info := "", ""
				for _, a := range n.Attr {
					if a.Key == "class" {
						class = a.Val
					}
					if a.Key == "data-markdoc-info" {
						info = a.Val
					}
				}
				if fields := strings.Fields(info); len(fields) > 0 && class == "language-"+fields[0] {
					var attrs []html.Attribute
					for _, a := range n.Attr {
						if a.Key != "data-markdoc-info" {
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
	var walk func(*html.Node, []string, bool)
	var pending bool
	var pendingMarks []string
	lineStart := true
	flush := func() {
		if pending && !lineStart {
			appendText(" ", pendingMarks)
		}
		pending = false
	}
	walk = func(n *html.Node, marks []string, pre bool) {
		if n.Type == html.CommentNode || n.Type == html.DoctypeNode {
			return
		}
		if n.Type == html.TextNode {
			if pre {
				appendText(n.Data, marks)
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
		if n.Data == "thead" || n.Data == "tbody" || n.Data == "tfoot" || n.Data == "span" && len(n.Attr) == 0 {
			if len(n.Attr) == 0 {
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, marks, pre)
				}
				return
			}
		}
		attrs, _ := json.Marshal(n.Attr)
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
				walk(c, copy, pre)
			}
			return
		}
		block := blockElement(n.Data)
		if block || n.Data == "br" {
			pending = false
			lineStart = true
		} else {
			flush()
		}
		tokens = append(tokens, token{Boundary: "<" + key + ">", Marks: strings.Join(marks, "|")})
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, marks, pre || n.Data == "pre")
		}
		if block || n.Data == "br" {
			pending = false
			lineStart = true
		} else {
			lineStart = false
		}
		tokens = append(tokens, token{Boundary: "</" + n.Data + ">", Marks: strings.Join(marks, "|")})
	}
	walk(body, nil, false)
	out, _ := json.Marshal(tokens)
	return string(out)
}
func asciiSpace(s string) bool { return strings.Trim(s, " \t\r\n\f") == "" }
func blockElement(s string) bool {
	return strings.Contains(" body p div h1 h2 h3 h4 h5 h6 blockquote pre ul ol li table thead tbody tfoot tr th td hr ", " "+s+" ")
}

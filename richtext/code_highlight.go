package richtext

import (
	"image/color"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-sourceview/language"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/style"
)

// A token kind is extensible, so record the colors actually embedded in each
// cached layout rather than assuming a fixed list of built-in syntax kinds.
type syntaxPalette map[language.Kind]textStyleColor

func (d *Editor) syntaxColor(kind language.Kind) color.Color {
	c, _ := gui.ResolveWidgetStyle(d, StyleCodeBlock, string(kind), style.Normal).ForegroundColor()
	return c
}

func (d *Editor) syntaxColorsChanged() bool {
	var current syntaxPalette
	for i := range d.cachedBlocks {
		if i < 0 || i >= len(d.caches) {
			continue
		}
		for kind, previous := range d.caches[i].syntaxColors {
			if current == nil {
				current = make(syntaxPalette)
			}
			value, ok := current[kind]
			if !ok {
				value = textColorValue(d.syntaxColor(kind))
				current[kind] = value
			}
			if value != previous {
				return true
			}
		}
	}
	return false
}

// CodeLanguageID resolves a fence identifier or alias to the SourceView
// language ID used for highlighting. Fence identifiers are document metadata,
// not content detection: aliases only select an existing SourceView definition,
// never rewrite imported info, and unknown identifiers stay unhighlighted.
func CodeLanguageID(info string) string {
	id := strings.ToLower(document.CodeLanguage(info))
	switch id {
	case "text", "txt", "plain", "plaintext":
		return string(language.Plain)
	case "sh", "bash":
		return string(language.Shell)
	case "yml":
		return string(language.YAML)
	case "md":
		return string(language.Markdown)
	case "js":
		return string(language.JavaScript)
	case "ts":
		return string(language.TypeScript)
	case "py":
		return string(language.Python)
	case "golang":
		return string(language.Go)
	case "proto":
		return string(language.Protobuf)
	case "make":
		return string(language.Makefile)
	case "docker":
		return string(language.Dockerfile)
	case "jsonl", "ndjson":
		return string(language.JSONLines)
	}
	return id
}

func codeLanguage(info string) language.ID { return language.ID(CodeLanguageID(info)) }

// PreviewCodeBlockLanguage changes only syntax presentation. It leaves the
// document, selection and undo history untouched; node zero clears a preview.
// The preview belongs to this editor and is cleared on the next document edit.
func (d *Editor) PreviewCodeBlockLanguage(node uint64, id string) bool {
	if d.Destroyed() || !utf8.ValidString(id) || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	if node != 0 {
		if n := d.layoutNode(node); n.ID != node || n.Kind != document.CodeBlock {
			return false
		}
	}
	id = string(codeLanguage(id))
	if node == d.codePreviewNode && (node == 0 || id == d.codePreviewID) {
		return true
	}
	old := d.codePreviewNode
	d.codePreviewNode, d.codePreviewID = node, id
	d.invalidateCodePreview(old)
	if node != old {
		d.invalidateCodePreview(node)
	}
	return true
}

func (d *Editor) clearCodeLanguagePreview() {
	if d.codePreviewNode == 0 {
		return
	}
	old := d.codePreviewNode
	d.codePreviewNode, d.codePreviewID = 0, ""
	d.invalidateCodePreview(old)
}

func (d *Editor) invalidateCodePreview(node uint64) {
	if i, ok := d.nodeIndex[node]; ok && i >= 0 && i < len(d.caches) {
		d.releaseCache(&d.caches[i])
		delete(d.cachedBlocks, i)
		d.prepared = false
		d.RequestLayout()
		d.RequestPaint()
	}
}

func (d *Editor) codeHighlightInfo(block docBlock) string {
	if block.ID == d.codePreviewNode {
		return d.codePreviewID
	}
	return block.Info
}

// Pure lexical state belongs to the block cache, independently of its native
// layout. Width and theme changes reuse it; edits and language changes replace
// it. Eviction releases both. No second editor/model or history is created.
type codeSyntax struct {
	text                       string
	languageID                 language.ID
	tokenizer                  language.Tokenizer
	state                      language.State
	offset, lineStart, lineEnd int
	tokens                     []language.Token
	done                       bool
	err                        error
}

func newCodeSyntax(text, info string) *codeSyntax {
	s := &codeSyntax{text: text, languageID: codeLanguage(info)}
	definition, ok := language.Builtin(s.languageID)
	if !ok || definition.Tokenizer() == nil {
		s.done = true
		return s
	}
	s.tokenizer = definition.Tokenizer()
	s.state = s.tokenizer.InitialState()
	s.findLineEnd()
	return s
}

func (s *codeSyntax) findLineEnd() {
	s.lineEnd = len(s.text)
	if n := strings.IndexByte(s.text[s.lineStart:], '\n'); n >= 0 {
		s.lineEnd = s.lineStart + n
	}
}

func (s *codeSyntax) advance(deadline time.Time) {
	for first := true; !s.done && (first || deadline.IsZero() || time.Now().Before(deadline)); first = false {
		end := min(s.lineEnd, s.offset+8192)
		for end < len(s.text) && !utf8.RuneStart(s.text[end]) {
			end--
		}
		limit := min(end, s.offset+4096)
		for limit < len(s.text) && !utf8.RuneStart(s.text[limit]) {
			limit--
		}
		in := language.Input{Text: s.text[s.offset:end], Offset: s.offset - s.lineStart, Limit: limit - s.offset,
			LineEnd: end == s.lineEnd, DocumentEnd: end == len(s.text)}
		result, err := s.tokenizer.Scan(in, s.state)
		if err == nil {
			err = language.ValidateResult(in, result)
		}
		if err != nil {
			s.err, s.done, s.tokens = err, true, nil
			return
		}
		if result.ReplaceFrom != nil {
			from := s.lineStart + *result.ReplaceFrom
			i := sort.Search(len(s.tokens), func(i int) bool { return s.tokens[i].End > from })
			if i < len(s.tokens) && s.tokens[i].Start < from {
				s.tokens[i].End = from
				i++
			}
			s.tokens = s.tokens[:i]
		}
		for _, token := range result.Tokens {
			token.Start += s.lineStart
			token.End += s.lineStart
			if n := len(s.tokens); n > 0 && s.tokens[n-1].End == token.Start && s.tokens[n-1].Kind == token.Kind && s.tokens[n-1].Class == token.Class {
				s.tokens[n-1].End = token.End
				continue
			}
			s.tokens = append(s.tokens, token)
		}
		s.offset += result.Consumed
		s.state = result.State
		if s.offset == s.lineEnd {
			if s.lineEnd == len(s.text) {
				s.done = true
			} else {
				s.offset++ // LF is a logical separator, never part of a token.
				s.lineStart = s.offset
				s.findLineEnd()
			}
		}
	}
}

// Apply a complete revision once. While analysis is pending the new layout
// remains ordinary text, so stale token ranges cannot color edited content.
// Continuations use the existing layout timer and its lifecycle guards.
func (d *Editor) highlightCode(c *blockCache) bool {
	s := c.syntax
	if s == nil || c.layout == nil || c.syntaxApplied {
		return false
	}
	s.advance(time.Now().Add(layoutWorkBudget))
	if !s.done {
		return true
	}
	c.syntaxApplied = true
	if s.err != nil {
		d.report(s.err)
		return false
	}
	if len(s.tokens) == 0 {
		return false
	}
	colors := make(map[language.Kind]color.Color)
	c.syntaxColors = make(syntaxPalette)
	for _, token := range s.tokens {
		foreground, seen := colors[token.Kind]
		if !seen {
			foreground = d.syntaxColor(token.Kind)
			colors[token.Kind] = foreground
			c.syntaxColors[token.Kind] = textColorValue(foreground)
		}
		if foreground != nil {
			c.layout.SetTextColor(token.Start, token.End-token.Start, foreground)
		}
	}
	return false
}

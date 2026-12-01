package markdown

import (
	"fmt"
	"html"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
	"github.com/yuin/goldmark/util"
)

type Span = document.Span

var NormalizeSpans = document.NormalizeSpans

func emitInline(text string, spans []Span) string { return emitInlineBreaks(text, spans, nil) }
func emitInlineBreaks(text string, spans []Span, breaks []int) string {
	return emitInlineElements(text, spans, breaks, nil)
}
func emitInlineElements(text string, spans []Span, breaks []int, inlines []document.Inline) string {
	retainedHTML := false
	objects := map[int]document.Inline{}
	for _, in := range inlines {
		objects[in.Offset] = in
	}

	hard := map[int]bool{}
	for _, p := range breaks {
		hard[p] = true
	}
	var expanded []Span
	for _, sp := range spans {
		if sp.RawHTMLOpen != "" {
			retainedHTML = true
			expanded = append(expanded, Span{Start: sp.Start, End: sp.End, RawHTMLOpen: sp.RawHTMLOpen, RawHTMLClose: sp.RawHTMLClose, RawHTMLDepth: sp.RawHTMLDepth})
		}
		if sp.Foreground.Set {
			expanded = append(expanded, Span{Start: sp.Start, End: sp.End, Foreground: sp.Foreground})
		}
		if sp.Background.Set {
			expanded = append(expanded, Span{Start: sp.Start, End: sp.End, Background: sp.Background})
		}
		for _, attr := range []document.Attr{document.AttrBold, document.AttrItalic, document.AttrStrike, document.AttrUnderline, document.AttrCode, document.AttrLink} {
			if !sp.Attr(attr) {
				continue
			}
			single := Span{Start: sp.Start, End: sp.End}
			switch attr {
			case document.AttrBold:
				single.Bold = true
			case document.AttrItalic:
				single.Italic = true
			case document.AttrStrike:
				single.Strike = true
			case document.AttrUnderline:
				single.Underline = true
			case document.AttrCode:
				single.Code = true
			case document.AttrLink:
				single.Link = sp.Link
				single.LinkPresent = sp.LinkPresent
				single.LinkTitle = sp.LinkTitle
			}
			if attr == document.AttrBold || attr == document.AttrItalic || attr == document.AttrStrike {
				for single.Start < single.End {
					r, n := utf8.DecodeRuneInString(text[single.Start:single.End])
					if !unicode.IsSpace(r) {
						break
					}
					single.Start += n
				}
				for single.Start < single.End {
					r, n := utf8.DecodeLastRuneInString(text[single.Start:single.End])
					if !unicode.IsSpace(r) {
						break
					}
					single.End -= n
				}
				if single.Start == single.End {
					continue
				}
			}
			expanded = append(expanded, single)
		}
	}
	spans = NormalizeSpans(text, expanded)
	if len(spans) == 0 && len(inlines) == 0 {
		w := &inlineWriter{atLineStart: true, hard: hard, text: text}
		w.writeEscaped(text)
		return w.sb.String()
	}
	if len(text) == 0 {
		return ""
	}

	// Boundaries and precomputed code fences.
	bset := map[int]struct{}{0: {}, len(text): {}}
	for _, s := range spans {
		bset[s.Start] = struct{}{}
		bset[s.End] = struct{}{}
	}
	for _, in := range inlines {
		bset[in.Offset] = struct{}{}
		bset[in.Offset+len(document.ObjectText)] = struct{}{}
	}
	boundaries := make([]int, 0, len(bset))
	for b := range bset {
		boundaries = append(boundaries, b)
	}
	slices.Sort(boundaries)

	// Code must be the innermost token: link destinations and color tags are
	// markup, not literal code text. Split code at wrapper boundaries so each
	// reopened fragment gets its own correct fence and edge-space padding.
	var segmented []Span
	for _, sp := range spans {
		if !sp.Code {
			segmented = append(segmented, sp)
			continue
		}
		at := sort.SearchInts(boundaries, sp.Start)
		for at+1 < len(boundaries) && boundaries[at] < sp.End {
			part := sp
			part.Start, part.End = boundaries[at], min(sp.End, boundaries[at+1])
			segmented = append(segmented, part)
			at++
		}
	}
	spans = segmented
	slices.SortStableFunc(spans, func(a, b Span) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return b.End - a.End
	})

	codeFence := map[int]int{} // span.Start -> backtick count
	for _, s := range spans {
		if s.Code {
			codeFence[s.Start] = codeSpanFence(text[s.Start:s.End])
		}
	}

	var boldRanges []Span
	for _, s := range spans {
		if s.Bold {
			boldRanges = append(boldRanges, s)
		}
	}
	token := func(s Span) emitToken {
		content := text[s.Start:s.End]
		pad := s.Code && (strings.HasPrefix(content, "`") || strings.HasSuffix(content, "`") || strings.HasPrefix(content, " ") && strings.HasSuffix(content, " ") && strings.Trim(content, " ") != "")
		underscore := false
		if s.Italic {
			before := sort.Search(len(boldRanges), func(i int) bool { return boldRanges[i].Start >= s.Start }) - 1
			last := sort.Search(len(boldRanges), func(i int) bool { return boldRanges[i].Start >= s.End }) - 1
			underscore = before >= 0 && boldRanges[before].End > s.Start && boldRanges[before].End < s.End || last >= 0 && boldRanges[last].Start > s.Start && boldRanges[last].End > s.End
		}
		return emitToken{span: s, fence: codeFence[s.Start], pad: pad, html: retainedHTML, underscore: underscore}
	}

	render := func(safe map[int]bool) *inlineWriter {
		w := &inlineWriter{atLineStart: true, hard: hard, safe: safe, text: text}
		var stack []emitToken
		var active []emitToken
		nextStart := 0
		for i := 0; i+1 < len(boundaries); i++ {
			a, b := boundaries[i], boundaries[i+1]
			if a >= b {
				continue
			}
			// Spans are sorted by start. Carry only the active ranges forward,
			// instead of rescanning every retained HTML wrapper for every run.
			kept := active[:0]
			for _, current := range active {
				if current.span.End > a {
					kept = append(kept, current)
				}
			}
			active = kept
			for nextStart < len(spans) && spans[nextStart].Start <= a {
				if spans[nextStart].End > a {
					active = append(active, token(spans[nextStart]))
				}
				nextStart++
			}
			sortTokens(active)
			act := active
			common := 0
			for common < len(stack) && common < len(act) && tokenEqual(stack[common], act[common]) {
				common++
			}
			for j := len(stack) - 1; j >= common; j-- {
				w.writeClose(stack[j])
			}
			stack = stack[:common]
			for j := common; j < len(act); j++ {
				w.writeOpen(act[j])
				stack = append(stack, act[j])
			}
			if in, ok := objects[a]; ok {
				w.sb.WriteString(emitObject(in))
				w.offset += len(document.ObjectText)
				w.atLineStart = false
			} else {
				w.writeContent(text[a:b], len(stack) > 0 && stack[len(stack)-1].span.Code)
			}
		}
		for j := len(stack) - 1; j >= 0; j-- {
			w.writeClose(stack[j])
		}
		return w
	}
	// Only protect delimiters that cannot open/close in their emitted context.
	// HTML wrappers and adjacent marks participate in that context too.
	safe := map[int]bool{}
	for {
		w := render(safe)
		if !w.protectMarks(safe) {
			return w.sb.String()
		}
	}
}

// emitToken is an open markup token; code tokens carry their precomputed
// backtick fence length.
type emitToken struct {
	span       Span
	fence      int
	pad        bool
	html       bool
	underscore bool // crossing emphasis ranges need distinct delimiter runs
}

// sortTokens keeps retained HTML wrappers outside visual marks, in wrapper
// depth order, and applies a fixed precedence to the visual marks.
func sortTokens(tokens []emitToken) {
	insertionSortFunc(tokens, func(a, b emitToken) bool {
		if a.span.RawHTMLOpen != "" && b.span.RawHTMLOpen != "" {
			return a.span.RawHTMLDepth < b.span.RawHTMLDepth
		}
		if a.span.Code != b.span.Code {
			return !a.span.Code
		}
		// Retained HTML wrappers keep their depth order. For visual marks,
		// put an enclosing range outside its children: a paragraph-wide bold
		// mark need not close and reopen around every link it contains.
		if a.span.RawHTMLOpen == "" && b.span.RawHTMLOpen == "" &&
			(a.span.Start != b.span.Start || a.span.End != b.span.End) {
			if a.span.Start <= b.span.Start && a.span.End >= b.span.End {
				return true
			}
			if b.span.Start <= a.span.Start && b.span.End >= a.span.End {
				return false
			}
		}
		return tokenRank(a.span) < tokenRank(b.span)
	})
}

// tokenRank is the tie-break precedence for equal ranges (lower opens first).
func tokenRank(s Span) int {
	switch {
	case s.RawHTMLOpen != "":
		return -1
	case s.HasLink():
		return 0
	case s.Bold:
		return 2
	case s.Italic:
		return 3
	case s.Code:
		return 5
	case s.Foreground.Set || s.Background.Set:
		return 1
	default:
		return 4 // strike
	}
}

func tokenEqual(a, b emitToken) bool {
	return spanEqual(a.span, b.span)
}

func spanEqual(a, b Span) bool { return a == b }

// codeSpanFence returns a backtick fence one longer than the longest run in
// the code span content.
func codeSpanFence(content string) int {
	run, longest := 0, 0
	for i := 0; i < len(content); i++ {
		if content[i] == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	return longest + 1
}

// inlineWriter emits markup tokens and escaped content while tracking whether
// the next content starts a physical line (for line-start-sensitive escapes).
type inlineWriter struct {
	sb          strings.Builder
	atLineStart bool
	hard        map[int]bool
	offset      int
	safe        map[int]bool
	text        string // complete paragraph, rather than the current formatting fragment
	marks       []markBoundary
}

func (w *inlineWriter) writeOpen(t emitToken) {
	w.writeMark(t, true)
	if t.pad {
		w.sb.WriteByte(' ')
	}
	w.atLineStart = false
}

func (w *inlineWriter) writeClose(t emitToken) {
	if t.pad {
		w.sb.WriteByte(' ')
	}
	w.writeMark(t, false)
	w.atLineStart = false
}

// markBoundary retains both source and output positions; neighboring HTML and
// Markdown tokens can make a boundary valid without encoding any source text.
type markBoundary struct {
	source, output int
	opening        bool
	marker         byte
}

func (w *inlineWriter) writeMark(t emitToken, opening bool) {
	mark := tokenMark(t, opening)
	if !t.html && (t.span.Bold || t.span.Italic || t.span.Strike) {
		w.marks = append(w.marks, markBoundary{w.offset, w.sb.Len(), opening, mark[0]})
	}
	w.sb.WriteString(mark)
}

func (w *inlineWriter) protectMarks(safe map[int]bool) bool {
	raw := w.sb.String()
	changed := false
	protect := func(at int) {
		if !safe[at] {
			safe[at] = true
			changed = true
		}
	}
	for _, mark := range w.marks {
		start, end := mark.output, mark.output
		for start > 0 && raw[start-1] == mark.marker {
			slashes := 0
			for at := start - 2; at >= 0 && raw[at] == '\\'; at-- {
				slashes++
			}
			if slashes%2 != 0 {
				break
			}
			start--
		}
		for end < len(raw) && raw[end] == mark.marker {
			end++
		}
		before, after := rune(' '), rune(' ')
		if start > 0 {
			before, _ = utf8.DecodeLastRuneInString(raw[:start])
		}
		if end < len(raw) {
			after, _ = utf8.DecodeRuneInString(raw[end:])
		}
		// GFM rejects a strike delimiter immediately after '~', including an
		// escaped literal tilde. Preserve that literal with an entity instead.
		if mark.marker == '~' && before == '~' && mark.source > 0 {
			_, size := utf8.DecodeLastRuneInString(w.text[:mark.source])
			protect(mark.source - size)
		}
		beforePunct, afterPunct := unicode.IsPunct(before) || unicode.IsSymbol(before), unicode.IsPunct(after) || unicode.IsSymbol(after)
		left := !unicode.IsSpace(after) && (!afterPunct || unicode.IsSpace(before) || beforePunct)
		right := !unicode.IsSpace(before) && (!beforePunct || unicode.IsSpace(after) || afterPunct)
		canOpen, canClose := left, right
		if mark.marker == '_' {
			canOpen = left && (!right || beforePunct)
			canClose = right && (!left || afterPunct)
		}
		if mark.opening && !canOpen && mark.source > 0 {
			_, size := utf8.DecodeLastRuneInString(w.text[:mark.source])
			protect(mark.source - size)
		}
		if !mark.opening && !canClose && mark.source < len(w.text) {
			protect(mark.source)
		}
	}
	return changed
}

// tokenMark renders the open or close markup for a token. Link destinations
// are only present on the close side.
func tokenMark(t emitToken, opening bool) string {
	s := t.span
	switch {
	case s.RawHTMLOpen != "":
		if opening {
			return s.RawHTMLOpen
		}
		return s.RawHTMLClose
	case s.HasLink():
		if t.html {
			if !opening {
				return "</a>"
			}
			out := `<a href="` + html.EscapeString(string(util.URLEscape([]byte(s.Link), false))) + `"`
			if s.LinkTitle != "" {
				out += ` title="` + html.EscapeString(s.LinkTitle) + `"`
			}
			return out + ">"
		}
		if opening {
			return "["
		}
		title := ""
		if s.LinkTitle != "" {
			title = " \"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(s.LinkTitle) + "\""
		}
		return "](" + escapeDest(s.Link) + title + ")"
	case s.Foreground.Set || s.Background.Set:
		if opening {
			return htmlconv.ColorOpen(s)
		}
		return "</span>"
	case s.Underline:
		if opening {
			return "<u>"
		}
		return "</u>"
	case s.Bold:
		if t.html {
			if opening {
				return "<strong>"
			}
			return "</strong>"
		}
		return "**"
	case s.Italic:
		if t.html {
			if opening {
				return "<em>"
			}
			return "</em>"
		}
		if t.underscore {
			return "_"
		}
		return "*"
	case s.Strike:
		if t.html {
			if opening {
				return "<del>"
			}
			return "</del>"
		}
		return "~~"
	case s.Code:
		return strings.Repeat("`", max(1, t.fence))
	}
	return ""
}

// writeContent emits raw (code) or escaped text and advances line tracking.
func (w *inlineWriter) writeContent(text string, raw bool) {
	if raw {
		if text == "" {
			return
		}
		w.sb.WriteString(text)
		w.offset += len(text)
		w.atLineStart = strings.HasSuffix(text, "\n")
		return
	}
	w.writeEscaped(text)
}

func (w *inlineWriter) writeEscaped(s string) {
	if s == "" {
		return
	}
	parts := strings.Split(s, "\n")
	for i, part := range parts {
		if i > 0 && !w.hard[w.offset] && (part == "" || parts[i-1] == "") {
			w.sb.WriteString("&#10;")
			w.offset++
			w.atLineStart = false
		} else if i > 0 && w.hard[w.offset] && (w.offset == 0 || w.offset+1 == len(w.text) || w.text[w.offset-1] == '\n' || w.text[w.offset+1] == '\n') {
			// An edge/consecutive hard break cannot be a physical blank line:
			// that would terminate the paragraph. Keep it as a small inline tag.
			w.sb.WriteString("<br />")
			w.offset++
			w.atLineStart = false
		} else if i > 0 {
			if w.hard[w.offset] {
				w.sb.WriteByte('\\')
			}
			w.sb.WriteByte('\n')
			w.offset++
			w.atLineStart = true
		}
		if part == "" {
			continue
		}
		var encoded strings.Builder
		// Escape significant whitespace at physical line edges, not at every
		// formatting boundary (for example the ordinary spaces around `code`).
		start := strings.LastIndexByte(w.text[:w.offset], '\n') + 1
		end := len(w.text)
		if next := strings.IndexByte(w.text[w.offset:], '\n'); next >= 0 {
			end = w.offset + next
		}
		line := w.text[start:end]
		left := start + len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
		right := start + len(strings.TrimRightFunc(line, unicode.IsSpace))
		for at, r := range part {
			if w.safe[w.offset+at] || w.offset+at < left || w.offset+at >= right {
				fmt.Fprintf(&encoded, "&#%d;", r)
			} else {
				encoded.WriteString(escapeInlineChars(string(r)))
			}
		}
		esc := encoded.String()
		if w.atLineStart {
			esc = escapeLineStart(esc)
		}
		w.offset += len(part)
		w.sb.WriteString(esc)
		w.atLineStart = false
	}
}

// ---------------------------------------------------------------------------
// Escaping
// ---------------------------------------------------------------------------

// escapeInlineChars backslash-escapes characters that could start inline
// syntax anywhere in a line: backslash, emphasis, strikethrough, code,
// brackets (links/images) and angle brackets (autolinks/HTML).
func escapeInlineChars(s string) string {
	if !needsInlineEscape(s) {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x80 {
			if c == '&' {
				sb.WriteString("&amp;")
				continue
			}
			switch c {
			case '\\', '*', '_', '~', '`', '[', ']', '<', '!', '#':
				sb.WriteByte('\\')
			}
			sb.WriteByte(c)
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String()
}

func needsInlineEscape(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '*', '_', '~', '`', '[', ']', '<', '&', '!', '#':
			return true
		}
	}
	return false
}

// escapeLineStart inserts a backslash before a leading block marker (after
// any leading spaces) so a paragraph continuation line cannot become a
// heading, quote, list, thematic break or setext underline.
func escapeLineStart(line string) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if i >= len(line) {
		return line
	}
	rest := line[i:]
	// ATX heading: 1-6 '#' followed by space or end of line.
	if rest[0] == '#' {
		n := 0
		for n < len(rest) && rest[n] == '#' {
			n++
		}
		if n <= 6 && (n == len(rest) || rest[n] == ' ' || rest[n] == '\t') {
			return insertBackslash(line, i)
		}
	}
	if rest[0] == '>' {
		return insertBackslash(line, i)
	}
	// Bullet marker '-' or '+' (star is escaped inline already).
	if rest[0] == '-' || rest[0] == '+' {
		if len(rest) == 1 || rest[1] == ' ' || rest[1] == '\t' {
			return insertBackslash(line, i)
		}
	}
	// Ordered marker: digits followed by '.' or ')' and a space or end.
	d := 0
	for d < len(rest) && rest[d] >= '0' && rest[d] <= '9' && d < 9 {
		d++
	}
	if d > 0 && d < len(rest) && (rest[d] == '.' || rest[d] == ')') {
		if d+1 == len(rest) || rest[d+1] == ' ' || rest[d+1] == '\t' {
			return insertBackslash(line, i+d)
		}
	}
	// Setext underline / thematic break made of '=' or '-'.
	if allSameByte(rest, '=') {
		return insertBackslash(line, i)
	}
	if allSameByte(rest, '-') && len(rest) >= 1 {
		return insertBackslash(line, i)
	}
	return line
}

func allSameByte(s string, c byte) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != c {
			return false
		}
	}
	return true
}

func insertBackslash(line string, at int) string {
	var sb strings.Builder
	sb.Grow(len(line) + 1)
	sb.WriteString(line[:at])
	sb.WriteByte('\\')
	sb.WriteString(line[at:])
	return sb.String()
}

// escapeDest escapes a link destination; destinations containing whitespace
// or angle brackets are wrapped in angle brackets per CommonMark.
func escapeDest(dest string) string {
	if dest == "" {
		return dest
	}
	// The plain (parenthesized) form only allows balanced parens and no
	// whitespace; goldmark keeps its content raw, so pass through untouched.
	// Backslashes are forced into the bracketed form because a trailing one
	// would swallow the closing paren.
	needsWrap := false
	depth := 0
	for i := 0; i < len(dest); i++ {
		c := dest[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c < 0x20:
			needsWrap = true
		case c == '<' || c == '>' || c == '\\':
			needsWrap = true
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth < 0 {
				needsWrap = true
			}
		}
	}
	if depth != 0 {
		needsWrap = true
	}
	if !needsWrap {
		return dest
	}
	// Bracketed form: escape only what would terminate or reopen markup
	// inside the brackets; spaces and parens stay raw. Parse unescapes the
	// destination on the way back in.
	var sb strings.Builder
	sb.Grow(len(dest) + 2)
	sb.WriteByte('<')
	for i := 0; i < len(dest); i++ {
		c := dest[i]
		if c == '\\' || c == '<' || c == '>' {
			sb.WriteByte('\\')
		}
		sb.WriteByte(c)
	}
	sb.WriteByte('>')
	return sb.String()
}

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

func insertionSortFunc[T any](a []T, less func(x, y T) bool) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && less(a[j], a[j-1]); j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func clampInt(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

func emitObject(in document.Inline) string {
	if in.Kind == document.LinkInline {
		return "[" + tokenMark(emitToken{span: document.Span{Link: in.Source, LinkPresent: true, LinkTitle: in.Title}}, false)
	}
	if in.Kind == document.RawInline {
		return in.Text
	}
	if in.AltOmitted || in.Width != 0 || in.Height != 0 {
		return htmlconv.Image(in)
	}
	title := ""
	if in.Title != "" {
		title = " \"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(in.Title) + "\""
	}
	return "![" + emitInline(in.Text, nil) + "](" + escapeDest(in.Source) + title + ")"
}
func writeTable(n document.Node) string        { return writeTableWithPadding(n, false) }
func writeEditingTable(n document.Node) string { return writeTableWithPadding(n, true) }
func writeTableWithPadding(n document.Node, pad bool) string {
	var lines []string
	var rows [][]string
	widths := make([]int, len(n.Alignments))
	if pad {
		for i := range widths {
			widths[i] = 4
		}
	}
	for i, row := range n.Children {
		var cells []string
		for _, cell := range row.Children {
			value := emitInlineElements(cell.Text, cell.Spans, cell.HardBreaks, cell.Inlines)
			value = strings.ReplaceAll(strings.ReplaceAll(value, "\\\n", "<br />"), "\n", "<br />")
			var out strings.Builder
			slashes := 0
			for _, r := range value {
				if r == '|' && slashes%2 == 0 {
					out.WriteByte('\\')
				}
				out.WriteRune(r)
				if r == '\\' {
					slashes++
				} else {
					slashes = 0
				}
			}
			cells = append(cells, out.String())
		}
		rows = append(rows, cells)
		if pad {
			for j, v := range cells {
				widths[j] = max(widths[j], utf8.RuneCountInString(v))
			}
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			var separators []string
			for _, a := range n.Alignments {
				mark := "---"
				switch a {
				case document.AlignLeft:
					mark = ":---"
				case document.AlignCenter:
					mark = ":---:"
				case document.AlignRight:
					mark = "---:"
				}
				separators = append(separators, mark)
			}
			lines = append(lines, "| "+strings.Join(separators, " | ")+" |")
		}
	}
	if pad {
		for i, cells := range rows {
			for j, v := range cells {
				cells[j] = v + strings.Repeat(" ", widths[j]-utf8.RuneCountInString(v))
			}
			at := i
			if i > 0 {
				at++
			}
			lines[at] = "| " + strings.Join(cells, " | ") + " |"
		}
	}
	return strings.Join(lines, "\n")
}

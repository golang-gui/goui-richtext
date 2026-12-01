package markdown

import (
	"strings"

	"github.com/golang-gui/goui-richtext/document"
)

// ParseEditing retains extra blank lines as editable paragraphs. Ordinary
// Parse remains a CommonMark interchange projection and ignores those lines.
func ParseEditing(source []byte) (document.Document, error) {
	raw := strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "\r", "\n")
	parsed, ranges, _, err := ParseEditingWithSourceMapAndReferences([]byte(raw))
	if err != nil {
		return document.Document{}, err
	}
	doc, _, err := ProjectEditingSource(raw, parsed, ranges)
	return doc, err
}

// ProjectEditingSource gives every editable blank its complete LF-normalized
// paragraph boundary. Definitions and required separators stay outside ranges.
func ProjectEditingSource(raw string, parsed document.Document, ranges []SourceRange) (document.Document, []SourceRange, error) {
	var nodes []document.Node
	var blocks []SourceRange
	add := func(start, end int) {
		blocks = append(blocks, SourceRange{start, end, len(nodes), 1})
		nodes = append(nodes, document.Node{Kind: document.Paragraph})
	}
	if len(ranges) == 0 && strings.Trim(raw, " \t\n") == "" {
		// A pair of LF adds a paragraph. A single LF is a source terminator,
		// including in an otherwise empty file.
		at := 0
		for range strings.Count(raw, "\n") / 2 {
			next := at
			for range 2 {
				next = sourceLineEnd(raw, next)
				if next == len(raw) {
					break
				}
			}
			add(at, next)
			at = next
		}
		add(at, len(raw))
		doc, err := document.New(nodes...)
		return doc, blocks, err
	}
	addGap := func(start, end int, left, right bool) {
		type line struct {
			start, end int
			blank      bool
		}
		var lines []line
		for at := start; at < end; {
			next := end
			if i := strings.IndexByte(raw[at:end], '\n'); i >= 0 {
				next = at + i + 1
			}
			lines = append(lines, line{at, next, strings.Trim(raw[at:next], " \t\n") == ""})
			at = next
		}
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
			if left && (j < len(lines) || right) {
				i += EditingBreaks(true, true, 0) - 1 // exclude the content terminator
			}
			limit := j
			if !left || j < len(lines) || right {
				limit -= (j - i) % 2
			}
			for ; i < limit; i += 2 {
				add(lines[i].start, lines[min(i+1, j-1)].end)
			}
			i = j
		}
	}
	if len(ranges) == 0 {
		// A file containing only definitions still needs a caret. Keep that
		// zero-width placeholder separate from all physical blank lines so
		// those lines can subsequently be inserted, removed and reopened.
		add(0, 0)
		addGap(0, len(raw), false, false)
		doc, err := document.New(nodes...)
		return doc, blocks, err
	}
	previous := 0
	for i, r := range ranges {
		addGap(previous, r.Start, i > 0, true)
		blocks = append(blocks, SourceRange{r.Start, r.End, len(nodes), r.Count})
		nodes = append(nodes, parsed.Children[r.First:r.First+r.Count]...)
		previous = r.End
	}
	addGap(previous, len(raw), true, false)
	doc, err := document.New(nodes...)
	return doc, blocks, err
}

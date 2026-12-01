package richtext

import (
	"slices"
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/typography"
)

// A source-terminating LF does not add an unused display row (as in <pre>).
// Keep all native metrics and byte positions: navigation/IME can still enter
// that row, at which point it expands without rebuilding the native layout.
// Additional trailing LFs each retain a visible blank row.
func codeDisplayHeight(text string, g *textedit.Geometry, height float32, caretAtEnd bool) float32 {
	if caretAtEnd || !strings.HasSuffix(text, "\n") || g.LineCount() < 2 {
		return height
	}
	last := g.LineMetrics(g.LineCount() - 1)
	if last.Start != len(text) || last.Length != 0 {
		return height
	}
	return max(1, last.Y)
}

// Some native backends omit LF clusters, including on blank lines. Supply
// their zero-width editing stops from the actual text and native line metrics;
// otherwise snapping a caret between adjacent LFs can jump over a real byte.
func textGeometry(text string, lines []typography.TextLine, clusters []typography.TextCluster, emptyHeight float32) textedit.Geometry {
	if len(clusters) == 0 {
		for line, m := range lines {
			for _, c := range m.Clusters {
				c.LineIndex = line
				clusters = append(clusters, c)
			}
		}
	}
	cloned := false
	for offset, ch := range text {
		if ch != '\n' || len(lines) == 0 {
			continue
		}
		covered := false
		for _, c := range clusters {
			if c.Start <= offset && c.Start+c.Length > offset {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		line := 0
		for line+1 < len(lines) && lines[line+1].Start <= offset {
			line++
		}
		m := lines[line]
		x := m.X
		for _, c := range clusters {
			if c.LineIndex == line && c.Start+c.Length == offset {
				x = c.X + c.Width
				if c.Direction == typography.TextRightToLeft {
					x = c.X
				}
			}
		}
		if !cloned {
			clusters = slices.Clone(clusters)
			cloned = true
		}
		clusters = append(clusters, typography.TextCluster{Start: offset, Length: 1, LineIndex: line, X: x, Y: m.Y, Height: m.Height})
	}
	return textedit.NewGeometry(lines, clusters, len(text), emptyHeight)
}

func (c *blockCache) hardBreakAt(offset int) bool {
	return offset >= 0 && offset < len(c.text) && c.text[offset] == '\n' &&
		(c.meta.Kind == document.CodeBlock || c.meta.Kind == document.HTMLBlock || slices.Contains(c.hardBreaks, offset))
}

func (c *blockCache) breakAffinity(p textedit.Position) textedit.Position {
	if c.hardBreakAt(p.Offset - 1) {
		p.Upstream = false
	}
	return p
}

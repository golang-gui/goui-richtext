package richtext

import (
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/events"
)

// Native visual navigation skips coincident stops. At a soft wrap that can
// consume a key solely to change affinity, then skip collapsed trailing spaces
// on the next key. Keep one logical whitespace boundary per key and cross an
// affinity-only wrap in the same step. Bidi transitions on one line keep their
// native visual ordering.
func (c *blockCache) horizontal(pos textedit.Position, right bool) (textedit.Position, bool) {
	next, ok := c.geom.Visual(pos, right)
	if ok && next.Offset == pos.Offset && c.geom.LineIndex(next) != c.geom.LineIndex(pos) {
		next, ok = c.geom.Visual(next, right)
	}
	adjacent := c.geom.Adjacent(pos.Offset, right)
	if adjacent != pos.Offset && (!ok || right && next.Offset > adjacent || !right && next.Offset < adjacent) {
		lo, hi := min(pos.Offset, adjacent), max(pos.Offset, adjacent)
		if hi <= len(c.text) && strings.TrimSpace(c.text[lo:hi]) == "" {
			return textedit.Position{Offset: adjacent}, true
		}
	}
	return next, ok
}

type navigationEdge uint8

const (
	noNavigationEdge navigationEdge = iota
	lineStart
	lineEnd
	documentStart
	documentEnd
)

// Resolve platform navigation before ordinary arrow movement. Shift changes
// selection extension, while unrelated modifiers remain available to the host.
func keyNavigationEdge(event events.KeyEvent, mac bool) navigationEdge {
	mods := event.Modifiers &^ events.ModifierShift
	primary := events.ModifierControl
	if mac {
		primary = events.ModifierCommand
	}
	if event.Key == events.KeyHome || event.Key == events.KeyEnd {
		if mods == 0 {
			if event.Key == events.KeyEnd {
				return lineEnd
			}
			return lineStart
		}
		if mods == primary {
			if event.Key == events.KeyEnd {
				return documentEnd
			}
			return documentStart
		}
	}
	if mac && mods == events.ModifierCommand {
		switch event.Key {
		case events.KeyArrowLeft:
			return lineStart
		case events.KeyArrowRight:
			return lineEnd
		case events.KeyArrowUp:
			return documentStart
		case events.KeyArrowDown:
			return documentEnd
		}
	}
	return noNavigationEdge
}

// page moves by the visible height with one line of overlap. Like vertical,
// it remembers the desired content X across short lines and direction changes.
// Only the current and destination rows need exact native geometry; preceding
// offscreen rows keep their height estimates.
func (d *Editor) page(down bool) textedit.Position {
	pos := textedit.Position{Offset: d.selection.Caret, Upstream: d.caretUpstream}
	state := d.operationState()
	r, ok := d.selectionRevealRect()
	if !ok || !state.valid(d) || len(d.blocks) == 0 {
		return pos
	}
	if !d.hasDesiredX {
		d.desiredX, d.hasDesiredX = r.X, true
	}
	distance := max(r.Height, d.visibleRect().Height-r.Height)
	if !down {
		distance = -distance
	}
	point := geometry.Point{X: d.desiredX, Y: r.Y + r.Height/2 + distance}
	caretBlock := blockAt(d.blocks, pos.Offset)
	for attempt := 0; attempt < 3; attempt++ {
		if point.Y < d.padding.Top {
			return textedit.Position{}
		}
		if point.Y >= d.docHeight-d.padding.Bottom {
			return textedit.Position{Offset: d.textModel.Len(), Upstream: true}
		}
		i := d.blockAtPoint(point)
		step := 1
		if !down {
			step = -1
		}
		for i >= 0 && i < len(d.blocks) && d.blocks[i].Kind == document.Rule {
			i += step
		}
		if i < 0 || i >= len(d.blocks) {
			if down {
				return textedit.Position{Offset: d.textModel.Len(), Upstream: true}
			}
			return textedit.Position{}
		}
		before := d.origins[caretBlock].Y
		if !d.prepareBlock(i) || !state.valid(d) {
			return pos
		}
		// Refining an earlier row can move both the caret and the page target.
		// Re-evaluate the target a bounded number of times, without shaping the
		// whole interval or waiting for background layout work.
		point.Y += d.origins[caretBlock].Y - before
		next := d.blockAtPoint(point)
		if attempt < 2 && next != i && d.blocks[next].Kind != document.Rule {
			continue
		}
		c, origin := &d.caches[i], d.origins[i]
		local := c.geom.Hit(point.Add(origin.Scale(-1)))
		if lines := d.navigationLines(i); lines > 0 && c.geom.LineIndex(local) >= lines {
			local = c.geom.HitLine(lines-1, point.X-origin.X)
		}
		target := textedit.Position{Offset: d.blocks[i].Start + local.Offset, Upstream: local.Upstream}
		if down && target.Offset <= pos.Offset || !down && target.Offset >= pos.Offset {
			// A tall inline image is atomic: a hit inside it may resolve to the
			// existing caret. Continue to the next visual line instead of sticking.
			return d.vertical(down)
		}
		return target
	}
	return pos
}

// Option is the word modifier on macOS; Alt/AltGr text entry on other systems
// must not be interpreted as word movement or deletion.
func wordKeyModifier(mods events.Modifiers, mac bool) bool {
	mods &^= events.ModifierShift
	if mac {
		return mods == events.ModifierOption
	}
	return mods == events.ModifierControl
}

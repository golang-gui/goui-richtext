package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui/textedit"
)

type linkRequest struct {
	link  document.Link
	state operationState
}

// LinkAt queries a complete link using document coordinates.
func (d *Editor) LinkAt(pos document.Position) (document.Link, bool) { return d.model.LinkAt(pos) }

// UpdateLink updates a complete link as one transaction without moving selection.
// An empty URL removes it. A stale target returns document.ErrUnavailable.
func (d *Editor) UpdateLink(link document.Link, url, title string) error {
	return d.edit(func() error { return d.model.UpdateLink(link, url, title) })
}

// ConnectOpenLink observes primary-modifier clicks and Open Link menu actions.
// The host decides URL/path policy and launches external applications.
func (d *Editor) ConnectOpenLink(fn func(document.Link)) signal.Handle {
	return d.openLinkSignal.Connect(func(r linkRequest) {
		if r.state.valid(d) {
			fn(r.link)
		}
	})
}

// ConnectEditLink requests host UI for editing a complete link. No selection
// change is implied. The host must revalidate its saved context before applying.
func (d *Editor) ConnectEditLink(fn func(document.Link)) signal.Handle {
	return d.editLinkSignal.Connect(func(r linkRequest) {
		if r.state.valid(d) && !d.readOnly {
			fn(r.link)
		}
	})
}

func (d *Editor) openLink(link document.Link) {
	d.openLinkSignal.Emit(linkRequest{link, d.operationState()})
}

func pointInRect(p geometry.Point, r geometry.Rectangle) bool {
	return p.X >= r.X && p.X < r.X+r.Width && p.Y >= r.Y && p.Y < r.Y+r.Height
}

// linkAtPoint tests painted link rectangles, not just the nearest insertion
// boundary. This avoids activating links from paragraph gaps or trailing space.
func (d *Editor) linkAtPoint(point geometry.Point) (document.Link, bool) {
	point = point.Add(d.scrollOffset)
	if d.preedit != nil {
		return document.Link{}, false
	}
	d.ensureLayout(d.Rect().Size)
	if !d.layoutReady || d.Destroyed() {
		return document.Link{}, false
	}
	i := d.blockAtPoint(point)
	if i < 0 || i >= len(d.projection.Leaves) {
		return document.Link{}, false
	}
	n := d.projection.Leaves[i].Node
	c := &d.caches[i]
	local := geometry.Point{X: point.X - d.origins[i].X, Y: point.Y - d.origins[i].Y}
	for _, span := range n.Spans {
		if !span.HasLink() {
			continue
		}
		for _, r := range c.geom.Selection(textedit.Range{Start: span.Start, End: span.End}) {
			if pointInRect(local, r) {
				return d.model.LinkAt(document.Position{Node: n.ID, Offset: span.Start})
			}
		}
	}
	return document.Link{}, false
}

// InsertLink inserts linked text (or links unchanged selected content) atomically.
func (d *Editor) InsertLink(text, url, title string) error {
	return d.edit(func() error { return d.model.InsertLink(text, url, title) })
}

// EditLink edits visible text and metadata without publishing a temporary range.
func (d *Editor) EditLink(target document.Link, text, url, title string) error {
	return d.edit(func() error { return d.model.EditLink(target, text, url, title) })
}

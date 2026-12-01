package richtext

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
)

// ImageTarget is a snapshot of an image and its owning text node.
// It identifies the image independently of the editor's current selection.
type ImageTarget struct {
	Node uint64
	document.Inline
}

type imageRequest struct {
	target ImageTarget
	state  operationState
}

type imageCommand uint8

const (
	imageEdit imageCommand = iota
	imageDelete
	imageReload
)

// ImageAt resolves an image starting at the position, then one ending there.
// At adjacent image boundaries the image on the right takes precedence.
func (d *Editor) ImageAt(pos document.Position) (ImageTarget, bool) {
	i, ok := d.nodeIndex[pos.Node]
	if !ok {
		return ImageTarget{}, false
	}
	inlines := d.projection.Leaves[i].Node.Inlines
	for _, offset := range []int{pos.Offset, pos.Offset - len(document.ObjectText)} {
		for _, in := range inlines {
			if in.Kind == document.ImageInline && in.Offset == offset {
				return ImageTarget{pos.Node, in}, true
			}
		}
	}
	return ImageTarget{}, false
}

func (d *Editor) currentImage(target ImageTarget) bool {
	current, ok := d.ImageAt(document.Position{Node: target.Node, Offset: target.Offset})
	return ok && current == target
}

// ConnectEditImage requests host UI without changing the current selection.
func (d *Editor) ConnectEditImage(fn func(ImageTarget)) signal.Handle {
	return d.editImageSignal.Connect(func(r imageRequest) {
		if r.state.valid(d) && !d.readOnly && d.currentImage(r.target) {
			fn(r.target)
		}
	})
}

// ConnectReloadImage lets the host invalidate its cache before the editor
// requests this resource again. Refreshing pixels is also allowed in read-only
// documents and never changes selection, revision or undo history.
func (d *Editor) ConnectReloadImage(fn func(ImageTarget)) signal.Handle {
	return d.reloadImageSignal.Connect(func(r imageRequest) {
		if r.state.valid(d) && d.currentImage(r.target) {
			fn(r.target)
		}
	})
}

// ReloadImage refreshes one current image. A host callback can cancel this
// request by replacing the document, selection or widget during notification.
func (d *Editor) ReloadImage(target ImageTarget) error {
	if !d.canImageCommand(imageReload) || !d.currentImage(target) {
		return document.ErrUnavailable
	}
	s := d.operationState()
	d.reloadImageSignal.Emit(imageRequest{target, s})
	if s.valid(d) && d.currentImage(target) {
		d.InvalidateImage(target.Source)
	}
	return nil
}

// DeleteImage removes exactly one image as one undo unit. Stale targets fail.
func (d *Editor) DeleteImage(target ImageTarget) error {
	return d.edit(func() error {
		if !d.currentImage(target) {
			return document.ErrUnavailable
		}
		return d.model.DeleteInline(target.Node, target.Offset)
	})
}

func (d *Editor) canImageCommand(c imageCommand) bool {
	return !d.Destroyed() && !d.suspended && gui.IsEnabled(d) &&
		(c == imageReload && d.imageLoader != nil || c != imageReload && !d.readOnly)
}
func (d *Editor) runImageCommand(c imageCommand, target ImageTarget) {
	if !d.canImageCommand(c) || !d.currentImage(target) {
		return
	}
	switch c {
	case imageEdit:
		d.editImageSignal.Emit(imageRequest{target, d.operationState()})
	case imageDelete:
		d.report(d.DeleteImage(target))
	case imageReload:
		d.report(d.ReloadImage(target))
	}
}

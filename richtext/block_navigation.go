package richtext

import "github.com/golang-gui/goui-richtext/document"

// navigationLines excludes the passive terminal LF row hidden by codeDisplayHeight.
// Explicit End/Right placement can still enter that row and expand the code frame.
func (d *Editor) navigationLines(index int) int {
	c := &d.caches[index]
	n := c.geom.LineCount()
	if d.blocks[index].Kind == document.CodeBlock && n > 1 && c.height < c.textHeight+2*docFramePadV {
		return n - 1
	}
	return n
}

// exitCodeDown creates a body-text landing only when ordinary visual movement
// would leave the final code block. Selection extension never creates structure.
func (d *Editor) exitCodeDown() bool {
	if d.selection.Anchor != d.selection.Caret || len(d.blocks) == 0 || d.readOnly {
		return false
	}
	i, local, ok := d.localPos(d.displayCaret())
	if !ok || i != len(d.blocks)-1 || (d.blocks[i].Kind != document.CodeBlock && d.blocks[i].Kind != document.HTMLBlock) {
		return false
	}
	if d.caches[i].geom.LineIndex(local)+1 < d.navigationLines(i) || !d.prepareEdit() {
		return false
	}
	d.run(d.model.ExitCode)
	return true
}

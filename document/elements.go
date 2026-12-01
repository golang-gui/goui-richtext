package document

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type TaskState uint8

const (
	NotTask TaskState = iota
	TaskUnchecked
	TaskChecked
)

type Alignment uint8

const (
	AlignDefault Alignment = iota
	AlignLeft
	AlignCenter
	AlignRight
)

type InlineKind uint8

const (
	ImageInline InlineKind = iota
	RawInline
	LinkInline
)

// Inline occupies exactly one U+FFFC at Offset in its owning text leaf.
// Text is the image's alternative text, or the uninterpreted inline source.
// LinkInline carries only Source/Title and has no visible label.
type Inline struct {
	Offset              int
	Kind                InlineKind
	Source, Text, Title string
	// AltOmitted distinguishes an HTML image without alt from decorative alt="".
	AltOmitted bool
	// Width and Height are requested CSS pixels in 0..1<<20; zero is intrinsic.
	Width, Height int
}

const ObjectText = "\ufffc"

func validateElement(n Node, parent Kind) error {
	if n.Alignment > AlignRight || n.Alignment != AlignDefault && n.Kind != Paragraph && n.Kind != Heading {
		return errors.New("document: invalid block alignment")
	}
	if n.Kind.IsList() {
		if n.Kind == OrderedList && (n.Start < 0 || n.Start > 999999999 || len(n.Children) > 1000000000-n.Start) {
			return errors.New("document: invalid ordered list numbering")
		}
		if n.Marker != 0 && (n.Kind == BulletList && n.Marker != '-' && n.Marker != '+' && n.Marker != '*' || n.Kind == OrderedList && n.Marker != '.' && n.Marker != ')') {
			return errors.New("document: invalid list marker")
		}
	} else if n.Marker != 0 {
		return errors.New("document: list marker outside a list")
	}

	if n.Task > TaskChecked || n.Task != NotTask && n.Kind != ListItem {
		return errors.New("document: invalid task state")
	}
	if parent == Table && n.Kind != TableRow || parent == TableRow && n.Kind != TableCell || n.Kind == TableRow && parent != Table || n.Kind == TableCell && parent != TableRow {
		return errors.New("document: invalid table hierarchy")
	}
	if n.Header && n.Kind != TableCell {
		return errors.New("document: header outside table cell")
	}
	if n.Kind == Table {
		if len(n.Alignments) == 0 || len(n.Children) == 0 {
			return errors.New("document: table needs columns and rows")
		}
		for _, a := range n.Alignments {
			if a > AlignRight {
				return errors.New("document: invalid table alignment")
			}
		}
		for _, r := range n.Children {
			if len(r.Children) != len(n.Alignments) {
				return errors.New("document: inconsistent table columns")
			}
		}
	} else if len(n.Alignments) > 0 {
		return errors.New("document: alignments outside table")
	}
	previous := -1
	for _, in := range n.Inlines {
		if in.Width < 0 || in.Height < 0 || in.Width > 1<<20 || in.Height > 1<<20 || (in.Width != 0 || in.Height != 0) && in.Kind != ImageInline {
			return errors.New("document: invalid image dimensions")
		}
		if in.Kind == LinkInline && in.Text != "" || in.Kind == RawInline && in.Text == "" || in.AltOmitted && (in.Kind != ImageInline || in.Text != "") {
			return errors.New("document: inconsistent inline metadata")
		}
		if in.Offset <= previous || in.Offset < 0 || in.Offset > len(n.Text)-len(ObjectText) || n.Text[in.Offset:in.Offset+len(ObjectText)] != ObjectText || in.Kind > LinkInline || !utf8.ValidString(in.Source) || !utf8.ValidString(in.Text) || !utf8.ValidString(in.Title) || strings.ContainsAny(in.Source+in.Title, "\r\n") {
			return errors.New("document: invalid inline object")
		}
		previous = in.Offset
	}
	return nil
}
func sliceInlines(in []Inline, start, end, delta int) []Inline {
	var out []Inline
	for _, v := range in {
		if v.Offset >= start && v.Offset+len(ObjectText) <= end {
			v.Offset += delta
			out = append(out, v)
		}
	}
	return out
}
func (p Projection) PlainText(start, end int) string {
	start, end = max(0, start), min(len(p.Text), end)
	if start >= end {
		return ""
	}
	var out strings.Builder
	at := start
	for _, l := range p.Leaves {
		for _, v := range l.Node.Inlines {
			off := l.Start + v.Offset
			if off >= start && off+len(ObjectText) <= end {
				out.WriteString(p.Text[at:off])
				out.WriteString(v.Text)
				at = off + len(ObjectText)
			}
		}
	}
	out.WriteString(p.Text[at:end])
	return out.String()
}
func editableInline(k Kind) bool { return k == Paragraph || k == Heading || k == TableCell }
func (e *Editor) InsertInline(in Inline) error {
	if in.Kind > LinkInline {
		return errors.New("document: invalid inline kind")
	}
	if !e.State().CanInsertInline {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if err := e.replace(d, s, ObjectText); err != nil {
			return err
		}
		p := d.Project()
		leaf := p.Leaves[findLeaf(p, s.Caret.Node)]
		n := nodeAt(d, leaf.Path)
		in.Offset = s.Caret.Offset - len(ObjectText)
		n.Inlines = append(n.Inlines, in)
		slices.SortFunc(n.Inlines, func(a, b Inline) int { return a.Offset - b.Offset })
		return nil
	})
}

// SetTaskList creates tasks from selected blocks or marks existing list items
// as tasks. Existing completion states, list numbering and selection survive.
// Applying it to tasks is a no-op; completion is changed by ToggleTask/SetTask.
func (e *Editor) SetTaskList() error {
	state := e.State()
	if !state.CanSetTaskList {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if !state.CanTask {
			if err := e.wrap(d, s, BulletList); err != nil {
				return err
			}
		}
		for _, leaf := range selectedLeaves(d.Project(), *s) {
			for i := len(leaf.Ancestors) - 1; i >= 0; i-- {
				if leaf.Ancestors[i].Kind == ListItem {
					item := nodeAt(d, leaf.Path[:i+1])
					if item.Task == NotTask {
						item.Task = TaskUnchecked
					}
					break
				}
			}
		}
		return nil
	})
}

// ToggleTaskList removes task list structure when every selected block is a
// task, or creates tasks otherwise. It does not toggle completion.
func (e *Editor) ToggleTaskList() error {
	state := e.State()
	if !state.CanSetTaskList {
		return ErrUnavailable
	}
	if state.TaskList == MarkOn {
		return e.RemoveTaskList()
	}
	return e.SetTaskList()
}

// RemoveTaskList unwraps selected task items without deleting their content.
// Nested blocks, formatting, selection and unaffected list numbering survive.
func (e *Editor) RemoveTaskList() error {
	if e.State().TaskList == MarkOff {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		var paths [][]int
		seen := map[uint64]bool{}
		for _, leaf := range selectedLeaves(d.Project(), *s) {
			for i := len(leaf.Ancestors) - 1; i >= 0; i-- {
				a := leaf.Ancestors[i]
				if a.Kind != ListItem {
					continue
				}
				if a.Task != NotTask && !seen[a.ID] {
					paths = append(paths, slices.Clone(leaf.Path[:i+1]))
					seen[a.ID] = true
				}
				break
			}
		}
		// Later siblings and descendants are removed first, keeping earlier paths valid.
		slices.SortFunc(paths, func(a, b []int) int { return -slices.Compare(a, b) })
		for _, path := range paths {
			children := cloneNodes(nodeAt(d, path).Children)
			at := path[len(path)-1]
			if err := e.unwrap(d, path[:len(path)-1], at, at, children); err != nil {
				return err
			}
		}
		return nil
	})
}

// ToggleTask converts the selected nearest list items to tasks, or toggles all
// selected tasks together. It never interprets typed Markdown punctuation.
func (e *Editor) ToggleTask() error {
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		leaves := selectedLeaves(p, *s)
		ids := map[uint64]bool{}
		var paths [][]int
		all := true
		allTasks := true
		for _, l := range leaves {
			found := false
			for i := len(l.Ancestors) - 1; i >= 0; i-- {
				a := l.Ancestors[i]
				if a.Kind == ListItem {
					found = true
					if !ids[a.ID] {
						ids[a.ID] = true
						paths = append(paths, slices.Clone(l.Path[:i+1]))
						all = all && a.Task == TaskChecked
						allTasks = allTasks && a.Task != NotTask
					}
					break
				}
			}
			if !found {
				return ErrUnavailable
			}
		}
		for _, path := range paths {
			n := nodeAt(d, path)
			n.Task = TaskChecked
			if all || !allTasks {
				n.Task = TaskUnchecked
			}
		}
		return nil
	})
}

// SetTask changes one list item's checkbox without moving the text selection.
func (e *Editor) SetTask(id uint64, checked bool) error {
	return e.change(false, func(d *Document, s *Selection) error {
		var find func([]Node) bool
		find = func(ns []Node) bool {
			for i := range ns {
				n := &ns[i]
				if n.ID == id && n.Kind == ListItem && n.Task != NotTask {
					n.Task = TaskUnchecked
					if checked {
						n.Task = TaskChecked
					}
					return true
				}
				if find(n.Children) {
					return true
				}
			}
			return false
		}
		if !find(d.Children) {
			return ErrUnavailable
		}
		return nil
	})
}

// InlineAt resolves an object at or immediately before a caret position.
func (e *Editor) InlineAt(pos Position) (Inline, bool) {
	p := e.projection
	i := findLeaf(p, pos.Node)
	if i < 0 {
		return Inline{}, false
	}
	for _, in := range p.Leaves[i].Node.Inlines {
		if pos.Offset == in.Offset || pos.Offset == in.Offset+len(ObjectText) {
			return in, true
		}
	}
	return Inline{}, false
}

// UpdateInline replaces metadata only, preserving text positions and history.
func (e *Editor) UpdateInline(node uint64, offset int, in Inline) error {
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		i := findLeaf(p, node)
		if i < 0 {
			return ErrUnavailable
		}
		n := nodeAt(d, p.Leaves[i].Path)
		for j, v := range n.Inlines {
			if v.Offset == offset {
				in.Offset = offset
				n.Inlines[j] = in
				return nil
			}
		}
		return ErrUnavailable
	})
}

// DeleteInline removes the object at exactly offset, independently of the
// current selection. Undo restores the original selection and complete object.
func (e *Editor) DeleteInline(node uint64, offset int) error {
	i := findLeaf(e.projection, node)
	if i < 0 {
		return ErrUnavailable
	}
	for _, in := range e.projection.Leaves[i].Node.Inlines {
		if in.Offset == offset {
			return e.replaceSelection(Selection{Position{node, offset}, Position{node, offset + len(ObjectText)}}, "", false)
		}
	}
	return ErrUnavailable
}

package document

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/rivo/uniseg"
)

type snapshot struct {
	Doc        Document
	Selection  Selection
	Pending    Span
	Projection Projection
	Leaf       *Node
}

type editGroup uint8

const (
	groupTyping editGroup = iota
	groupBackspace
	groupDelete
)

// Editor exclusively owns its document. Commands publish validated copies;
// failure leaves content, selection, revision and history unchanged.
type Editor struct {
	doc             Document
	projection      Projection
	sel             Selection
	pending         Span
	undo, redo      []snapshot
	seq, revision   uint64
	group           bool
	groupAt         time.Time
	groupKind       editGroup
	external        History
	historyBoundary bool
	lastLeafEdit    *LeafEdit
}

func NewEditor(d Document) (*Editor, error) {
	d, err := New(d.Children...)
	if err != nil {
		return nil, err
	}
	e := &Editor{doc: d}
	p := d.Project()
	e.projection = p
	e.sel = Selection{p.Position(0), p.Position(0)}
	var walk func([]Node)
	walk = func(ns []Node) {
		for _, n := range ns {
			e.seq = max(e.seq, n.ID)
			walk(n.Children)
		}
	}
	walk(d.Children)
	e.pending = e.adjacentMarks()
	return e, nil
}
func (e *Editor) Document() Document     { return e.doc.Clone() }
func (e *Editor) Projection() Projection { return e.doc.Clone().Project() }
func (e *Editor) Selection() Selection   { return e.sel }
func (e *Editor) Revision() uint64       { return e.revision }
func (e *Editor) CanUndo() bool {
	if e.external != nil {
		return e.external.CanUndo()
	}
	return len(e.undo) > 0
}
func (e *Editor) CanRedo() bool {
	if e.external != nil {
		return e.external.CanRedo()
	}
	return len(e.redo) > 0
}

// ReplaceDocument imports a validated document as one undoable operation.
// Fresh node identities distinguish whole-document replacements in history.
// Existing selection offsets are clamped into the replacement projection.
func (e *Editor) ReplaceDocument(doc Document) error {
	next, err := New(doc.Children...)
	if err != nil {
		return err
	}
	sequence := e.seq
	var identify func([]Node)
	identify = func(nodes []Node) {
		for i := range nodes {
			sequence++
			nodes[i].ID = sequence
			identify(nodes[i].Children)
		}
	}
	identify(next.Children)
	a, _ := e.projection.Offset(e.sel.Anchor)
	c, _ := e.projection.Offset(e.sel.Caret)
	p := next.Project()
	err = e.publish(next, Selection{p.Position(a), p.Position(c)}, e.snap(), false)
	if err == nil {
		e.seq = sequence
	}
	return err
}

func (e *Editor) BreakGroup() { e.group = false }
func (e *Editor) id() uint64  { e.seq++; return e.seq }

// Published documents are immutable internally; commands edit a detached copy.
// History can retain that value and its projection without cloning it again.
func (e *Editor) snap() snapshot {
	return snapshot{Doc: e.doc, Selection: e.sel, Pending: e.pending, Projection: e.projection}
}
func (e *Editor) SetSelection(sel Selection) error {
	p := e.projection
	if _, err := p.Offset(sel.Anchor); err != nil {
		return err
	}
	if _, err := p.Offset(sel.Caret); err != nil {
		return err
	}
	if sel != e.sel {
		e.group = false
		e.sel = sel
		e.pending = e.adjacentMarks()
		if sel.Empty() {
			n := p.Leaves[findLeaf(p, sel.Caret.Node)].Node
			if len(n.Text) > 0 && sel.Caret.Offset == len(n.Text) {
				// Explicit navigation to the paragraph's end is outside its final
				// inline run. Typing immediately after applying a style still
				// inherits that style through accept, without a navigation event.
				e.pending = Span{Foreground: e.pending.Foreground, Background: e.pending.Background}
			}
		}
	}
	return nil
}
func (e *Editor) adjacentMarks() Span {
	var out Span
	p := e.projection
	i := findLeaf(p, e.sel.Caret.Node)
	if i < 0 {
		return out
	}
	pos := e.sel.Caret.Offset
	for _, s := range p.Leaves[i].Node.Spans {
		if s.Start <= pos && pos < s.End || pos > 0 && s.End == pos {
			if s.Foreground.Set {
				out.Foreground = s.Foreground
			}
			if s.Background.Set {
				out.Background = s.Background
			}
			out.Bold = out.Bold || s.Bold
			out.Italic = out.Italic || s.Italic
			out.Strike = out.Strike || s.Strike
			out.Underline = out.Underline || s.Underline
			out.Code = out.Code || s.Code
			if s.HasLink() {
				out.Link = s.Link
				out.LinkPresent = s.LinkPresent
				out.LinkTitle = s.LinkTitle
			}
		}
	}
	if pos > 0 {
		pos--
	}
	out.Foreground, out.Background = ColorAt(p.Leaves[i].Node.Spans, pos)
	return out
}
func (e *Editor) Marks() Span {
	if e.sel.Empty() {
		return e.pending
	}
	p := e.projection
	a, b, _, _ := ordered(p, e.sel)
	out := Span{Bold: true, Italic: true, Strike: true, Underline: true, Code: true}
	any := false
	codeSeen := false
	linkSet := false
	uniformLink := true
	for _, l := range p.Leaves {
		start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
		if start >= end {
			continue
		}
		any = true
		out.Bold = out.Bold && HasAttr(l.Node.Spans, start, end, AttrBold)
		out.Italic = out.Italic && HasAttr(l.Node.Spans, start, end, AttrItalic)
		out.Strike = out.Strike && HasAttr(l.Node.Spans, start, end, AttrStrike)
		out.Underline = out.Underline && HasAttr(l.Node.Spans, start, end, AttrUnderline)
		_, code, codeText := attributeCoverage(l.Node, start, end, AttrCode)
		if codeText {
			codeSeen = true
			out.Code = out.Code && code
		}
		if !HasAttr(l.Node.Spans, start, end, AttrLink) {
			uniformLink = false
		}
		for _, s := range l.Node.Spans {
			if !s.HasLink() || s.Start >= end || s.End <= start {
				continue
			}
			if !linkSet {
				out.Link, out.LinkTitle = s.Link, s.LinkTitle
				out.LinkPresent = s.LinkPresent
				linkSet = true
			} else if out.Link != s.Link || out.LinkTitle != s.LinkTitle {
				uniformLink = false
			}
		}
	}
	if !any {
		return Span{}
	}
	out.Code = out.Code && codeSeen
	if !uniformLink {
		out.Link = ""
		out.LinkPresent = false
		out.LinkTitle = ""
		out.LinkTitle = ""
	}
	var mixed bool
	out.Foreground, mixed = e.selectionColor(false)
	if mixed {
		out.Foreground = TextColor{}
	}
	out.Background, mixed = e.selectionColor(true)
	if mixed {
		out.Background = TextColor{}
	}
	return out
}
func (e *Editor) change(coalesce bool, fn func(*Document, *Selection) error) error {
	before := e.snap()
	next := e.doc.Clone()
	sel := e.sel
	if err := fn(&next, &sel); err != nil {
		return err
	}
	return e.publish(next, sel, before, coalesce)
}

func (e *Editor) publish(next Document, sel Selection, before snapshot, coalesce bool) error {
	// Keep the same editable parent line that New installs on import. Deleting
	// a preceding block must not leave a marker-only item without its own caret
	// position, or make importing the serialized result add a new paragraph.
	var parents func([]Node)
	parents = func(ns []Node) {
		for i := range ns {
			if ns[i].Kind == ListItem && len(ns[i].Children) > 0 && ns[i].Children[0].Kind.IsList() {
				ns[i].Children = slices.Insert(ns[i].Children, 0, Node{ID: e.id(), Kind: Paragraph})
			}
			parents(ns[i].Children)
		}
	}
	parents(next.Children)
	if err := next.Validate(); err != nil {
		return err
	}
	p := next.Project()
	if _, err := p.Offset(sel.Anchor); err != nil {
		return err
	}
	if _, err := p.Offset(sel.Caret); err != nil {
		return err
	}
	if reflect.DeepEqual(e.doc, next) {
		e.sel = sel
		return nil
	}
	e.accept(next, sel, p, before, coalesce)
	return nil
}

func (e *Editor) accept(next Document, sel Selection, p Projection, before snapshot, coalesce bool) {
	e.lastLeafEdit = nil
	e.historyBoundary = !coalesce || !e.group || time.Since(e.groupAt) > time.Second
	if e.external == nil && (!coalesce || !e.group || time.Since(e.groupAt) > time.Second) {
		e.undo = append(e.undo, before)
		if len(e.undo) > 256 {
			e.undo = slices.Delete(e.undo, 0, len(e.undo)-256)
		}
	}
	e.doc, e.sel = next, sel
	e.projection = p
	e.pending = e.adjacentMarks()
	e.redo = nil
	e.revision++
	e.group = coalesce
	e.groupAt = time.Now()
}
func (e *Editor) history(redo bool) bool {
	if e.external != nil {
		if redo {
			return e.external.Redo()
		}
		return e.external.Undo()
	}
	src, dst := &e.undo, &e.redo
	if redo {
		src, dst = &e.redo, &e.undo
	}
	if len(*src) == 0 {
		return false
	}
	s := (*src)[len(*src)-1]
	var current snapshot
	next, projection := s.Doc, s.Projection
	if s.Leaf != nil {
		i := findLeaf(e.projection, s.Leaf.ID)
		if i < 0 {
			return false
		}
		leaf := e.projection.Leaves[i]
		n := leaf.Node
		current = snapshot{Leaf: &n, Selection: e.sel, Pending: e.pending}
		next = clonePath(e.doc, leaf.Path)
		*nodeAt(&next, leaf.Path) = *s.Leaf
		projection = e.replaceLeafProjection(next, i)
	} else {
		current = e.snap()
	}
	(*src)[len(*src)-1] = snapshot{}
	*src = (*src)[:len(*src)-1]
	*dst = append(*dst, current)
	e.doc, e.sel, e.pending = next, s.Selection, s.Pending
	e.projection = projection
	e.revision++
	e.lastLeafEdit = nil
	e.group = false
	return true
}
func (e *Editor) Undo() bool { return e.history(false) }
func (e *Editor) Redo() bool { return e.history(true) }

func ordered(p Projection, s Selection) (int, int, Position, Position) {
	a, _ := p.Offset(s.Anchor)
	b, _ := p.Offset(s.Caret)
	if a > b {
		return b, a, s.Caret, s.Anchor
	}
	return a, b, s.Anchor, s.Caret
}

func removeNodes(ns []Node, ids map[uint64]bool) []Node {
	var out []Node
	for _, n := range ns {
		if ids[n.ID] {
			continue
		}
		if n.Container() {
			n.Children = removeNodes(n.Children, ids)
			if len(n.Children) == 0 {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}
func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ToValidUTF8(s, "�")
}
func breaksAfter(points []int, start, end int, insert string) []int {
	var out []int
	for _, p := range points {
		if p < start {
			out = append(out, p)
		} else if p >= end {
			out = append(out, p+len(insert)-(end-start))
		}
	}
	for i, c := range []byte(insert) {
		if c == '\n' {
			out = append(out, start+i)
		}
	}
	slices.Sort(out)
	return out
}
func clipSpans(spans []Span, start, end, delta int) []Span {
	var out []Span
	for _, s := range spans {
		a, b := max(start, s.Start), min(end, s.End)
		if a < b {
			s.Start, s.End = a+delta, b+delta
			out = append(out, s)
		}
	}
	return out
}

// retainedHTMLAfterEdit maps the original neutral wrappers through an edit
// confined to one leaf. Wrappers follow surviving text; replacement text joins
// a wrapper only when the entire replacement range is inside that wrapper.
func retainedHTMLAfterEdit(spans []Span, start, end, insertLen int) []Span {
	delta := insertLen - (end - start)
	var out []Span
	for _, sp := range spans {
		if sp.RawHTMLOpen == "" {
			continue
		}
		switch {
		case end <= sp.Start:
			sp.Start += delta
			sp.End += delta
		case start >= sp.End:
		case start <= sp.Start && end >= sp.End:
			continue // The user selected and removed the whole wrapper.
		case sp.Start <= start && end <= sp.End:
			sp.End += delta
			if sp.End <= sp.Start {
				continue
			}
		case start < sp.Start:
			sp.Start, sp.End = start+insertLen, sp.End+delta
		default:
			sp.End = start
		}
		out = append(out, sp)
	}
	return out
}

func withoutRetainedHTML(spans []Span) []Span {
	out := spans[:0]
	for _, sp := range spans {
		if sp.RawHTMLOpen == "" {
			out = append(out, sp)
		}
	}
	return out
}

func (e *Editor) replace(d *Document, sel *Selection, text string) error {
	return e.replaceProjected(d, sel, text, d.Project())
}

func (e *Editor) replaceProjected(d *Document, sel *Selection, text string, p Projection) error {
	_, _, a, b := ordered(p, *sel)
	li, ri := findLeaf(p, a.Node), findLeaf(p, b.Node)
	left, right := p.Leaves[li], p.Leaves[ri]
	var retained []Span
	if li == ri {
		retained = retainedHTMLAfterEdit(left.Node.Spans, a.Offset, b.Offset, len(text))
	}
	if li != ri {
		if a.Offset == 0 && li == 0 && ri == len(p.Leaves)-1 && b.Offset == len(right.Node.Text) {
			n := Node{ID: e.id(), Kind: Paragraph, Text: text}
			if e.pending.hasAnyAttrs() && len(text) > 0 {
				sp := e.pending
				sp.Start = 0
				sp.End = len(text)
				n.Spans = NormalizeSpans(text, []Span{sp})
			}
			for i, c := range []byte(text) {
				if c == '\n' {
					n.HardBreaks = append(n.HardBreaks, i)
				}
			}
			root := d.Children[0]
			d.Children = []Node{n}
			// Replacing a whole document that begins with a list keeps the
			// first item's list formatting, like replacing its selected text.
			// Deleting everything still leaves an ordinary empty document.
			if text != "" {
				d.Children = []Node{replacementContainer(root, n)}
				if root.Kind == Rule {
					d.Children = []Node{root, n}
				}
				if root.Kind == Table {
					for i := range root.Children {
						for j := range root.Children[i].Children {
							cell := &root.Children[i].Children[j]
							cell.Text = ""
							cell.Spans = nil
							cell.HardBreaks = nil
							cell.Inlines = nil
						}
					}
					n.Kind = TableCell
					n.Header = root.Children[0].Children[0].Header
					root.Children[0].Children[0] = n
					d.Children = []Node{root, {ID: e.id(), Kind: Paragraph}}
				}
			}
			pos := Position{n.ID, len(text)}
			*sel = Selection{pos, pos}
			return nil
		}
		structural := false
		for _, l := range p.Leaves[li : ri+1] {
			structural = structural || l.Node.Kind == TableCell
		}
		if structural {
			return e.replaceCells(d, sel, p, li, ri, a, b, text)
		}
		// A half-open selection ending at the next block's beginning does not
		// select that block. Remove the complete preceding leaves, retaining the
		// unselected block's identity, formatting and container instead of merging
		// its contents into the selected left block.
		if text == "" && a.Offset == 0 && b.Offset == 0 {
			ids := make(map[uint64]bool, ri-li)
			for _, leaf := range p.Leaves[li:ri] {
				ids[leaf.Node.ID] = true
			}
			d.Children = removeNodes(d.Children, ids)
			*sel = Selection{b, b}
			return nil
		}
		if literalBlock(left.Node.Kind) && !literalBlock(right.Node.Kind) && richSuffix(right.Node, b.Offset) {
			// A literal block cannot own rich objects or HTML wrappers. Keep
			// the unselected rich suffix in its own original block instead of
			// dropping objects or forcing them into invalid literal content.
			n := nodeAt(d, left.Path)
			n.Text = left.Node.Text[:a.Offset] + text
			tail := nodeAt(d, right.Path)
			tail.Text = right.Node.Text[b.Offset:]
			tail.Spans = NormalizeSpans(tail.Text, clipSpans(right.Node.Spans, b.Offset, len(right.Node.Text), -b.Offset))
			tail.Inlines = sliceInlines(right.Node.Inlines, b.Offset, len(right.Node.Text), -b.Offset)
			tail.HardBreaks = breaksAfter(right.Node.HardBreaks, 0, b.Offset, "")
			ids := map[uint64]bool{}
			for _, l := range p.Leaves[li+1 : ri] {
				ids[l.Node.ID] = true
			}
			pos := Position{n.ID, len(n.Text)}
			if n.Text == "" {
				ids[n.ID] = true
				pos = Position{tail.ID, 0}
			}
			d.Children = removeNodes(d.Children, ids)
			*sel = Selection{pos, pos}
			return nil
		}
	}
	n := nodeAt(d, left.Path)
	n.Inlines = append(sliceInlines(left.Node.Inlines, 0, a.Offset, 0), sliceInlines(right.Node.Inlines, b.Offset, len(right.Node.Text), a.Offset+len(text)-b.Offset)...)
	if n.Kind == Rule {
		n.Kind = Paragraph
	}
	spans := clipSpans(n.Spans, 0, a.Offset, 0)
	inserted := e.pending
	inserted.Start, inserted.End = a.Offset, a.Offset+len(text)
	if inserted.hasAnyAttrs() && inserted.Start < inserted.End {
		spans = append(spans, inserted)
	}
	spans = append(spans, clipSpans(right.Node.Spans, b.Offset, len(right.Node.Text), a.Offset+len(text)-b.Offset)...)
	if li == ri {
		spans = append(withoutRetainedHTML(spans), retained...)
	}
	var hard []int
	for _, off := range n.HardBreaks {
		if off < a.Offset {
			hard = append(hard, off)
		}
	}
	for i, c := range []byte(text) {
		if c == '\n' {
			hard = append(hard, a.Offset+i)
		}
	}
	for _, off := range right.Node.HardBreaks {
		if off >= b.Offset {
			hard = append(hard, off+a.Offset+len(text)-b.Offset)
		}
	}
	n.Text = n.Text[:a.Offset] + text + right.Node.Text[b.Offset:]
	n.Spans = NormalizeSpans(n.Text, spans)
	n.HardBreaks = hard
	if n.Kind == Heading && strings.ContainsRune(n.Text, '\n') {
		n.Kind = Paragraph
		n.Level = 0
	}
	if n.Kind == CodeBlock || n.Kind == HTMLBlock {
		n.Spans = nil
		n.HardBreaks = nil
	}
	if ri > li {
		joinedLists := text == "" && li+1 == ri && a.Offset == len(left.Node.Text) && b.Offset == 0 &&
			joinOrderedListsAcrossParagraph(d, left, right)
		if !joinedLists {
			ids := map[uint64]bool{}
			for i := li + 1; i <= ri; i++ {
				ids[p.Leaves[i].Node.ID] = true
			}
			d.Children = removeNodes(d.Children, ids)
		}
	}
	*sel = Selection{Position{n.ID, a.Offset + len(text)}, Position{n.ID, a.Offset + len(text)}}
	return nil
}

func replacementContainer(root, text Node) Node {
	switch root.Kind {
	case Quote, ListItem:
		root.Children = []Node{replacementContainer(root.Children[0], text)}
		return root
	case BulletList, OrderedList:
		root.Children = []Node{replacementContainer(root.Children[0], text)}
		return root
	}
	return text
}

// InsertText inserts literal rich text. Markdown punctuation has no special
// meaning. Newlines are hard breaks; Enter's structural split is separate.
func (e *Editor) InsertText(text string, coalesce bool) error {
	text = normalizeText(text)
	if text == "" {
		if e.sel.Empty() {
			return nil
		}
		if handled, err := e.deleteSelectedTaskListGap(); handled {
			return err
		}
	}
	coalesce = coalesce && e.sel.Empty() && !strings.ContainsRune(text, '\n')
	if coalesce {
		e.prepareGroup(groupTyping)
	}
	pending := e.pending
	err := e.replaceSelection(e.sel, text, coalesce)
	if err == nil && text != "" && !strings.ContainsRune(text, '\n') {
		i := findLeaf(e.projection, e.sel.Caret.Node)
		if i >= 0 && editableInline(e.projection.Leaves[i].Node.Kind) {
			// Continuing a committed run uses the marks that produced that
			// text, not a different run beginning immediately to its right.
			e.pending = pending
		}
	}
	return err
}

func (e *Editor) prepareGroup(kind editGroup) {
	if e.groupKind != kind {
		e.group = false
	}
	e.groupKind = kind
}

// Text edits in one leaf copy only its ancestor path. Unchanged nodes remain
// immutable, and history retains the replaced leaf rather than an entire tree.
func (e *Editor) replaceSelection(sel Selection, text string, coalesce bool) error {
	if sel.Anchor.Node != sel.Caret.Node {
		return e.change(coalesce, func(d *Document, s *Selection) error {
			*s = sel
			return e.replace(d, s, text)
		})
	}
	leaf := e.projection.Leaves[findLeaf(e.projection, sel.Caret.Node)]
	next := clonePath(e.doc, leaf.Path)
	n := leaf.Node
	before := snapshot{Leaf: &n, Selection: e.sel, Pending: e.pending}
	if err := e.replaceProjected(&next, &sel, text, e.projection); err != nil {
		return err
	}
	node := nodeAt(&next, leaf.Path)
	if reflect.DeepEqual(n, *node) {
		e.sel = sel
		return nil
	}
	// Only this leaf was copied and changed; every other node and identity
	// remains part of the already validated immutable document.
	parent := Paragraph
	if len(leaf.Ancestors) > 0 {
		parent = leaf.Ancestors[len(leaf.Ancestors)-1].Kind
	}
	if node.ID != n.ID || node.Container() {
		return errors.New("document: invalid replacement identity")
	}
	if err := validateNode(*node, parent); err != nil {
		return err
	}
	for _, pos := range []Position{sel.Anchor, sel.Caret} {
		if pos.Node != node.ID || !boundary(node.Text, pos.Offset) {
			return errors.New("document: invalid replacement position")
		}
	}
	p := e.replaceLeafProjection(next, findLeaf(e.projection, n.ID))
	e.accept(next, sel, p, before, coalesce)
	e.lastLeafEdit = &LeafEdit{Revision: e.revision, Root: leaf.Path[0], Path: append([]int(nil), leaf.Path...), Before: n, After: *node}
	return nil
}

// The current projection has one owner. Structural history takes ownership of
// it when publishing a new projection, and transfers it back when popped.
// Leaf history stores no projection; a text-only change can reuse its ranges,
// paths and identity index instead of allocating every leaf again.
func (e *Editor) replaceLeafProjection(next Document, index int) Projection {
	p := e.projection
	leaf := &p.Leaves[index]
	n := *nodeAt(&next, leaf.Path)
	delta := len(n.Text) - len(leaf.Node.Text)
	p.Text = p.Text[:leaf.Start] + n.Text + p.Text[leaf.End:]
	leaf.Node, leaf.End = n, leaf.End+delta
	parents := make(map[uint64]Node, len(leaf.Ancestors))
	for i, a := range leaf.Ancestors {
		parents[a.ID] = *nodeAt(&next, leaf.Path[:i+1])
	}
	for i := range p.Leaves {
		l := &p.Leaves[i]
		if i > index {
			l.Start += delta
			l.End += delta
		}
		for j, a := range l.Ancestors {
			if parent, ok := parents[a.ID]; ok {
				l.Ancestors[j] = parent
			}
		}
	}
	return p
}

func clonePath(d Document, path []int) Document {
	d.Children = slices.Clone(d.Children)
	ns := d.Children
	for _, i := range path[:len(path)-1] {
		ns[i].Children = slices.Clone(ns[i].Children)
		ns = ns[i].Children
	}
	return d
}
func (e *Editor) Preview(text string) (Document, Selection, error) {
	d := e.doc.Clone()
	s := e.sel
	err := e.replaceProjected(&d, &s, normalizeText(text), e.projection)
	return d, s, err
}

func (e *Editor) Delete(forward bool) error {
	if !e.sel.Empty() {
		return e.InsertText("", false)
	}
	if handled, err := e.deleteTaskListGap(forward); handled {
		return err
	}
	if !forward {
		if handled, err := e.deleteLeadingEmptyParagraph(); handled {
			return err
		}
		if handled, err := e.deleteEmptyHeading(); handled {
			return err
		}
		if handled, err := e.deleteEmptyAfterHeading(); handled {
			return err
		}
	}
	if handled, err := e.deleteEmptyBeforeHeading(forward); handled {
		return err
	}
	p := e.projection
	i := findLeaf(p, e.sel.Caret.Node)
	l := p.Leaves[i]
	off := e.sel.Caret.Offset
	if l.Node.Kind == Rule {
		return e.change(false, func(d *Document, s *Selection) error {
			d.Children = removeNodes(d.Children, map[uint64]bool{l.Node.ID: true})
			if len(d.Children) == 0 {
				d.Children = []Node{{ID: e.id(), Kind: Paragraph}}
			}
			next := d.Project()
			pos := next.Position(min(l.Start, len(next.Text)))
			*s = Selection{pos, pos}
			return nil
		})
	}
	other := e.sel.Caret
	if forward && off == len(l.Node.Text) {
		if i+1 == len(p.Leaves) {
			return nil
		}
		if l.Node.Kind == TableCell || p.Leaves[i+1].Node.Kind == TableCell {
			return nil
		}
		other = Position{p.Leaves[i+1].Node.ID, 0}
	} else if !forward && off == 0 {
		switch e.blockStartBackspace() {
		case backspaceAlignment:
			return e.SetParagraphAlignment(AlignDefault)
		case backspaceParagraph:
			return e.SetBlock(Paragraph, 0)
		case backspaceQuote:
			return e.Wrap(Quote)
		case backspaceList:
			return e.removeListMarker()
		case backspaceListJoin:
			return e.joinPreviousListItem()
		case backspaceTask:
			return e.RemoveTaskList()
		}
		if i == 0 {
			return nil
		}
		prev := p.Leaves[i-1]
		if l.Node.Kind == TableCell || prev.Node.Kind == TableCell {
			return nil
		}
		other = Position{prev.Node.ID, len(prev.Node.Text)}
	} else {
		g := uniseg.NewGraphemes(l.Node.Text)
		prev := 0
		for g.Next() {
			_, end := g.Positions()
			if forward && end > off {
				other.Offset = end
				break
			}
			if !forward && end >= off {
				other.Offset = prev
				break
			}
			prev = end
		}
	}
	coalesce := other.Node == e.sel.Caret.Node
	if coalesce {
		start, end := min(other.Offset, off), max(other.Offset, off)
		coalesce = !strings.Contains(l.Node.Text[start:end], ObjectText)
	}
	if coalesce {
		kind := groupBackspace
		if forward {
			kind = groupDelete
		}
		e.prepareGroup(kind)
	}
	return e.replaceSelection(Selection{Anchor: other, Caret: e.sel.Caret}, "", coalesce)
}

func splitNode(n Node, off int, id uint64) (Node, Node) {
	left, right := n, n
	right.ID = id
	left.Inlines = sliceInlines(n.Inlines, 0, off, 0)
	right.Inlines = sliceInlines(n.Inlines, off, len(n.Text), -off)
	left.Text, right.Text = n.Text[:off], n.Text[off:]
	left.Spans = clipSpans(n.Spans, 0, off, 0)
	right.Spans = clipSpans(n.Spans, off, len(n.Text), -off)
	left.HardBreaks = nil
	right.HardBreaks = nil
	for _, b := range n.HardBreaks {
		if b < off {
			left.HardBreaks = append(left.HardBreaks, b)
		} else {
			right.HardBreaks = append(right.HardBreaks, b-off)
		}
	}
	if right.Kind == Heading {
		right.Kind = Paragraph
		right.Level = 0
	}
	return left, right
}

func (e *Editor) Split() error {
	if handled, err := e.splitRootAtEnd(); handled {
		return err
	}
	return e.change(false, e.split)
}

func (e *Editor) split(d *Document, s *Selection) error {
	if !s.Empty() {
		if err := e.replace(d, s, ""); err != nil {
			return err
		}
	}
	p := d.Project()
	leaf := p.Leaves[findLeaf(p, s.Caret.Node)]
	n := leaf.Node
	if n.Kind == TableCell {
		return e.replace(d, s, "\n")
	}
	if n.Kind == CodeBlock || n.Kind == HTMLBlock {
		return e.replace(d, s, "\n")
	}
	if len(leaf.Path) > 1 && n.Kind == Paragraph && n.Text == "" {
		parent := nodeAt(d, leaf.Path[:len(leaf.Path)-1])
		if parent.Kind == ListItem && len(parent.Children) > 1 && leaf.Path[len(leaf.Path)-1] > 0 {
			// Enter on an empty continuation starts a sibling item. The preceding
			// paragraph/sublist stays with its parent; no empty paragraph is left.
			itemPath := leaf.Path[:len(leaf.Path)-1]
			at := leaf.Path[len(leaf.Path)-1]
			tail := cloneNodes(parent.Children[at:])
			parent.Children = parent.Children[:at]
			listPath := itemPath[:len(itemPath)-1]
			items := childrenAt(d, listPath)
			itemAt := itemPath[len(itemPath)-1]
			task := parent.Task
			if task != NotTask {
				task = TaskUnchecked
			}
			blank := false
			if itemAt+1 < len(*items) {
				blank = (*items)[itemAt+1].BlankBefore
				(*items)[itemAt+1].BlankBefore = false
			} else if !nodeAt(d, listPath).Tight {
				for j, child := range parent.Children {
					if j > 0 && child.Kind == Paragraph && child.Text != "" {
						blank = true
					}
				}
			}
			*items = slices.Insert(*items, itemAt+1, Node{ID: e.id(), Kind: ListItem, Task: task, BlankBefore: blank, Children: tail})
			return nil
		}
		if parent.Kind == ListItem && len(parent.Children) == 1 {
			// An empty item exits this list layer. Descendants and following
			// items retain their order; nested items become parent continuation.
			r, ok := selectedList(p, *s)
			if ok {
				container := nodeAt(d, r.path)
				start := container.Start
				restart := container.Kind == OrderedList && r.last+1 < len(container.Children)
				if restart && r.first > 0 && container.Children[r.first-1].Task != NotTask && container.Children[r.last+1].Task != NotTask {
					// Keep the two parts of a numbered task list eligible to rejoin.
					start += r.first
				}
				if err := e.unwrap(d, r.path, r.first, r.last, []Node{n}); err != nil {
					return err
				}
				// Ordinary ordered lists restart on the right, following Typora.
				parent := childrenAt(d, r.path[:len(r.path)-1])
				for i := range *parent {
					group := &(*parent)[i]
					if restart && group.Kind == OrderedList && i > 0 && (*parent)[i-1].ID == n.ID {
						group.Start = start
					}
				}
				parentPath := r.path[:len(r.path)-1]
				if len(parentPath) > 0 {
					item := nodeAt(d, parentPath)
					if item.Kind == ListItem && item.Children[len(item.Children)-1].ID == n.ID {
						outer := nodeAt(d, parentPath[:len(parentPath)-1])
						if outer.Kind.IsList() {
							outer.Tight = false
							for i := 1; i < len(outer.Children); i++ {
								outer.Children[i].BlankBefore = true
							}
						}
					}
				}
				return nil
			}
		}
		if parent.Kind == Quote {
			path := leaf.Path[:len(leaf.Path)-1]
			at := leaf.Path[len(leaf.Path)-1]
			return e.unwrap(d, path, at, at, []Node{n})
		}
	}
	// Enter starts a new paragraph; structural splits elsewhere preserve alignment.
	left, right := splitNode(n, s.Caret.Offset, e.id())
	if n.Kind == Heading && s.Caret.Offset > 0 && s.Caret.Offset < len(n.Text) {
		// Splitting heading content continues the same heading level.
		// Enter at its end still starts ordinary prose.
		right.Kind, right.Level = Heading, n.Level
	}
	if n.Kind == Heading && n.Text != "" && s.Caret.Offset == 0 {
		// Enter before a heading inserts blank prose above it. The original
		// heading moves intact, including its identity and presentation.
		left, right = Node{ID: right.ID, Kind: Paragraph}, n
	} else {
		right.Alignment = AlignDefault
	}
	if n.Kind == Rule {
		left = n
		right = Node{ID: right.ID, Kind: Paragraph}
	}
	parentPath := leaf.Path[:len(leaf.Path)-1]
	siblings := childrenAt(d, parentPath)
	at := leaf.Path[len(leaf.Path)-1]
	if len(parentPath) > 0 && nodeAt(d, parentPath).Kind == ListItem && at == 0 {
		item := nodeAt(d, parentPath)
		tail := append([]Node{right}, cloneNodes(item.Children[at+1:])...)
		if right.Text == "" && len(tail) > 1 && tail[1].Kind != Paragraph {
			tail[1].BlankBefore = false
		}
		// At the beginning (including an empty parent), the existing content
		// and descendants move together to the right of the new empty marker.
		item.Children = append(item.Children[:at], left)
		newItem := Node{ID: e.id(), Kind: ListItem, Children: tail, Task: item.Task}
		if newItem.Task != NotTask {
			newItem.Task = TaskUnchecked
		}
		listPath := parentPath[:len(parentPath)-1]
		items := childrenAt(d, listPath)
		// Splitting an item rewrites that group's item separators compactly.
		// Boundaries to other editing groups remain outside this container.
		for i := range *items {
			(*items)[i].BlankBefore = false
		}
		itemAt := parentPath[len(parentPath)-1]
		*items = slices.Insert(*items, itemAt+1, newItem)
	} else {
		*siblings = slices.Replace(*siblings, at, at+1, left, right)
	}
	pos := Position{right.ID, 0}
	*s = Selection{pos, pos}
	return nil
}

// InsertLineBreak keeps a visual line inside a paragraph, using Markdown's
// ordinary LF spelling when surrounded by text. At an edge, retain an explicit
// hard break so saving and reopening cannot silently discard the new line.
func (e *Editor) InsertLineBreak() error {
	return e.change(false, func(d *Document, s *Selection) error {
		if err := e.replace(d, s, "\n"); err != nil {
			return err
		}
		p := d.Project()
		leaf := p.Leaves[findLeaf(p, s.Caret.Node)]
		if leaf.Node.Kind != Paragraph || s.Caret.Offset == len(leaf.Node.Text) {
			return nil
		}
		n := nodeAt(d, leaf.Path)
		for i, at := range n.HardBreaks {
			if at == s.Caret.Offset-1 {
				n.HardBreaks = slices.Delete(n.HardBreaks, i, i+1)
				break
			}
		}
		if len(n.HardBreaks) == 0 {
			n.HardBreaks = nil
		}
		return nil
	})
}

// A top-level paragraph or heading split at its end changes just one root and
// inserts one empty paragraph. Published trees are immutable, so unchanged
// roots can be retained while the new root slice is built. Keep the ordinary
// full validation, projection, selection checks and structural history.
func (e *Editor) splitRootAtEnd() (bool, error) {
	if !e.sel.Empty() {
		return false, nil
	}
	i := findLeaf(e.projection, e.sel.Caret.Node)
	if i < 0 {
		return false, nil
	}
	leaf := e.projection.Leaves[i]
	if len(leaf.Path) != 1 || e.sel.Caret.Offset != len(leaf.Node.Text) ||
		leaf.Node.Kind != Paragraph && leaf.Node.Kind != Heading {
		return false, nil
	}
	at := leaf.Path[0]
	before := e.snap()
	left, right := splitNode(leaf.Node, e.sel.Caret.Offset, e.id())
	right.Alignment = AlignDefault
	children := make([]Node, len(e.doc.Children)+1)
	copy(children, e.doc.Children[:at])
	children[at], children[at+1] = left, right
	copy(children[at+2:], e.doc.Children[at+1:])
	pos := Position{Node: right.ID}
	return true, e.publish(Document{Children: children}, Selection{Anchor: pos, Caret: pos}, before, false)
}

func (e *Editor) Toggle(attr Attr) error {
	if attr < AttrBold || attr > AttrCode && attr != AttrUnderline {
		return errors.New("document: invalid toggle attribute")
	}
	if !e.State().CanFormat {
		return ErrUnavailable
	}
	selection := e.sel
	if e.sel.Empty() {
		if scope, ok := e.formatScope(attr); ok {
			selection = scope
		} else {
			e.pending.setAttr(attr, !e.pending.Attr(attr))
			if attr == AttrCode && e.pending.Code {
				e.pending.Bold = false
				e.pending.Italic = false
				e.pending.Strike = false
				e.pending.Underline = false
			}
			if attr != AttrCode {
				e.pending.Code = false
			}
			e.group = false
			return nil
		}
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		a, b, _, _ := ordered(p, selection)
		remove := true
		for _, l := range p.Leaves {
			start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
			if start < end && editableInline(l.Node.Kind) {
				_, full, eligible := attributeCoverage(l.Node, start, end, attr)
				if eligible {
					remove = remove && full
				}
			}
		}
		for _, l := range p.Leaves {
			start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
			if start >= end || !editableInline(l.Node.Kind) {
				continue
			}
			n := nodeAt(d, l.Path)
			if remove {
				n.Spans = removeAttr(len(n.Text), n.Spans, start, end, attr)
			} else {
				if attr == AttrCode {
					for _, a := range []Attr{AttrBold, AttrItalic, AttrStrike, AttrUnderline} {
						n.Spans = removeAttr(len(n.Text), n.Spans, start, end, a)
					}
				} else {
					n.Spans = removeAttr(len(n.Text), n.Spans, start, end, AttrCode)
				}
				n.Spans = NormalizeSpans(n.Text, append(n.Spans, Span{Start: start, End: end}.withAttr(attr, true)))
			}
		}
		return nil
	})
}
func (e *Editor) SetLink(url, title string) error {
	if err := validateLink(url, title); err != nil {
		return err
	}
	if e.sel.Empty() {
		e.pending.Link = url
		e.pending.LinkPresent = false
		e.pending.LinkTitle = title
		e.group = false
		return nil
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		a, b, _, _ := ordered(p, *s)
		for _, l := range p.Leaves {
			start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
			if start < end && editableInline(l.Node.Kind) {
				n := nodeAt(d, l.Path)
				n.Spans = SetLink(len(n.Text), n.Spans, start, end, url)
				for i := range n.Spans {
					if n.Spans[i].Link == url && n.Spans[i].Start >= start && n.Spans[i].End <= end {
						n.Spans[i].LinkTitle = title
					}
				}
			}
		}
		return nil
	})
}

func (e *Editor) SetBlock(kind Kind, level int) error {
	if kind != Paragraph && kind != Heading && kind != CodeBlock && kind != Rule && kind != HTMLBlock {
		return errors.New("document: invalid leaf kind")
	}
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		for _, l := range selectedLeaves(p, *s) {
			if l.Node.Kind == TableCell || len(l.Node.Inlines) > 0 && (kind == CodeBlock || kind == HTMLBlock) {
				return ErrUnavailable
			}
			n := nodeAt(d, l.Path)
			if n.Kind == CodeBlock && kind == Paragraph {
				for i := range n.Text {
					if n.Text[i] == '\n' {
						n.HardBreaks = append(n.HardBreaks, i)
					}
				}
			}
			n.Kind = kind
			if kind != Paragraph && kind != Heading {
				n.Alignment = AlignDefault
			}
			n.Level = 0
			if kind == Heading {
				n.Level = level
				n.Text = strings.ReplaceAll(n.Text, "\n", " ")
				n.HardBreaks = nil
			}
			if kind == CodeBlock || kind == HTMLBlock {
				n.Spans = nil
				n.HardBreaks = nil
			}
			if kind != CodeBlock {
				n.Info = ""
			}
			if kind == Rule {
				n.Text = ""
				n.Inlines = nil
				n.Spans = nil
				n.HardBreaks = nil
				if s.Anchor.Node == n.ID {
					s.Anchor.Offset = 0
				}
				if s.Caret.Node == n.ID {
					s.Caret.Offset = 0
				}
			}
		}
		return nil
	})
}

func (e *Editor) Wrap(kind Kind) error {
	if kind != Quote && kind != BulletList && kind != OrderedList {
		return errors.New("document: invalid wrapper")
	}
	return e.change(false, func(d *Document, s *Selection) error { return e.wrap(d, s, kind) })
}

// wrap mutates a detached document so compound list commands publish once.
func (e *Editor) wrap(d *Document, s *Selection, kind Kind) error {
	p := d.Project()
	leaves := selectedLeaves(p, *s)
	for _, l := range leaves {
		if l.Node.Kind == TableCell || kind.IsList() && l.Node.Kind == CodeBlock {
			return ErrUnavailable
		}
	}
	if kind.IsList() {
		if r, ok := selectedList(p, *s); ok {
			return e.convertList(d, r, kind)
		}
		if containsList(leaves) {
			return ErrUnavailable
		}
	}
	left, right := leaves[0], leaves[len(leaves)-1]
	depth := 0
	for depth < min(len(left.Path), len(right.Path))-1 && left.Path[depth] == right.Path[depth] {
		depth++
	}
	path := left.Path[:depth]
	ns := childrenAt(d, path)
	start, end := left.Path[depth], right.Path[depth]
	if len(path) > 0 {
		parent := nodeAt(d, path)
		if parent.Kind == Quote && kind == Quote {
			return e.unwrap(d, path, start, end, cloneNodes((*ns)[start:end+1]))
		}
	}
	selected := cloneNodes((*ns)[start : end+1])
	wrapper := Node{ID: e.id(), Kind: kind, Start: 1, Tight: true}
	if kind == Quote {
		wrapper.Children = selected
	} else {
		for _, n := range selected {
			wrapper.Children = append(wrapper.Children, Node{ID: e.id(), Kind: ListItem, Children: []Node{n}})
		}
	}
	*ns = slices.Replace(*ns, start, end+1, wrapper)
	return nil
}

func (e *Editor) unwrap(d *Document, path []int, start, end int, lifted []Node) error {
	container := *nodeAt(d, path)
	var replacement []Node
	if start > 0 {
		before := container
		before.Children = cloneNodes(container.Children[:start])
		replacement = append(replacement, before)
	}
	replacement = append(replacement, lifted...)
	if end+1 < len(container.Children) {
		after := container
		after.ID = e.id()
		if container.Kind == OrderedList {
			after.Start = max(0, container.Start) + end + 1
		}
		after.Children = cloneNodes(container.Children[end+1:])
		replacement = append(replacement, after)
	}
	parent := childrenAt(d, path[:len(path)-1])
	i := path[len(path)-1]
	*parent = slices.Replace(*parent, i, i+1, replacement...)
	return nil
}

// InsertRule preserves surrounding text and continues in a following paragraph.
func (e *Editor) InsertRule() error {
	if !e.State().CanInsertRule {
		return ErrUnavailable
	}
	return e.change(false, func(d *Document, s *Selection) error {
		if !s.Empty() {
			if err := e.replace(d, s, ""); err != nil {
				return err
			}
		}
		leaf := e.blockInsertionLeaf(d, s)
		left, right := splitNode(leaf.Node, s.Caret.Offset, e.id())
		if right.Kind == Rule || literalBlock(right.Kind) {
			right.Kind = Paragraph
			right.Info = ""
			right.Spans = nil
			right.HardBreaks = nil
		}
		rule := Node{ID: e.id(), Kind: Rule}
		var replacement []Node
		if left.Text != "" || left.Kind == Rule {
			replacement = append(replacement, left)
		}
		replacement = append(replacement, rule, right)
		ns := childrenAt(d, leaf.Path[:len(leaf.Path)-1])
		at := leaf.Path[len(leaf.Path)-1]
		*ns = slices.Replace(*ns, at, at+1, replacement...)
		pos := Position{right.ID, 0}
		*s = Selection{pos, pos}
		return nil
	})
}

func (e *Editor) Indent(in bool) error {
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		r, ok := selectedList(p, *s)
		if !ok {
			return ErrUnavailable
		}
		if !in {
			if e.liftContinuation(d, *s, r) {
				return nil
			}
			return e.liftRange(d, r)
		}
		if r.first == 0 {
			if canIndentAcrossLists(d, r) {
				e.indentAcrossLists(d, r)
				return nil
			}
			if !canNestEmptyFirst(d, p, *s, r) {
				return ErrUnavailable
			}
			e.nestEmptyFirst(d, s, r)
			return nil
		}
		e.indentRange(d, r)
		return nil
	})
}

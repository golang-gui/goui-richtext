// Package document owns rich-text structure and editing without GUI objects.
// Markdown is an interchange format, never the editing model or input language.
package document

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

type Kind uint8

const (
	Paragraph Kind = iota
	Heading
	CodeBlock
	Rule
	Quote
	BulletList
	OrderedList
	ListItem
	Table
	TableRow
	TableCell
	HTMLBlock
)

// Node containers own Children; text leaves own Text, Spans and HardBreaks.
// HardBreaks identifies newline byte offsets; other newlines are soft breaks.
// CodeBlock text is literal and does not use spans or break metadata.
type Node struct {
	ID     uint64
	Kind   Kind
	Level  int
	Start  int
	Info   string
	Tight  bool
	Marker byte
	// BlankBefore retains a source separator before a list item or item child. It is
	// source spacing, not an extra editable paragraph or a private file marker.
	BlankBefore bool
	Children    []Node
	Text        string
	Spans       []Span
	HardBreaks  []int
	Task        TaskState
	Header      bool
	// Alignment applies to paragraphs and headings; default follows the host.
	Alignment  Alignment
	Alignments []Alignment
	Inlines    []Inline
}

func (n Node) Container() bool { return n.Kind >= Quote && n.Kind <= TableRow }

type Document struct{ Children []Node }
type Position struct {
	Node   uint64
	Offset int
}
type Selection struct{ Anchor, Caret Position }

func (s Selection) Empty() bool { return s.Anchor == s.Caret }

func cloneNodes(src []Node) []Node {
	out := slices.Clone(src)
	for i := range out {
		out[i].Children = cloneNodes(out[i].Children)
		out[i].Spans = slices.Clone(out[i].Spans)
		out[i].HardBreaks = slices.Clone(out[i].HardBreaks)
		out[i].Alignments = slices.Clone(out[i].Alignments)
		out[i].Inlines = slices.Clone(out[i].Inlines)
	}
	return out
}
func (d Document) Clone() Document { return Document{Children: cloneNodes(d.Children)} }

// New assigns missing identities, validates structure and copies all inputs.
func New(nodes ...Node) (Document, error) {
	d, _, err := newDocument(nodes, 0)
	return d, err
}

func newDocument(nodes []Node, seq uint64) (Document, uint64, error) {
	d := Document{Children: cloneNodes(nodes)}
	if len(d.Children) == 0 {
		d.Children = []Node{{Kind: Paragraph}}
	}
	// An item can begin with a nested list in Markdown/HTML. Keep an editable
	// empty parent line so its marker, caret and children remain distinct.
	var visit func([]Node)
	visit = func(ns []Node) {
		for i := range ns {
			if ns[i].Kind == ListItem && len(ns[i].Children) > 0 && ns[i].Children[0].Kind.IsList() {
				ns[i].Children = slices.Insert(ns[i].Children, 0, Node{Kind: Paragraph})
			}
			seq = max(seq, ns[i].ID)
			visit(ns[i].Children)
		}
	}
	visit(d.Children)
	visit = func(ns []Node) {
		for i := range ns {
			if ns[i].ID == 0 {
				seq++
				ns[i].ID = seq
			}
			visit(ns[i].Children)
		}
	}
	visit(d.Children)
	return d, seq, d.Validate()
}

func (d Document) Validate() error {
	seen := map[uint64]bool{}
	var check func([]Node, Kind) error
	check = func(ns []Node, parent Kind) error {
		for _, n := range ns {
			if n.ID == 0 || seen[n.ID] {
				return errors.New("document: missing or duplicate node identity")
			}
			seen[n.ID] = true
			if err := validateNode(n, parent); err != nil {
				return err
			}
			if n.Container() {
				if err := check(n.Children, n.Kind); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if len(d.Children) == 0 {
		return errors.New("document: empty root")
	}
	return check(d.Children, Paragraph)
}

// validateNode checks every invariant local to one node and its parent.
// Document.Validate additionally checks unique identities and descendants.
func validateNode(n Node, parent Kind) error {
	if n.ID == 0 {
		return errors.New("document: missing or duplicate node identity")
	}
	if n.Kind > HTMLBlock {
		return errors.New("document: unknown node kind")
	}
	if err := validateElement(n, parent); err != nil {
		return err
	}
	if parent == BulletList || parent == OrderedList {
		if n.Kind != ListItem {
			return errors.New("document: lists contain list items")
		}
	} else if n.Kind == ListItem {
		return errors.New("document: list item outside a list")
	}
	if !utf8.ValidString(n.Text) || strings.ContainsRune(n.Text, '\r') || !utf8.ValidString(n.Info) || strings.ContainsAny(n.Info, "\r\n") {
		return errors.New("document: invalid UTF-8 or line endings")
	}
	if n.Container() {
		if len(n.Children) == 0 || n.Text != "" || len(n.Spans) > 0 || len(n.HardBreaks) > 0 || len(n.Inlines) > 0 {
			return errors.New("document: invalid container content")
		}
		return nil
	}
	if len(n.Children) > 0 {
		return errors.New("document: text leaves cannot contain blocks")
	}
	if n.Kind == Heading && (n.Level < 1 || n.Level > 6) {
		return errors.New("document: invalid heading")
	}
	if n.Kind == Rule && (n.Text != "" || len(n.Spans) > 0 || len(n.HardBreaks) > 0) {
		return errors.New("document: rule has no text")
	}
	if (n.Kind == CodeBlock || n.Kind == HTMLBlock) && (len(n.Spans) > 0 || len(n.HardBreaks) > 0 || len(n.Inlines) > 0) {
		return errors.New("document: code blocks contain literal text")
	}
	for _, s := range n.Spans {
		if s.Start < 0 || s.End > len(n.Text) || s.Start >= s.End || !boundary(n.Text, s.Start) || !boundary(n.Text, s.End) || !s.hasAnyAttrs() {
			return errors.New("document: invalid format range")
		}
		if s.Code && strings.ContainsAny(n.Text[s.Start:s.End], "\n\ufffc") {
			return errors.New("document: inline code crosses a break or object")
		}
		if (s.RawHTMLOpen == "") != (s.RawHTMLClose == "") || s.RawHTMLDepth < 0 ||
			(s.RawHTMLOpen == "" && s.RawHTMLDepth != 0) ||
			!utf8.ValidString(s.RawHTMLOpen) || !utf8.ValidString(s.RawHTMLClose) {
			return errors.New("document: invalid retained HTML range")
		}
		if s.RawHTMLOpen != "" && (s.Foreground.Set || s.Background.Set || s.Bold || s.Italic || s.Strike || s.Underline || s.Code || s.HasLink()) {
			return errors.New("document: retained HTML range carries visual marks")
		}
	}
	if !validColors(n.Spans) {
		return errors.New("document: conflicting or invalid color ranges")
	}
	last := -1
	for _, p := range n.HardBreaks {
		if p <= last || p < 0 || p >= len(n.Text) || n.Text[p] != '\n' {
			return errors.New("document: invalid hard break")
		}
		last = p
	}
	return nil
}

func boundary(text string, p int) bool {
	return p >= 0 && p <= len(text) && (p == len(text) || utf8.RuneStart(text[p]))
}

// Leaf carries the path to its text node; paths are valid only for this revision.
type Leaf struct {
	Node       Node
	Path       []int
	Ancestors  []Node
	Start, End int
}
type Projection struct {
	Text   string
	Leaves []Leaf
	byID   map[uint64]int
}

// Project creates display coordinates. Separators are derived from structure;
// they are never parsed back to discover structure, including for empty leaves.
func (d Document) Project() Projection {
	count, size := 0, 0
	var countLeaves func([]Node)
	countLeaves = func(ns []Node) {
		for i := range ns {
			if ns[i].Container() {
				countLeaves(ns[i].Children)
			} else {
				count++
				size += len(ns[i].Text)
			}
		}
	}
	countLeaves(d.Children)
	p := Projection{Leaves: make([]Leaf, 0, count), byID: make(map[uint64]int, count)}
	var out strings.Builder
	out.Grow(size + max(0, count-1))
	var walk func([]Node, []int, []Node)
	walk = func(ns []Node, path []int, parents []Node) {
		for i, n := range ns {
			at := append(slices.Clone(path), i)
			if n.Container() {
				walk(n.Children, at, append(slices.Clone(parents), n))
				continue
			}
			if len(p.Leaves) > 0 {
				out.WriteByte('\n')
			}
			start := out.Len()
			out.WriteString(n.Text)
			p.byID[n.ID] = len(p.Leaves)
			p.Leaves = append(p.Leaves, Leaf{Node: n, Path: at, Ancestors: parents, Start: start, End: out.Len()})
		}
	}
	walk(d.Children, nil, nil)
	p.Text = out.String()
	return p
}
func (p Projection) Offset(pos Position) (int, error) {
	if i := findLeaf(p, pos.Node); i >= 0 {
		l := p.Leaves[i]
		if boundary(l.Node.Text, pos.Offset) {
			return l.Start + pos.Offset, nil
		}
	}
	return 0, fmt.Errorf("document: invalid position %+v", pos)
}
func (p Projection) Position(off int) Position {
	if len(p.Leaves) == 0 {
		return Position{}
	}
	off = max(0, min(off, len(p.Text)))
	i := sort.Search(len(p.Leaves), func(i int) bool { return p.Leaves[i].End >= off })
	l := p.Leaves[min(i, len(p.Leaves)-1)]
	n := min(max(0, off-l.Start), len(l.Node.Text))
	for n > 0 && !boundary(l.Node.Text, n) {
		n--
	}
	return Position{l.Node.ID, n}
}
func nodeAt(d *Document, path []int) *Node {
	ns := d.Children
	var n *Node
	for _, i := range path {
		n = &ns[i]
		ns = n.Children
	}
	return n
}
func childrenAt(d *Document, path []int) *[]Node {
	if len(path) == 0 {
		return &d.Children
	}
	return &nodeAt(d, path).Children
}
func findLeaf(p Projection, id uint64) int {
	if i, ok := p.byID[id]; ok && i < len(p.Leaves) && p.Leaves[i].Node.ID == id {
		return i
	}
	for i, l := range p.Leaves {
		if l.Node.ID == id {
			return i
		}
	}
	return -1
}

func (k Kind) IsList() bool { return k == BulletList || k == OrderedList }

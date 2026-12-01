package document

import (
	"strings"
	"unicode/utf8"
)

// MarkState describes selected content, independently of command availability.
type MarkState uint8

const (
	MarkOff MarkState = iota
	MarkOn
	MarkMixed
)

// State is a detached summary of formatting and commands. Block/Level describe
// the first selected block; BlockMixed says whether the range differs from it.
// Inline states ignore code blocks, rules and structural separators.
// CodeLanguage is the first fence identifier, with CodeLanguageMixed indicating
// differing identifiers and CanSetCodeLanguage requiring only code blocks.
type State struct {
	Bold, Italic, Strike, Code       MarkState
	Underline                        MarkState
	Quote, BulletList, OrderedList   MarkState
	Block                            Kind
	Level                            int
	BlockMixed                       bool
	Alignment                        Alignment
	Foreground, Background           TextColor
	ForegroundMixed, BackgroundMixed bool
	AlignmentMixed, CanAlign         bool
	AlignmentDefaultOrLeft           bool // all selected paragraphs/headings are default or explicitly left
	CodeLanguage                     string
	CodeLanguageMixed                bool
	CanSetCodeLanguage               bool
	Link, LinkTitle                  string
	CanFormat, CanList               bool
	CanInsertTable, CanInsertQuote   bool
	CanInsertList                    bool
	CanInsertRule, CanSetTextBlock   bool
	CanSetCodeBlock, CanInsertInline bool
	CanLink                          bool
	CanIndent, CanOutdent            bool
	CanUndo, CanRedo                 bool
	Task                             MarkState // completion of selected tasks
	TaskList                         MarkState // task structure, independent of completion
	InTable, CanTask                 bool
	CanSetTaskList                   bool

	CanInsertTableRowBefore, CanInsertTableRowAfter               bool
	CanDeleteTableRow, CanInsertTableColumn, CanDeleteTableColumn bool
	CanAlignTableColumn                                           bool
	TableColumnAlignment                                          Alignment
}

// selectedLeaves uses half-open block selection: an endpoint at the beginning
// of a following block does not include that block. Positions are validated by
// SetSelection; the order of anchor and caret is immaterial here.
func selectedLeaves(p Projection, s Selection) []Leaf {
	_, _, a, b := ordered(p, s)
	first, last := findLeaf(p, a.Node), findLeaf(p, b.Node)
	if first < last && b.Offset == 0 {
		last--
	}
	return p.Leaves[first : last+1]
}

func markState(any, all bool) MarkState {
	if all {
		return MarkOn
	}
	if any {
		return MarkMixed
	}
	return MarkOff
}

// attributeCoverage skips newlines only for inline code, which is represented
// as separate runs on either side of a break. Structural separators are never
// passed here. Coverage and toggle use the same eligible byte ranges.
func attributeCoverage(n Node, start, end int, attr Attr) (any, all, seen bool) {
	all = true
	for start < end {
		next := end
		if attr == AttrCode {
			if i := strings.IndexAny(n.Text[start:end], "\n\ufffc"); i >= 0 {
				next = start + i
			}
		}
		if start < next {
			seen = true
			all = all && HasAttr(n.Spans, start, next, attr)
			for _, s := range n.Spans {
				any = any || s.Attr(attr) && s.Start < next && s.End > start
			}
		}
		if next == end {
			break
		}
		_, size := utf8.DecodeRuneInString(n.Text[next:end])
		start = next + size
	}
	return any, seen && all, seen
}

// State queries the current document, selection, pending marks and history. It
// neither changes pending marks nor creates an undo entry.
func (e *Editor) State() State {
	p := e.projection
	leaves := selectedLeaves(p, e.sel)
	first := leaves[0].Node
	out := State{Block: first.Kind, Level: first.Level, CanUndo: e.CanUndo(), CanRedo: e.CanRedo()}
	out.Alignment, out.CanAlign = first.Alignment, true
	out.AlignmentDefaultOrLeft = true
	out.CodeLanguage = CodeLanguage(first.Info)
	out.CanSetCodeLanguage = true
	out.CanSetTextBlock, out.CanSetCodeBlock, out.CanInsertInline = true, true, true
	quotes, bullets, numbers := 0, 0, 0
	tasks, checked := 0, 0
	out.CanTask = true
	hasCode := false
	for _, l := range leaves {
		out.CanSetTextBlock = out.CanSetTextBlock && l.Node.Kind != TableCell
		out.CanSetCodeBlock = out.CanSetCodeBlock && l.Node.Kind != TableCell && len(l.Node.Inlines) == 0
		out.CanInsertInline = out.CanInsertInline && editableInline(l.Node.Kind)
		hasCode = hasCode || l.Node.Kind == CodeBlock
		out.AlignmentMixed = out.AlignmentMixed || l.Node.Alignment != out.Alignment
		alignable := l.Node.Kind == Paragraph || l.Node.Kind == Heading
		out.AlignmentDefaultOrLeft = out.AlignmentDefaultOrLeft && alignable && (l.Node.Alignment == AlignDefault || l.Node.Alignment == AlignLeft)
		out.CanAlign = out.CanAlign && alignable
		out.CanSetCodeLanguage = out.CanSetCodeLanguage && l.Node.Kind == CodeBlock
		out.CodeLanguageMixed = out.CodeLanguageMixed || CodeLanguage(l.Node.Info) != out.CodeLanguage
		out.BlockMixed = out.BlockMixed || l.Node.Kind != first.Kind || l.Node.Level != first.Level
		quote, list := false, Paragraph
		item := false
		task := NotTask
		for _, a := range l.Ancestors {
			quote = quote || a.Kind == Quote
			out.InTable = out.InTable || a.Kind == Table
			if a.Kind == ListItem {
				item = true
				task = a.Task
			}
			if a.Kind.IsList() {
				list = a.Kind
			}
		}
		if task != NotTask {
			tasks++
			if task == TaskChecked {
				checked++
			}
		}
		out.CanTask = out.CanTask && item
		if quote {
			quotes++
		}
		if list == BulletList {
			bullets++
		}
		if list == OrderedList {
			numbers++
		}
	}
	if path, row, col, ok := tableLocationInProjection(p, e.sel); ok {
		table := nodeAt(&e.doc, path)
		header := row == 0 && rowAllHeaders(table.Children[0])
		out.CanInsertTableRowBefore = !header
		out.CanInsertTableRowAfter = true
		out.CanDeleteTableRow = !header && len(table.Children) > 1
		out.CanInsertTableColumn = true
		out.CanDeleteTableColumn = len(table.Alignments) > 1
		out.CanAlignTableColumn = true
		out.TableColumnAlignment = table.Alignments[col]
	}
	out.TaskList = markState(tasks > 0, tasks == len(leaves))
	out.Task = markState(checked > 0, checked == len(leaves) && tasks > 0)
	out.Quote = markState(quotes > 0, quotes == len(leaves))
	out.BulletList = markState(bullets > 0, bullets == len(leaves))
	out.OrderedList = markState(numbers > 0, numbers == len(leaves))
	r, ok := selectedList(p, e.sel)
	_, out.CanInsertQuote = selectedQuoteRange(p, e.sel)
	_, out.CanInsertList = listInsertionTarget(p, e.sel)
	out.CanList = !out.InTable && !hasCode && (ok || !containsList(leaves) && out.CanInsertQuote)
	out.CanSetTaskList = !out.InTable && !hasCode && (out.CanList || out.CanTask)
	out.CanInsertTable = !out.InTable && !hasCode
	out.CanInsertRule = !out.InTable
	out.CanLink = out.CanInsertInline
	out.CanIndent, out.CanOutdent = ok && (r.first > 0 || canIndentAcrossLists(&e.doc, r) || canNestEmptyFirst(&e.doc, p, e.sel, r)), ok
	marks := e.Marks()
	out.Link, out.LinkTitle = marks.Link, marks.LinkTitle
	states := []*MarkState{&out.Bold, &out.Italic, &out.Strike, &out.Code, &out.Underline}
	a, b, _, _ := ordered(p, e.sel)
	for i, attr := range []Attr{AttrBold, AttrItalic, AttrStrike, AttrCode, AttrUnderline} {
		if e.sel.Empty() {
			out.CanFormat = editableInline(first.Kind)
			*states[i] = markState(out.CanFormat && e.pending.Attr(attr), out.CanFormat && e.pending.Attr(attr))
			continue
		}
		any, all, seen := false, true, false
		for _, l := range leaves {
			start, end := max(a, l.Start)-l.Start, min(b, l.End)-l.Start
			if start >= end || !editableInline(l.Node.Kind) {
				continue
			}
			covered, complete, eligible := attributeCoverage(l.Node, start, end, attr)
			if eligible {
				seen = true
				all = all && complete
				any = any || covered
			}
		}
		out.CanFormat = out.CanFormat || seen
		*states[i] = markState(any, seen && all)
	}
	out.Foreground, out.ForegroundMixed = e.selectionColor(false)
	out.Background, out.BackgroundMixed = e.selectionColor(true)
	return out
}

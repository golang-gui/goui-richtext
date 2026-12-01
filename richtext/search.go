package richtext

import (
	"errors"
	"sort"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/platform/graphics"
)

// SearchQuery describes a literal query over displayed text within each leaf.
// Inline objects and leaf boundaries stop matches; soft breaks act as spaces.
type SearchQuery struct {
	Text      string
	MatchCase bool
	// WholeWord requires non-word characters (or leaf edges) around a match.
	// Letters, numbers, combining marks and underscore belong to words.
	WholeWord bool
}

// SearchState reports discovered matches. Current is one-based, or zero when
// the selection is not a match. Navigation waits for Searching to become false.
type SearchState struct {
	Query          SearchQuery
	Count, Current int
	Searching      bool
}

type editorSearch struct {
	query                                     SearchQuery
	model                                     *document.Editor
	revision                                  uint64
	pattern                                   []rune
	prefix, starts                            []int
	leaf, offset, hard, inline, matched, head int
	matches                                   []textedit.Range
	done, autoSelect, reveal                  bool
	origin                                    int
	revealRange                               textedit.Range
}

// Simple folding preserves one rune per character, including the Kelvin sign,
// long s and both lowercase sigmas, without changing original byte positions.
func searchFold(r rune) rune {
	result := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		if next < result {
			result = next
		}
	}
	return result
}
func newEditorSearch(q SearchQuery, model *document.Editor, origin int, auto bool) *editorSearch {
	s := &editorSearch{query: q, model: model, revision: model.Revision(), origin: origin, autoSelect: auto}
	s.pattern = []rune(q.Text)
	if !q.MatchCase {
		for i, r := range s.pattern {
			s.pattern[i] = searchFold(r)
		}
	}
	s.prefix = make([]int, len(s.pattern))
	s.starts = make([]int, len(s.pattern))
	for i, k := 1, 0; i < len(s.pattern); i++ {
		for k > 0 && s.pattern[i] != s.pattern[k] {
			k = s.prefix[k-1]
		}
		if s.pattern[i] == s.pattern[k] {
			k++
		}
		s.prefix[i] = k
	}
	return s
}

// SetSearchQuery starts or clears a query. Invalid UTF-8 leaves the old query
// intact; an empty query is valid and removes all search decorations.
func (d *Editor) SetSearchQuery(q SearchQuery) error {
	if !utf8.ValidString(q.Text) {
		return errors.New("richtext: invalid search UTF-8")
	}
	if d.Destroyed() {
		return errors.New("richtext: destroyed")
	}
	if q.Text == "" {
		q = SearchQuery{}
	}
	if d.SearchState().Query == q {
		return nil
	}
	d.stopSearchWork(false)
	if q.Text == "" {
		d.search = nil
		d.RequestPaint()
		d.notifySearchChanged()
		return nil
	}
	d.search = newEditorSearch(q, d.model, d.selection.Range().Start, true)
	d.advanceSearch()
	return nil
}

// SearchState returns a value snapshot without advancing the search.
func (d *Editor) SearchState() SearchState {
	s := d.search
	if s == nil {
		return SearchState{}
	}
	state := SearchState{Query: s.query, Count: len(s.matches), Searching: !s.done}
	r := d.selection.Range()
	i := sort.Search(len(s.matches), func(i int) bool { return s.matches[i].Start >= r.Start })
	if i < len(s.matches) && s.matches[i] == r {
		state.Current = i + 1
	}
	return state
}

// ConnectSearchChanged observes query, progress and active-result changes.
func (d *Editor) ConnectSearchChanged(fn func()) signal.Handle {
	return d.searchSignal.Connect(func() {
		if !d.Destroyed() {
			fn()
		}
	})
}
func (d *Editor) notifySearchChanged() {
	if d.Destroyed() {
		return
	}
	next := d.SearchState()
	if next == d.lastSearch {
		return
	}
	if d.search != nil && d.selection.Range() != d.search.revealRange {
		d.search.reveal = false
	}
	d.lastSearch = next
	d.searchSignal.Emit()
}

// FindNext selects the next complete result, wrapping at the end. It reports
// false for an empty/in-progress query or when no result can be selected.
func (d *Editor) FindNext() bool { return d.findSearch(false) }

// FindPrevious selects the previous complete result, wrapping at the start.
func (d *Editor) FindPrevious() bool { return d.findSearch(true) }

// ReplaceCurrent only replaces a complete, current match. Search is literal;
// replacement text never interprets Markdown, regex groups or HTML markup.
func (d *Editor) ReplaceCurrent(text string) (bool, error) {
	s := d.search
	if s == nil || !s.done || s.model != d.model || s.revision != d.model.Revision() {
		return false, nil
	}
	r := d.selection.Range()
	i := sort.Search(len(s.matches), func(i int) bool { return s.matches[i].Start >= r.Start })
	if i == len(s.matches) || s.matches[i] != r {
		return false, nil
	}
	applied, err := d.replaceSearchRanges(s, []textedit.Range{r}, text)
	if applied && err == nil {
		if next := d.search; next != nil && next.query == s.query && next.model == d.model && next.revision == d.model.Revision() {
			next.origin = d.selection.Range().End
			next.autoSelect = true
			d.advanceSearch()
		}
	}
	return applied, err
}

// ReplaceAll uses the complete current match snapshot and publishes one edit.
// A new search/selection after an IME reset invalidates that snapshot.
func (d *Editor) ReplaceAll(text string) (int, error) {
	s := d.search
	if s == nil || !s.done || s.model != d.model || s.revision != d.model.Revision() || len(s.matches) == 0 {
		return 0, nil
	}
	n := len(s.matches)
	applied, err := d.replaceSearchRanges(s, s.matches, text)
	if err != nil {
		return 0, err
	}
	if !applied {
		return 0, nil
	}
	return n, nil
}

func (d *Editor) replaceSearchRanges(s *editorSearch, ranges []textedit.Range, text string) (bool, error) {
	selections := make([]document.Selection, len(ranges))
	for i, r := range ranges {
		selections[i] = document.Selection{Anchor: d.projection.Position(r.Start), Caret: d.projection.Position(r.End)}
	}
	state := d.operationState()
	applied := false
	err := d.edit(func() error {
		if d.search != s || !state.valid(d) || s.revision != d.model.Revision() {
			return nil
		}
		err := d.model.ReplaceTextRanges(selections, text)
		applied = err == nil
		return err
	})
	return applied, err
}

func (d *Editor) findSearch(back bool) bool {
	s := d.search
	if d.Destroyed() || d.suspended || !gui.IsEnabled(d) || s == nil || !s.done || len(s.matches) == 0 {
		return false
	}
	r := d.selection.Range()
	i := sort.Search(len(s.matches), func(i int) bool {
		if back {
			return s.matches[i].Start >= r.Start
		}
		return s.matches[i].Start >= r.End
	})
	if back {
		i--
		if i < 0 {
			i = len(s.matches) - 1
		}
	} else if i == len(s.matches) {
		i = 0
	}
	return d.selectSearch(s, i)
}
func (d *Editor) selectSearch(s *editorSearch, index int) bool {
	if d.search != s || s.model != d.model || s.revision != d.model.Revision() || index < 0 || index >= len(s.matches) {
		return false
	}
	d.cancelPreedit(true)
	if d.search != s || d.Destroyed() || s.model != d.model || s.revision != d.model.Revision() {
		return false
	}
	r := s.matches[index]
	s.reveal = true
	s.revealRange = r
	d.setSelection(textedit.Selection{Anchor: r.Start, Caret: r.End}, false, true)
	if d.Destroyed() || d.search != s || s.model != d.model || s.revision != d.model.Revision() {
		return false
	}
	d.notifySearchChanged()
	return true
}
func (d *Editor) resetSearch() {
	s := d.search
	if s != nil && (s.model != d.model || s.revision != d.model.Revision()) {
		d.stopSearchWork(false)
		d.search = newEditorSearch(s.query, d.model, d.selection.Range().Start, false)
		d.scheduleSearchWork()
	}
}
func (d *Editor) advanceSearch() {
	s := d.search
	if s == nil || s.done || d.Destroyed() || d.suspended {
		return
	}
	if s.model != d.model || s.revision != d.model.Revision() {
		return
	}
	deadline := time.Now().Add(3 * time.Millisecond)
	for work := 0; work < 32768 && (work%256 != 0 || time.Now().Before(deadline)); work++ {
		if s.leaf == len(d.projection.Leaves) {
			s.done = true
			break
		}
		leaf := d.projection.Leaves[s.leaf]
		node := leaf.Node
		if s.offset == len(node.Text) {
			s.leaf++
			s.offset, s.hard, s.inline, s.matched, s.head = 0, 0, 0, 0, 0
			continue
		}
		start := s.offset
		r, n := utf8.DecodeRuneInString(node.Text[start:])
		s.offset += n
		if r == '\ufffc' {
			for s.inline < len(node.Inlines) && node.Inlines[s.inline].Offset < start {
				s.inline++
			}
			if s.inline < len(node.Inlines) && node.Inlines[s.inline].Offset == start {
				s.matched = 0
				continue
			}
		}
		if r == '\n' && node.Kind != document.CodeBlock && node.Kind != document.HTMLBlock {
			for s.hard < len(node.HardBreaks) && node.HardBreaks[s.hard] < start {
				s.hard++
			}
			if s.hard == len(node.HardBreaks) || node.HardBreaks[s.hard] != start {
				r = ' '
			}
		}
		if !s.query.MatchCase {
			r = searchFold(r)
		}
		s.starts[s.head] = leaf.Start + start
		s.head = (s.head + 1) % len(s.pattern)
		for s.matched > 0 && r != s.pattern[s.matched] {
			s.matched = s.prefix[s.matched-1]
		}
		if r == s.pattern[s.matched] {
			s.matched++
		}
		if s.matched == len(s.pattern) {
			match := textedit.Range{Start: s.starts[s.head], End: leaf.Start + s.offset}
			if !s.query.WholeWord || wholeWordRange(node.Text, match.Start-leaf.Start, s.offset) {
				s.matches = append(s.matches, match)
				s.matched = 0
			} else {
				// A rejected candidate must not swallow a later overlapping valid match.
				s.matched = s.prefix[s.matched-1]
			}
		}
	}
	if s.done && s.autoSelect && len(s.matches) > 0 {
		s.autoSelect = false
		i := sort.Search(len(s.matches), func(i int) bool { return s.matches[i].Start >= s.origin })
		if i == len(s.matches) {
			i = 0
		}
		d.selectSearch(s, i)
		if d.search != s || d.Destroyed() {
			return
		}
	}
	d.RequestPaint()
	if !s.done {
		d.scheduleSearchWork()
	}
	d.notifySearchChanged()
}
func (d *Editor) scheduleSearchWork() {
	if d.search == nil || d.search.done || gui.App == nil || d.Root() == nil || d.Destroyed() || d.suspended {
		return
	}
	if d.searchTimer == nil {
		d.searchTimer = gui.App.NewTimer()
		d.searchTick = d.searchTimer.ConnectTimeout(d.advanceSearch)
	}
	if !d.searchTimer.Active() {
		if err := d.searchTimer.StartOnce(time.Millisecond); err != nil {
			d.report(err)
		}
	}
}
func (d *Editor) stopSearchWork(release bool) {
	if d.searchTimer != nil {
		d.searchTimer.Stop()
	}
	if release {
		if d.searchTick != nil {
			d.searchTick.Disconnect()
			d.searchTick = nil
		}
		d.searchTimer = nil
	}
}

func (d *Editor) paintSearch(p gui.Painter, outline bool) {
	s := d.search
	if s == nil || d.preedit != nil {
		return
	}
	part := "search"
	if outline {
		part = "search-current"
	}
	appearance := d.resolvedStyle(part)
	fill, _ := appearance.BackgroundColor()
	border, _ := appearance.BorderColor()
	width, _ := appearance.BorderWidth()
	if !outline && fill == nil || outline && (border == nil || width <= 0) {
		return
	}
	first, last := d.paintRange()
	selected := d.selection.Range()
	for i := first; i < last; i++ {
		b := d.displayBlocks[i]
		if !d.measuredBlock(i) {
			continue
		}
		start := sort.Search(len(s.matches), func(j int) bool { return s.matches[j].End > b.Start })
		for j := start; j < len(s.matches) && s.matches[j].Start < b.End; j++ {
			match := s.matches[j]
			if outline && match != selected {
				continue
			}
			c := &d.caches[i]
			for _, span := range textSelectionRanges(c, textedit.Range{Start: max(match.Start, b.Start) - b.Start, End: min(match.End, b.End) - b.Start}) {
				for _, rect := range c.geom.Selection(span) {
					rect = rect.Translate(d.origins[i])
					if outline {
						p.DrawRect(rect, width, graphics.ColorOf(border))
					} else {
						p.FillRect(rect, graphics.ColorOf(fill))
					}
				}
			}
		}
	}
}

// This is a Unicode character boundary policy, not language-specific segmentation.
func wholeWordRange(text string, start, end int) bool {
	word := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) }
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(text[:start])
		if word(r) {
			return false
		}
	}
	if end < len(text) {
		r, _ := utf8.DecodeRuneInString(text[end:])
		if word(r) {
			return false
		}
	}
	return true
}

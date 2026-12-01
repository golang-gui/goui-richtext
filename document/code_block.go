package document

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CodeLanguage returns the first word of a code fence's info string. An empty
// identifier means plain text; unknown identifiers are preserved by the model.
func CodeLanguage(info string) string {
	fields := strings.Fields(info)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// SetCodeLanguage changes the selected code blocks' existing info strings as
// one undoable command. Text, selection and additional fence information stay
// unchanged. An empty identifier requests plain text; with additional info it
// is written as "text" so that metadata cannot become a language identifier.
func (e *Editor) SetCodeLanguage(id string) error {
	if !utf8.ValidString(id) || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("document: invalid code language identifier")
	}
	return e.change(false, func(d *Document, s *Selection) error {
		for _, leaf := range selectedLeaves(d.Project(), *s) {
			if leaf.Node.Kind != CodeBlock {
				return ErrUnavailable
			}
			n := nodeAt(d, leaf.Path)
			setCodeLanguage(n, id)
		}
		return nil
	})
}

// SetCodeBlockLanguage changes one existing code block without moving the
// selection. This lets a block's own controls target it even when the caret is
// elsewhere. The mutation shares the same history and metadata rules.
func (e *Editor) SetCodeBlockLanguage(node uint64, id string) error {
	if !utf8.ValidString(id) || strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("document: invalid code language identifier")
	}
	return e.change(false, func(d *Document, _ *Selection) error {
		for _, leaf := range d.Project().Leaves {
			if leaf.Node.ID == node && leaf.Node.Kind == CodeBlock {
				setCodeLanguage(nodeAt(d, leaf.Path), id)
				return nil
			}
		}
		return ErrUnavailable
	})
}

func setCodeLanguage(n *Node, id string) {
	info := strings.TrimLeftFunc(n.Info, unicode.IsSpace)
	tail := info[len(CodeLanguage(info)):]
	if id == "" && tail != "" {
		id = "text"
	}
	n.Info = id + tail
}

// IndentCode inserts a tab at each selected code line, or removes one leading
// tab/up to four spaces. The half-open selection and its direction survive;
// the entire operation is one undo step. Other block kinds are unavailable.
func (e *Editor) IndentCode(in bool) error {
	return e.change(false, func(d *Document, s *Selection) error {
		p := d.Project()
		_, _, first, last := ordered(p, *s)
		for _, leaf := range selectedLeaves(p, *s) {
			if leaf.Node.Kind != CodeBlock {
				return ErrUnavailable
			}
			n := nodeAt(d, leaf.Path)
			start, end := 0, len(n.Text)
			if n.ID == first.Node {
				start = first.Offset
			}
			if n.ID == last.Node {
				end = last.Offset
			}
			line := strings.LastIndex(n.Text[:start], "\n") + 1
			var starts []int
			for {
				starts = append(starts, line)
				next := strings.IndexByte(n.Text[line:], '\n')
				if next < 0 || line+next+1 >= end {
					break
				}
				line += next + 1
			}
			for i := len(starts) - 1; i >= 0; i-- {
				at, remove, insert := starts[i], 0, "\t"
				if !in {
					insert = ""
					if at < len(n.Text) && n.Text[at] == '\t' {
						remove = 1
					} else {
						for remove < 4 && at+remove < len(n.Text) && n.Text[at+remove] == ' ' {
							remove++
						}
					}
				}
				n.Text = n.Text[:at] + insert + n.Text[at+remove:]
				for _, pos := range []*Position{&s.Anchor, &s.Caret} {
					if pos.Node == n.ID && pos.Offset >= at {
						pos.Offset = max(at, pos.Offset-remove) + len(insert)
					}
				}
			}
		}
		return nil
	})
}

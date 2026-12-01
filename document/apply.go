package document

import "github.com/golang-gui/goui/gui/textedit"

// ApplyChange projects one textedit.Change onto a text/span pair. Edits apply
// in order; each range refers to the text after the previous edits. Reset
// marks a model reload: the caller owns reloading text, so Reset is ignored
// here. Spans are normalized against the final text. The input text must be
// the document as of just before the change.
func ApplyChange(text string, spans []Span, change textedit.Change) (string, []Span) {
	if change.Reset {
		return text, spans
	}
	for _, e := range change.Edits {
		start, end := e.Range.Start, e.Range.End
		if end < start {
			start, end = end, start
		}
		if start > len(text) {
			start = len(text)
		}
		if end > len(text) {
			end = len(text)
		}
		if start == end && e.Text == "" {
			continue
		}
		newLen := len(text) - (end - start) + len(e.Text)
		spans = ShiftSpans(spans, start, end, len(e.Text), newLen)
		text = text[:start] + e.Text + text[end:]
	}
	return text, NormalizeSpans(text, spans)
}

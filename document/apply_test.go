package document

import (
	"reflect"
	"testing"

	"github.com/golang-gui/goui/gui/textedit"
)

func edit(start, end int, text string) textedit.Edit {
	return textedit.Edit{Range: textedit.Range{Start: start, End: end}, Text: text}
}

func TestApplyChangeTypingInsideBoldRun(t *testing.T) {
	spans := []Span{{Start: 1, End: 3, Bold: true}} // "bc" in "abcd"
	change := textedit.Change{Edits: []textedit.Edit{edit(2, 2, "X")}}

	gotText, gotSpans := ApplyChange("abcd", spans, change)
	if gotText != "abXcd" {
		t.Fatalf("text = %q, want %q", gotText, "abXcd")
	}
	want := []Span{{Start: 1, End: 4, Bold: true}} // run extends over the new byte
	if !reflect.DeepEqual(gotSpans, want) {
		t.Fatalf("spans = %+v, want %+v", gotSpans, want)
	}
}

func TestApplyChangeInsertionBoundaries(t *testing.T) {
	spans := []Span{{Start: 1, End: 3, Bold: true}} // "bc" in "abcd"
	cases := []struct {
		name     string
		at       int
		wantText string
		wantSpan Span
	}{
		// Insert at the run start: the new byte stays plain, run shifts right.
		{"at run start shifts", 1, "aXbcd", Span{Start: 2, End: 4, Bold: true}},
		// Insert at the run end: the new byte joins the run.
		{"at run end extends", 3, "abcXd", Span{Start: 1, End: 4, Bold: true}},
		// Insert before the run: run shifts right.
		{"before run shifts", 0, "Xabcd", Span{Start: 2, End: 4, Bold: true}},
	}
	for _, tc := range cases {
		gotText, gotSpans := ApplyChange("abcd", spans, textedit.Change{
			Edits: []textedit.Edit{edit(tc.at, tc.at, "X")},
		})
		if gotText != tc.wantText {
			t.Errorf("%s: text = %q, want %q", tc.name, gotText, tc.wantText)
		}
		want := []Span{tc.wantSpan}
		if !reflect.DeepEqual(gotSpans, want) {
			t.Errorf("%s: spans = %+v, want %+v", tc.name, gotSpans, want)
		}
	}
}

func TestApplyChangeDeletion(t *testing.T) {
	// Delete "b": the run shrinks to "c".
	gotText, gotSpans := ApplyChange("abcd",
		[]Span{{Start: 1, End: 3, Bold: true}},
		textedit.Change{Edits: []textedit.Edit{edit(1, 2, "")}})
	if gotText != "acd" {
		t.Fatalf("text = %q, want %q", gotText, "acd")
	}
	want := []Span{{Start: 1, End: 2, Bold: true}}
	if !reflect.DeepEqual(gotSpans, want) {
		t.Fatalf("spans = %+v, want %+v", gotSpans, want)
	}

	// Delete the whole run: attribute-less spans are dropped.
	gotText, gotSpans = ApplyChange("abcd",
		[]Span{{Start: 1, End: 3, Bold: true}},
		textedit.Change{Edits: []textedit.Edit{edit(0, 4, "")}})
	if gotText != "" || gotSpans != nil {
		t.Fatalf("got (%q, %+v), want empty text and nil spans", gotText, gotSpans)
	}
}

func TestApplyChangeReplace(t *testing.T) {
	gotText, gotSpans := ApplyChange("abcd",
		[]Span{{Start: 1, End: 3, Bold: true}},
		textedit.Change{Edits: []textedit.Edit{edit(0, 2, "Z")}})
	if gotText != "Zcd" {
		t.Fatalf("text = %q, want %q", gotText, "Zcd")
	}
	want := []Span{{Start: 0, End: 2, Bold: true}}
	if !reflect.DeepEqual(gotSpans, want) {
		t.Fatalf("spans = %+v, want %+v", gotSpans, want)
	}
}

func TestApplyChangeSequentialEdits(t *testing.T) {
	// Ranges refer to the text after the previous edit: "ab" -> "Xab" -> "XabY".
	gotText, gotSpans := ApplyChange("ab",
		[]Span{{Start: 0, End: 2, Bold: true}},
		textedit.Change{Edits: []textedit.Edit{edit(0, 0, "X"), edit(3, 3, "Y")}})
	if gotText != "XabY" {
		t.Fatalf("text = %q, want %q", gotText, "XabY")
	}
	want := []Span{{Start: 1, End: 4, Bold: true}} // the leading X stays plain
	if !reflect.DeepEqual(gotSpans, want) {
		t.Fatalf("spans = %+v, want %+v", gotSpans, want)
	}
}

func TestApplyChangeIgnoresReset(t *testing.T) {
	spans := []Span{{Start: 9, End: 99, Bold: true}} // deliberately unnormalized
	gotText, gotSpans := ApplyChange("abcd", spans, textedit.Change{Reset: true})
	if gotText != "abcd" || !reflect.DeepEqual(gotSpans, spans) {
		t.Fatalf("Reset must leave inputs untouched, got (%q, %+v)", gotText, gotSpans)
	}
}

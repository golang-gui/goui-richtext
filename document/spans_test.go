package document

import (
	"reflect"
	"testing"
)

func TestNormalizeSpansMergesAndClamps(t *testing.T) {
	text := "hello world"
	spans := []Span{
		{Start: 0, End: 5, Bold: true},
		{Start: 5, End: 8, Bold: true},   // adjacent, same attrs -> merge
		{Start: 3, End: 4, Italic: true}, // different attrs -> keep
		{Start: 9, End: 99, Bold: true},  // clamp
		{Start: 4, End: 2, Bold: true},   // invalid -> drop
	}
	got := NormalizeSpans(text, spans)
	want := []Span{
		{Start: 0, End: 8, Bold: true},
		{Start: 3, End: 4, Italic: true},
		{Start: 9, End: 11, Bold: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeSpans = %+v, want %+v", got, want)
	}
}

func TestShiftSpansInsertionBoundaries(t *testing.T) {
	// span [5,10) over "0123456789"
	spans := []Span{{Start: 5, End: 10, Bold: true}}

	// Insert at span start: span shifts right, new bytes unstyled.
	got := ShiftSpans(spans, 5, 5, 2, 12)
	want := []Span{{Start: 7, End: 12, Bold: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("insert at start: got %+v, want %+v", got, want)
	}

	// Insert at span end: span extends, new bytes styled.
	got = ShiftSpans(spans, 10, 10, 2, 12)
	want = []Span{{Start: 5, End: 12, Bold: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("insert at end: got %+v, want %+v", got, want)
	}

	// Insert inside: span extends over new bytes.
	got = ShiftSpans(spans, 7, 7, 2, 12)
	want = []Span{{Start: 5, End: 12, Bold: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("insert inside: got %+v, want %+v", got, want)
	}

	// Insert before the span: span moves right.
	got = ShiftSpans(spans, 0, 0, 3, 13)
	want = []Span{{Start: 8, End: 13, Bold: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("insert before: got %+v, want %+v", got, want)
	}
}

func TestShiftSpansReplacementAndDeletion(t *testing.T) {
	spans := []Span{{Start: 0, End: 10, Bold: true}}

	// Replace [3,6) with 2 bytes: span shrinks accordingly.
	got := ShiftSpans(spans, 3, 6, 2, 9)
	want := []Span{{Start: 0, End: 9, Bold: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("replace: got %+v, want %+v", got, want)
	}

	// Span entirely inside the replaced region inherits its formatting to the
	// replacement text (Word behavior): [4,6) replaced as part of [3,6) ends
	// up covering the new bytes at [3,5).
	inner := []Span{{Start: 4, End: 6, Italic: true}}
	got = ShiftSpans(inner, 3, 6, 2, 9)
	want = []Span{{Start: 3, End: 5, Italic: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inner span: got %+v, want %+v", got, want)
	}

	// Full deletion drops the span.
	got = ShiftSpans(spans, 0, 10, 0, 0)
	if len(got) != 0 {
		t.Fatalf("deleted span should vanish: %+v", got)
	}
}

func TestSplitSpans(t *testing.T) {
	spans := []Span{
		{Start: 0, End: 10, Bold: true},
		{Start: 4, End: 6, Italic: true},
	}
	before, after := SplitSpans(spans, 5)
	wantBefore := []Span{{Start: 0, End: 5, Bold: true}, {Start: 4, End: 5, Italic: true}}
	wantAfter := []Span{{Start: 5, End: 10, Bold: true}, {Start: 5, End: 6, Italic: true}}
	if !reflect.DeepEqual(before, wantBefore) {
		t.Fatalf("before = %+v, want %+v", before, wantBefore)
	}
	if !reflect.DeepEqual(after, wantAfter) {
		t.Fatalf("after = %+v, want %+v", after, wantAfter)
	}
}

func TestToggleAttrAddRemove(t *testing.T) {
	const n = 12

	// Add bold to a sub-range of an existing italic span.
	spans := []Span{{Start: 2, End: 8, Italic: true}}
	got := ToggleAttr(n, spans, 4, 6, AttrBold)
	want := []Span{
		{Start: 2, End: 8, Italic: true},
		{Start: 4, End: 6, Bold: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("add: got %+v, want %+v", got, want)
	}

	// Adding again over the full covered range removes it.
	got = ToggleAttr(n, got, 4, 6, AttrBold)
	want = []Span{{Start: 2, End: 8, Italic: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remove: got %+v, want %+v", got, want)
	}

	// Partial removal splits the span in three.
	bold := []Span{{Start: 0, End: 10, Bold: true}}
	got = ToggleAttr(n, bold, 3, 6, AttrBold)
	want = []Span{
		{Start: 0, End: 3, Bold: true},
		{Start: 6, End: 10, Bold: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("split remove: got %+v, want %+v", got, want)
	}
}

func TestToggleAttrCoverage(t *testing.T) {
	const n = 12
	spans := []Span{
		{Start: 0, End: 5, Bold: true},
		{Start: 5, End: 9, Bold: true},
	}
	if !HasAttr(spans, 1, 8, AttrBold) {
		t.Fatal("expected full coverage for [1,8)")
	}
	if HasAttr(spans, 1, 10, AttrBold) {
		t.Fatal("expected missing coverage for [1,10)")
	}
	if HasAttr(spans, 4, 4, AttrBold) {
		t.Fatal("empty range must not report coverage")
	}
	if !AttrAt(spans, 0, AttrBold) || !AttrAt(spans, 7, AttrBold) {
		t.Fatal("AttrAt must hold at start boundary and interior")
	}
	if AttrAt(spans, 9, AttrBold) || AttrAt(spans, 9, AttrItalic) {
		t.Fatal("AttrAt must not hold at an uncovered end boundary")
	}
}

func TestSetLinkTrimsOverlap(t *testing.T) {
	const n = 20
	spans := []Span{{Start: 0, End: 10, Link: "https://a.example"}}
	got := SetLink(n, spans, 5, 15, "https://b.example")
	want := []Span{
		{Start: 0, End: 5, Link: "https://a.example"},
		{Start: 5, End: 15, Link: "https://b.example"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SetLink overlap: got %+v, want %+v", got, want)
	}

	got = SetLink(n, got, 2, 12, "")
	want = []Span{
		{Start: 0, End: 2, Link: "https://a.example"},
		{Start: 12, End: 15, Link: "https://b.example"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SetLink clear: got %+v, want %+v", got, want)
	}
}

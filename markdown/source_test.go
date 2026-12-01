package markdown

import (
	"reflect"
	"strings"
	"testing"
)

func TestSourceMapUsesWholeDocumentReferencesAndKeepsDefinitionGaps(t *testing.T) {
	raw := "#   Title\n\n[link][ref]\n\n[ref]: https://example.test/\n\n## Later\n\n```go\nx\n```\n"
	doc, ranges, err := ParseWithSourceMap([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := Parse([]byte(raw))
	if err != nil || !reflect.DeepEqual(doc, ordinary) {
		t.Fatal("mapped parser changed semantics", err)
	}
	if len(ranges) != 4 {
		t.Fatal(ranges)
	}
	if raw[ranges[1].Start:ranges[1].End] != "[link][ref]\n" || raw[ranges[3].Start:ranges[3].End] != "```go\nx\n```\n" {
		t.Fatal("range ate a definition or missed the fence", ranges)
	}
	for _, r := range ranges {
		if r.Start < 0 || r.End < r.Start || r.End > len(raw) || r.Count < 1 {
			t.Fatal(r)
		}
	}
}

func TestFragmentParsingRetainsWholeFileReferences(t *testing.T) {
	raw := "[link][ref]\n\n[ref]: https://example.test/ \"title\"\n"
	refs := References([]byte(raw))
	whole, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	fragment, err := ParseWithReferences([]byte("[link][ref]\n"), refs)
	if err != nil || !reflect.DeepEqual(fragment, whole) {
		t.Fatal("fragment lost the file's reference context", fragment, whole, err)
	}
}

func TestSourceMapSharesReferenceContext(t *testing.T) {
	for _, raw := range []string{
		"# Heading\n\n[a][ref] [b][other]\n\n[ref]: /first \"title\"\n[other]: /second\n",
		"- [a][ref]\r\n\r\n[REF]: /first\r\n[ref]: /ignored\r\n",
		"plain text\n",
	} {
		doc, ranges, refs, err := ParseWithSourceMapAndReferences([]byte(raw))
		ordinary, ordinaryRanges, ordinaryErr := ParseWithSourceMap([]byte(raw))
		if err != nil || ordinaryErr != nil || !reflect.DeepEqual(doc, ordinary) || !reflect.DeepEqual(ranges, ordinaryRanges) {
			t.Fatal("combined parse changed the source mapping", raw, err, ordinaryErr)
		}
		byLabel := func(refs []Reference) map[string]Reference {
			m := make(map[string]Reference, len(refs))
			for _, r := range refs {
				m[r.Label] = r
			}
			return m
		}
		if !reflect.DeepEqual(byLabel(refs), byLabel(References([]byte(raw)))) {
			t.Fatal("combined parse changed references", refs, References([]byte(raw)))
		}
	}
}

func TestSourceMapIncludesContainerMarkersAndTableDelimiter(t *testing.T) {
	for _, raw := range []string{"> quote\n> \n> \n\nafter\n", "| H |\n| --- |\n\nafter\n", "- text\n- \n\nafter\n"} {
		_, ranges, err := ParseWithSourceMap([]byte(raw))
		if err != nil || len(ranges) != 2 {
			t.Fatal(raw, ranges, err)
		}
		want := raw[:strings.Index(raw, "\n\nafter")+1]
		if got := raw[ranges[0].Start:ranges[0].End]; got != want {
			t.Fatalf("block markers lost: %q want %q", got, want)
		}
	}
}

func TestSourceMapIncludesNestedFenceClosures(t *testing.T) {
	for _, raw := range []string{"- ```json\n  {}\n  ```\n\nafter\n", "> ```json\n> {}\n> ```\n\nafter\n"} {
		_, ranges, err := ParseWithSourceMap([]byte(raw))
		if err != nil || len(ranges) != 2 {
			t.Fatal(raw, ranges, err)
		}
		want := raw[:strings.Index(raw, "\n\nafter")+1]
		if got := raw[ranges[0].Start:ranges[0].End]; got != want {
			t.Fatalf("nested fence range=%q want %q", got, want)
		}
	}
}

func TestSourceMapIncludesMarkerOnlyAncestors(t *testing.T) {
	for _, block := range []string{
		"- \n  - one\n  - two\n",
		"-\n  -\n    - one\n",
		"> - \n>   - one\n",
		"1. \n    - one\n",
	} {
		raw := "before\n\n[ref]: /keep\n\n" + block + "\nafter\n"
		_, ranges, err := ParseWithSourceMap([]byte(raw))
		if err != nil || len(ranges) != 3 {
			t.Fatalf("source ranges: %q %#v %v", raw, ranges, err)
		}
		if got := raw[ranges[1].Start:ranges[1].End]; got != block {
			t.Fatalf("ancestor marker was lost: %q want %q", got, block)
		}
	}
}

func TestSourceMapIncludesTrailingEmptyNestedItems(t *testing.T) {
	for _, block := range []string{
		"- parent\n  \n  - \n  - \n",
		"1. parent\n   \n   - \n   - \n",
		"> - parent\n>   \n>   - \n",
		"- first\n- \n  - \n",
		"- first\n- - \n",
	} {
		raw := block + "\n[ref]: /keep\n\nafter\n"
		_, ranges, err := ParseWithSourceMap([]byte(raw))
		if err != nil || len(ranges) != 2 {
			t.Fatalf("source ranges: %q %#v %v", raw, ranges, err)
		}
		if got := raw[ranges[0].Start:ranges[0].End]; got != block {
			t.Fatalf("trailing markers lost: %q want %q", got, block)
		}
	}
}

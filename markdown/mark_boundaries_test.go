package markdown

import (
	"image/color"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
)

func TestReadableMarkBoundaries(t *testing.T) {
	for _, mark := range []struct {
		span document.Span
		text string
	}{
		{document.Span{Bold: true}, "**"},
		{document.Span{Italic: true}, "*"},
		{document.Span{Strike: true}, "~~"},
	} {
		for _, text := range []string{"标题", "标题？", "？标题", "“标题”", "标题！"} {
			sp := mark.span
			sp.End = len(text)
			d, err := document.New(document.Node{Text: text, Spans: []document.Span{sp}})
			if err != nil {
				t.Fatal(err)
			}
			out, err := Export(d)
			if want := mark.text + text + mark.text + "\n"; err != nil || out != want {
				t.Fatalf("unnecessary character references: got=%q want=%q err=%v", out, want, err)
			}
		}
	}
	for _, raw := range []string{
		"### <span style=\"background-color: #fff59d\">**加粗**</span>**标题？**\n",
		"### <span style=\"color: #fb8c00\">~~删除？~~</span>\n",
		"a<span style=\"color: #fb8c00\">_？斜体_</span>b\n",
	} {
		d, err := Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		out, err := Export(d)
		if err != nil || strings.Contains(out, "&#") {
			t.Fatal("HTML wrappers caused unnecessary protection", out, err)
		}
		again, err := Parse([]byte(out))
		if err != nil || again.Children[0].Text != d.Children[0].Text {
			t.Fatal("readable HTML/Markdown changed text", out, err)
		}
	}
}

func TestMarkBoundaryRoundTrips(t *testing.T) {
	// Exercise marks inserted by editing, including boundaries that cannot be
	// written literally in CommonMark/GFM. Compare attributes at original rune
	// positions rather than accepting a second lossy export as the expectation.
	for _, text := range []string{"标题？", "？标题", "前标题？后", "a!?b", "before title after", "中，英!?", "a*b_c~d\\e", "中文😀？", "(text)", "a<>&b"} {
		var positions []int
		for at := range text {
			positions = append(positions, at)
		}
		positions = append(positions, len(text))
		for a := 0; a+1 < len(positions); a++ {
			for b := a + 1; b < len(positions); b++ {
				for mask := 1; mask < 8; mask++ {
					for _, colored := range []bool{false, true} {
						spans := []document.Span{{Start: positions[a], End: positions[b], Bold: mask&1 != 0, Italic: mask&2 != 0, Strike: mask&4 != 0}}
						if colored {
							spans = append(spans, document.Span{Start: 0, End: positions[max(1, len(positions)/2)], Background: document.Color(color.NRGBA{R: 255, G: 245, B: 157, A: 255})})
						}
						d, err := document.New(document.Node{Text: text, Spans: spans})
						if err != nil {
							t.Fatal(err)
						}
						out, err := Export(d)
						if err != nil {
							t.Fatal(err)
						}
						again, err := Parse([]byte(out))
						if err != nil || len(again.Children) != 1 || again.Children[0].Text != text {
							t.Fatalf("text changed: %q -> %q -> %+v, err=%v", text, out, again, err)
						}
						for at, r := range text {
							background := func(spans []document.Span) document.TextColor {
								for _, sp := range spans {
									if sp.Start <= at && at < sp.End && sp.Background.Set {
										return sp.Background
									}
								}
								return document.TextColor{}
							}
							if background(spans) != background(again.Children[0].Spans) {
								t.Fatalf("background changed at %d in %q", at, out)
							}
							if unicode.IsSpace(r) {
								continue // Delimiter marks exclude their edge whitespace.
							}
							for _, attr := range []document.Attr{document.AttrBold, document.AttrItalic, document.AttrStrike} {
								want := document.HasAttr(spans, at, at+utf8.RuneLen(r), attr)
								if got := document.HasAttr(again.Children[0].Spans, at, at+utf8.RuneLen(r), attr); got != want {
									t.Fatalf("mark %v changed at %d: text=%q range=%d:%d mask=%d colored=%v source=%q", attr, at, text, positions[a], positions[b], mask, colored, out)
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestTrailingSpaceProtectionIsUnchanged(t *testing.T) {
	d, _ := document.New(document.Node{Text: "code ", Spans: []document.Span{{End: 4, Code: true}}})
	if out, err := Export(d); err != nil || out != "`code`&#32;\n" {
		t.Fatal(out, err)
	}
}

func TestEnclosingMarksKeepChineseLinksReadable(t *testing.T) {
	raw := "这是第一段，包含 **粗体**、*斜体* 和 [链接](https://example.com)。\n"
	d, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	n := &d.Children[0]
	n.Spans = append(n.Spans, document.Span{End: len(n.Text), Bold: true})
	d, err = document.New(d.Children...)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Export(d)
	if err != nil || strings.Contains(out, "&#") || strings.Count(out, "**") != 2 || !strings.Contains(out, "[链接](https://example.com)") {
		t.Fatal("enclosing bold was split around a link", out, err)
	}
	again, err := Parse([]byte(out))
	if err != nil || again.Children[0].Text != n.Text || !document.HasAttr(again.Children[0].Spans, 0, len(n.Text), document.AttrBold) {
		t.Fatal("enclosing bold changed meaning", out, err)
	}
}

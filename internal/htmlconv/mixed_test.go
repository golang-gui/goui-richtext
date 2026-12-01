package htmlconv

import (
	"strings"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

func TestMixedInlinePreservesDestinations(t *testing.T) {
	for _, destination := range []string{"path with spaces/img(1).png", "path%20with%20spaces/img(1).png", "中文/图 & \".png"} {
		t.Run(destination, func(t *testing.T) {
			n := document.Node{Kind: document.Paragraph, Text: document.ObjectText + "Link" + document.ObjectText + "Color" + document.ObjectText,
				Inlines: []document.Inline{
					{Offset: 0, Kind: document.ImageInline, Source: destination, Text: "alt", Title: "title"},
					{Offset: 7, Kind: document.RawInline, Text: "<font color='red'>"},
					{Offset: 15, Kind: document.RawInline, Text: "</font>"},
				},
				Spans: []document.Span{{Start: 3, End: 7, Link: destination, LinkTitle: "title"}},
			}
			out, ok := MixedInline(n)
			if !ok || len(out.Inlines) != 1 || out.Inlines[0].Source != destination || out.Inlines[0].Title != "title" || out.Text != document.ObjectText+"LinkColor" {
				t.Fatal("image destination or content changed during HTML adaptation", out)
			}
			found := false
			for _, s := range out.Spans {
				if s.HasLink() {
					found = true
					if s.Link != destination || s.LinkTitle != "title" {
						t.Fatal("link destination changed during HTML adaptation", s)
					}
				}
			}
			if !found {
				t.Fatal("lost link")
			}
		})
	}
}

func TestPublicHTMLExportStillEncodesURLSpaces(t *testing.T) {
	in := document.Inline{Kind: document.ImageInline, Source: "a b.png", Text: "alt"}
	if !strings.Contains(Image(in), `src="a%20b.png"`) {
		t.Fatal("public image HTML stopped encoding URLs", Image(in))
	}
	n := document.Node{Kind: document.Paragraph, Text: "Link", Spans: []document.Span{{Start: 0, End: 4, Link: "a b"}}}
	if !strings.Contains(Inline(n), `href="a%20b"`) {
		t.Fatal("public link HTML stopped encoding URLs", Inline(n))
	}
}

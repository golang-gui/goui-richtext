package html

import (
	"strings"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
	xhtml "golang.org/x/net/html"
)

// PlainText extracts text and image alt values from an HTML fragment. It
// decodes entities and collapses whitespace, with <br> contributing a space.
func PlainText(src string) string {
	z := xhtml.NewTokenizer(strings.NewReader(src))
	var out strings.Builder
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return strings.Join(strings.Fields(out.String()), " ")
		case xhtml.TextToken:
			out.Write(z.Text())
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := z.Token()
			switch token.Data {
			case "br":
				out.WriteByte(' ')
			case "img":
				for _, a := range token.Attr {
					if a.Key == "alt" {
						out.WriteString(a.Val)
						break
					}
				}
			}
		}
	}
}

// InlineText extracts a compact label from the inline content of a validated
// text node, using the same text projection as PlainText.
func InlineText(n document.Node) string { return PlainText(htmlconv.Inline(n)) }

package csscolor

import (
	"image/color"
	"testing"
)

// Distinguish valid colors, including transparent, from unsupported CSS.
func TestCSSColors(t *testing.T) {
	for _, tc := range []struct {
		text string
		want color.NRGBA
	}{{"red", color.NRGBA{R: 255, A: 255}}, {"#1234", color.NRGBA{R: 17, G: 34, B: 51, A: 68}}, {"rgb(100%, 0%, 0%)", color.NRGBA{R: 255, A: 255}}, {"rgba(0 128 255 / 50%)", color.NRGBA{G: 128, B: 255, A: 128}}, {"transparent", color.NRGBA{}}} {
		c, ok := ParseColor(tc.text)
		if !ok || c != tc.want {
			t.Fatal(tc, c, ok)
		}
		back, ok := ParseColor(ColorText(c))
		if !ok || back != c {
			t.Fatal("canonical roundtrip", c)
		}
	}
	for _, s := range []string{"#12345", "rgb(1 2)", "rgb(1,2%,3)", "rgb(NaN,1,2)", "rgb(1 2 3 4)", "url(x)", "inherit", "var(--c)"} {
		if _, ok := ParseColor(s); ok {
			t.Fatal("accepted", s)
		}
	}
}

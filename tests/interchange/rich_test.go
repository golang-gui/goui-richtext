package main

import "testing"

func TestRichComparisonScope(t *testing.T) {
	for _, pair := range [][2]string{{"<b>x</b>", "<p><strong>x</strong></p>"}, {"<div>\n x </div>", "<p>x</p>"}, {"<table><tr><td>\n x </td></tr></table>", "<table><tbody><tr><td>x</td></tr></tbody></table>"}, {"<p>a\n  b</p>", "<p>a b</p>"}} {
		if richSemantic(pair[0]) != richSemantic(pair[1]) {
			t.Fatal("supported normalization differs", pair)
		}
	}
	for _, pair := range [][2]string{{"<pre>a\n</pre>", "<pre>a</pre>"}, {"<p>a&nbsp;b</p>", "<p>a b</p>"}, {"<p><a href='a'>x</a></p>", "<p><a href='b'>x</a></p>"}, {"<table><tr><th>x</th></tr></table>", "<table><tr><td>x</td></tr></table>"}, {"<div class='x'>x</div>", "<p>x</p>"}, {"<p><u>x</u></p>", "<p>x</p>"}} {
		if richSemantic(pair[0]) == richSemantic(pair[1]) {
			t.Fatal("meaningful difference hidden", pair)
		}
	}
}

func TestRichComparisonRetainsEmptyAnchorAttributes(t *testing.T) {
	if richSemantic(`<p><a href="a"></a></p>`) == richSemantic(`<p><a href="b"></a></p>`) {
		t.Fatal("empty anchor destinations were ignored")
	}
}

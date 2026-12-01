package main

import (
	"testing"

	"github.com/golang-gui/goui-richtext/document"
)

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

func TestModelHTMLComparisonPreservesWhitespaceMeaning(t *testing.T) {
	for _, tc := range []struct {
		name, reference, exported string
		match                     bool
	}{
		{"equivalent hard breaks", "<p>one<br>\ntwo</p>", `<p style="white-space: pre-wrap">one<br>two</p>`, true},
		{"soft break", "<p>one\ntwo</p>", `<p>one&#10;two</p>`, true},
		{"soft break becomes hard", "<p>one\ntwo</p>", `<p style="white-space: pre-wrap">one&#10;two</p>`, false},
		{"preserved spaces", "<p>one  two\nthree<br>\nfour</p>",
			`<p style="white-space: pre-wrap">one  two<data value="&#10;"> </data>three<br>four</p>`, true},
		{"additional preserved space", "<p>one  two</p>", `<p style="white-space: pre-wrap">one   two</p>`, false},
		{"authored whitespace style removed", `<p style="white-space: pre-wrap">one  two</p>`, "<p>one two</p>", false},
		{"arbitrary style", "<p>one two</p>", `<p style="white-space: pre-wrap; color:red">one two</p>`, false},
		{"data element contains visible text", "<p>one two</p>", `<p>one<data value="&#10;">X</data>two</p>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := modelHTMLMatches(tc.reference, tc.exported, document.Document{}); got != tc.match {
				t.Fatalf("comparison gave %t for %q and %q", got, tc.reference, tc.exported)
			}
		})
	}
}

func TestModelHTMLComparisonAcceptsOnlyMatchingFenceTitles(t *testing.T) {
	d, err := document.New(document.Node{Kind: document.CodeBlock, Info: "go linenos"})
	if err != nil {
		t.Fatal(err)
	}
	const original = `<pre><code class="language-go" title="go excerpt">authored</code></pre><pre><code class="language-go">example</code></pre>`
	const matching = `<pre><code class="language-go" title="go excerpt">authored</code></pre><pre><code class="language-go" title="go linenos">example</code></pre>`
	if !modelHTMLMatches(original, matching, d) {
		t.Fatal("additional fence metadata was rejected")
	}
	const changed = `<pre><code class="language-go">authored</code></pre><pre><code class="language-go" title="go linenos">example</code></pre>`
	if modelHTMLMatches(original, changed, d) {
		t.Fatal("an authored title was lost")
	}
	if modelHTMLMatches(original, matching, document.Document{}) {
		t.Fatal("the fence title did not come from the document")
	}
}

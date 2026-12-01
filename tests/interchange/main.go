// Interchange corpus probe; no desktop or external resources are opened by
// Markdown rendering. Download the CommonMark JSON corpus separately, then run:
// go run ./tests/interchange -corpus /outside/repo/spec.json
// Reports exact semantic round trips separately from normalization of duplicate
// emphasis marks and supported HTML vocabulary/flow normalization. The original
// exact comparison is unchanged. -reference /path/to/cmark-gfm also compares an
// independent renderer. Original renderer/profile disagreements and official
// golden/profile differences are reported separately, not counted as agreement.
// Model HTML is checked against the reference rendered content as well.
// The external corpus remains subject to its own license and is not bundled.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	htmlformat "github.com/golang-gui/goui-richtext/html"
	"github.com/golang-gui/goui-richtext/markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	renderer "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

func semanticHTML(s string, normalize bool) string {
	root, err := html.Parse(strings.NewReader(s))
	if err != nil {
		panic(err)
	}
	type token struct {
		Boundary string
		Marks    string
		Text     string
	}
	var tokens []token
	var walk func(*html.Node, []string)
	walk = func(n *html.Node, marks []string) {
		if n.Type == html.TextNode {
			if n.Parent != nil && (n.Parent.Data == "body" || n.Parent.Data == "html" || n.Parent.Data == "head" || n.Parent.Data == "ul" || n.Parent.Data == "ol" || n.Parent.Data == "li" || n.Parent.Data == "blockquote") && strings.TrimSpace(n.Data) == "" {
				return
			}
			selected := marks
			if normalize {
				selected = nil
				seen := map[string]bool{}
				for _, mark := range marks {
					if !seen[mark] {
						selected = append(selected, mark)
						seen[mark] = true
					}
				}
			}
			m := strings.Join(selected, "|")
			if len(tokens) > 0 && tokens[len(tokens)-1].Boundary == "" && tokens[len(tokens)-1].Marks == m {
				tokens[len(tokens)-1].Text += n.Data
			} else {
				tokens = append(tokens, token{Marks: m, Text: n.Data})
			}
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			return
		}
		inline := n.Data == "strong" || n.Data == "em" || n.Data == "del" || n.Data == "a" || n.Data == "code" && n.Parent.Data != "pre"
		attrs, _ := json.Marshal(n.Attr)
		key := n.Data + string(attrs)
		if inline {
			marks = append(append([]string{}, marks...), key)
			sort.Strings(marks)
		} else {
			tokens = append(tokens, token{Boundary: "<" + key + ">"})
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, marks)
		}
		if !inline {
			tokens = append(tokens, token{Boundary: "</" + n.Data + ">"})
		}
	}
	walk(root, nil)
	out, _ := json.Marshal(tokens)
	return string(out)
}

func render(src string) string {
	var out bytes.Buffer
	if err := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(renderer.WithUnsafe())).Convert([]byte(src), &out); err != nil {
		panic(err)
	}
	return out.String()
}
func main() {
	path := flag.String("corpus", "", "path to CommonMark spec JSON")
	reference := flag.String("reference", "", "optional cmark-gfm executable (GFM extensions enabled)")
	flag.Parse()
	if *path == "" {
		flag.Usage()
		os.Exit(2)
	}
	var cases []struct {
		Markdown string
		HTML     string
		Example  int
		Section  string
	}
	data, err := os.ReadFile(*path)
	if err != nil {
		panic(err)
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		panic(err)
	}
	exact, normalized, htmlNormalized, failed, referenceDifferent, goldenDifferent := 0, 0, 0, 0, 0, 0
	markdownFailed, modelHTMLFailed := 0, 0
	for _, c := range cases {
		d, err := markdown.Parse([]byte(c.Markdown))
		if err != nil {
			fmt.Printf("FAIL %d %s: %v\n", c.Example, c.Section, err)
			failed++
			continue
		}
		out, err := markdown.Export(d)
		if err != nil {
			panic(err)
		}
		before, after := render(c.Markdown), render(out)
		if c.HTML != "" && richSemantic(before) != richSemantic(c.HTML) {
			goldenDifferent++
			fmt.Printf("GOLDEN/profile difference %d %s\n", c.Example, c.Section)
		}
		classify := func(before, after string) int {
			if semanticHTML(before, false) == semanticHTML(after, false) {
				return 0
			}
			if semanticHTML(before, true) == semanticHTML(after, true) {
				return 1
			}
			if richSemantic(before) == richSemantic(after) {
				return 2
			}
			return 3
		}
		result := classify(before, after)
		nativeHTML, err := htmlformat.Export(d)
		if err != nil {
			panic(err)
		}
		caseFailed := false
		if !modelHTMLMatches(before, nativeHTML, d) {
			fmt.Printf("FAIL model HTML %d %s\ninput: %s\nmodel: %s\n", c.Example, c.Section, c.Markdown, nativeHTML)
			modelHTMLFailed++
			caseFailed = true
		}
		if *reference != "" {
			convert := func(src string) string {
				cmd := exec.Command(*reference, "--unsafe", "-e", "table", "-e", "strikethrough", "-e", "autolink", "-e", "tasklist")
				cmd.Stdin = strings.NewReader(src)
				data, err := cmd.Output()
				if err != nil {
					panic(err)
				}
				return string(data)
			}
			original, changed := convert(c.Markdown), convert(out)
			disagree := richSemantic(original) != richSemantic(before)
			if disagree {
				referenceDifferent++
				fmt.Printf("REFERENCE difference %d %s\n", c.Example, c.Section)
			}
			if !disagree && richSemantic(original) != richSemantic(changed) {
				fmt.Printf("FAIL cmark roundtrip %d %s\ninput: %s\noutput: %s\n", c.Example, c.Section, c.Markdown, out)
				caseFailed = true
			}
		}
		switch result {
		case 0:
			exact++
		case 1:
			normalized++
			fmt.Printf("NORMALIZED duplicate marks: %d %s\n", c.Example, c.Section)
		case 2:
			htmlNormalized++
			fmt.Printf("NORMALIZED HTML vocabulary/flow: %d %s\n", c.Example, c.Section)
		default:
			fmt.Printf("FAIL %d %s\ninput: %s\noutput: %s\n", c.Example, c.Section, c.Markdown, out)
			markdownFailed++
			caseFailed = true
		}
		if caseFailed {
			failed++
		}

	}
	fmt.Printf("total=%d exact=%d normalized_duplicate_marks=%d normalized_html=%d reference_differences=%d golden_profile_differences=%d markdown_failed=%d model_html_failed=%d failed=%d\n",
		len(cases), exact, normalized, htmlNormalized, referenceDifferent, goldenDifferent, markdownFailed, modelHTMLFailed, failed)
	if len(cases) == 0 || failed > 0 {
		os.Exit(1)
	}
}

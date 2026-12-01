package markdown

import (
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// RetainedFragment is source information absent from the rich tree. Text is a
// standalone fragment: container markers are removed from reference definitions
// so they remain valid even when their original container has been deleted.
type RetainedFragment struct {
	Start, End int
	Text       string
}

// RetainedDefinitions collects every definition, including unused, duplicate
// and nested definitions, rather than only the parser's resolved destinations.
func RetainedDefinitions(source []byte) []RetainedFragment {
	raw := strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "\r", "\n")
	if !strings.Contains(raw, "]:") {
		return nil
	}
	src := []byte(raw)
	root := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(src))
	var result []RetainedFragment
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		ref, ok := n.(*ast.LinkReferenceDefinition)
		if !entering || !ok || ref.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		var out strings.Builder
		for i := 0; i < ref.Lines().Len(); i++ {
			line := ref.Lines().At(i)
			value := line.Value(src)
			out.Write(value)
			if len(value) == 0 || value[len(value)-1] != '\n' {
				out.WriteByte('\n')
			}
		}
		first, last := ref.Lines().At(0), ref.Lines().At(ref.Lines().Len()-1)
		result = append(result, RetainedFragment{sourceLineStart(raw, first.Start), sourceLineEnd(raw, last.Stop), out.String()})
		return ast.WalkSkipChildren, nil
	})
	sort.SliceStable(result, func(i, j int) bool { return result[i].Start < result[j].Start })
	return result
}

// RetainedSource also collects unrendered root gaps in source order. It is used
// when rebuilding; ordinary leaf edits retain their original source bytes.
func RetainedSource(source []byte) ([]RetainedFragment, error) {
	raw := strings.ReplaceAll(strings.ReplaceAll(string(source), "\r\n", "\n"), "\r", "\n")
	src := []byte(raw)
	result := RetainedDefinitions(src)
	_, ranges, _, err := ParseEditingWithSourceMapAndReferences(src)
	if err != nil {
		return nil, err
	}
	definitions := append([]RetainedFragment(nil), result...)
	gap := func(start, end int) {
		if start >= end {
			return
		}
		at := start
		var out strings.Builder
		first := sort.Search(len(definitions), func(i int) bool { return definitions[i].Start >= start })
		for _, ref := range definitions[first:] {
			if ref.Start >= end {
				break
			}
			if ref.Start < start || ref.End > end {
				continue
			}
			out.WriteString(raw[at:ref.Start])
			at = ref.End
		}
		out.WriteString(raw[at:end])
		var hidden strings.Builder
		for _, line := range strings.SplitAfter(out.String(), "\n") {
			// Marker-only container tails can lie beyond Goldmark's text
			// segments. Their visible structure is already in the rich tree;
			// they are not hidden metadata to append after a rebuild.
			if !containerMarkerOnly(line) {
				hidden.WriteString(line)
			}
		}
		if value := strings.Trim(hidden.String(), " \t\n"); value != "" {
			result = append(result, RetainedFragment{start, end, value + "\n"})
		}
	}
	previous := 0
	for _, r := range ranges {
		gap(previous, r.Start)
		previous = r.End
	}
	gap(previous, len(raw))
	sort.SliceStable(result, func(i, j int) bool { return result[i].Start < result[j].Start })
	return result, nil
}

package htmlconv

import (
	"strings"
)

// SplitFile retains the literal document shell outside a body. Invalid shells
// remain part of the body source rather than being silently discarded.
func SplitFile(src string) (body, prefix, suffix string, metadata bool) {
	ns, err := tree(src)
	if err != nil {
		return src, "", "", false
	}
	var shell *element
	for _, n := range ns {
		if n.name == "html" || n.name == "body" {
			if shell != nil {
				return src, "", "", false
			}
			shell = n
		}
	}
	if shell == nil {
		return src, "", "", false
	}
	for _, n := range ns {
		if n == shell || n.textNode && htmlSpace(n.text) {
			continue
		}
		if n.name == "!raw" {
			if !strings.HasPrefix(strings.ToLower(raw(src, n)), "<!doctype") {
				metadata = true
			}
			continue
		}
		// Visible siblings cannot be hidden inside file metadata.
		return src, "", "", false
	}
	bodyNode := shell
	if shell.name == "html" {
		bodyNode = nil
		for _, n := range shell.children {
			switch {
			case n.name == "body":
				if bodyNode != nil {
					return src, "", "", false
				}
				bodyNode = n
			case n.name == "head":
				metadata = metadata || strings.TrimSpace(src[n.openEnd:n.closeStart]) != "" || len(n.attrs) > 0
			case n.textNode && strings.TrimSpace(n.text) == "":
			default:
				return src, "", "", false
			}
		}
	}
	if bodyNode == nil {
		return src, "", "", false
	}
	metadata = metadata || len(shell.attrs) > 0 || len(bodyNode.attrs) > 0
	return src[bodyNode.openEnd:bodyNode.closeStart], src[:bodyNode.openEnd], src[bodyNode.closeStart:], metadata
}

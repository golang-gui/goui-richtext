package html

import (
	"errors"
	"unicode/utf8"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
)

// File retains an HTML document shell separately from its editable body.
// A body fragment has an empty shell. Copies retain independent value metadata.
type File struct {
	Document       document.Document
	prefix, suffix string
	metadata       bool
}

// BodyRange returns the byte bounds of the editable body in src.
// Fragments and source without a valid shell use the entire input.
func BodyRange(src string) (start, end int) {
	_, prefix, suffix, _ := htmlconv.SplitFile(src)
	return len(prefix), len(src) - len(suffix)
}

// ParseFile imports the body and retains doctype, head and wrapper attributes.
func ParseFile(src []byte) (File, error) {
	if !utf8.Valid(src) {
		return File{}, errors.New("html: invalid UTF-8")
	}
	body, prefix, suffix, metadata := htmlconv.SplitFile(string(src))
	doc, err := Parse([]byte(body))
	if err != nil {
		return File{}, err
	}
	return File{Document: doc, prefix: prefix, suffix: suffix, metadata: metadata}, nil
}

// HasMetadata reports document metadata which a Markdown body cannot carry.
func (f File) HasMetadata() bool { return f.metadata }

// Export serializes the current body inside the retained document shell.
func (f File) Export(doc document.Document) (string, error) {
	body, err := Export(doc)
	if err != nil {
		return "", err
	}
	return f.prefix + body + f.suffix, nil
}

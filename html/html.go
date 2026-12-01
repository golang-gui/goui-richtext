// Package html imports and exports a bounded rich-text HTML vocabulary.
// Unsupported regions remain visible source and are never executed.
package html

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/internal/htmlconv"
)

// Parse imports an HTML body fragment. Use ParseFile to retain a document shell.
func Parse(src []byte) (document.Document, error) {
	nodes, err := htmlconv.Parse(string(src))
	if err != nil {
		return document.Document{}, err
	}
	return document.New(nodes...)
}

// Export emits a normalized HTML body fragment, retaining unsupported source.
func Export(d document.Document) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	return htmlconv.Blocks(d.Children), nil
}

// ExportBlock serializes a single valid document root for insertion into an
// existing body. A blank paragraph emits <p></p>. The result adds no separator.
func ExportBlock(n document.Node) (string, error) {
	d := document.Document{Children: []document.Node{n}}
	if err := d.Validate(); err != nil {
		return "", err
	}
	return htmlconv.Block(n), nil
}

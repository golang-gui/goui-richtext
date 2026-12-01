# GOUI RichText

GOUI RichText provides a native rich-text editor for Go applications built with
GOUI. It supports inline formatting, headings, quotes, lists, task checkboxes,
tables, images, links, highlighted code blocks, search and undo.

The library edits structured documents directly. Hosts can use
`document.New` to create one, or map their own format to `document.Document`.

| Package | Purpose |
| --- | --- |
| `github.com/golang-gui/goui-richtext/document` | Document tree, selections and edit history |
| `github.com/golang-gui/goui-richtext/richtext` | Imperative GOUI editor and editor-owned commands |
| `github.com/golang-gui/goui-richtext/ui` | Declarative editor view and aliases for document types |
| `github.com/golang-gui/goui-richtext/markdown` | CommonMark and GFM conversion, editing output and source maps |
| `github.com/golang-gui/goui-richtext/html` | HTML body conversion and document shell preservation |
| `github.com/golang-gui/goui-richtext/csscolor` | Parse and format sRGB CSS color values |

The format packages work directly with `document.Document` and can be used
without a desktop. Both expose `Parse` and `Export`. Use `html.ParseFile` to
retain the doctype, head and wrapper around an HTML body. Unsupported HTML is
retained as source.

## Run the example

Use Go 1.25.8 or newer and a GOUI desktop environment.

```sh
go run ./example/editor
```

The example shows a scrollable editor using a `document.Document` and the
declarative binding. Create the document outside the GOUI build callback and
reuse its pointer across rebuilds to preserve local edits. Use `richtext.New()`
and `SetDocument` for imperative integration. [Runnable example](example/editor/main.go)

The editor registers its Basic and Modern appearance rules on import. Code
blocks use the language tokenizers and schemes from GOUI SourceView.

## Test

```sh
GOWORK=off go test ./...
GOWORK=off go vet ./...
```

The interchange probe can compare Markdown and HTML round trips against a
separately downloaded CommonMark corpus.

```sh
go run ./tests/interchange -corpus /path/to/spec.json
```

## License

[MIT](LICENSE)

package ui

import (
	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui-richtext/richtext"
	"image/color"
)

// These aliases preserve the imperative types, methods and ownership. The
// declarative package does not maintain another document or editing state.
type (
	EditorWidget             = richtext.Editor
	CodeBlockInfo            = richtext.CodeBlockInfo
	CodeBlockHeaderDelegate  = richtext.CodeBlockHeaderDelegate
	CodeBlockOverlayDelegate = richtext.CodeBlockOverlayDelegate
	State                    = richtext.State
	CommandID                = richtext.CommandID
	ImageLoader              = richtext.ImageLoader
	ScalableImage            = richtext.ScalableImage
	ImageTarget              = richtext.ImageTarget
	SearchQuery              = richtext.SearchQuery
	SearchState              = richtext.SearchState
	Document                 = document.Document
	Node                     = document.Node
	Kind                     = document.Kind
	Position                 = document.Position
	Selection                = document.Selection
	Link                     = document.Link
	Span                     = document.Span
	TextColor                = document.TextColor
	Attr                     = document.Attr
	MarkState                = document.MarkState
	DocumentState            = document.State
	Inline                   = document.Inline
	InlineKind               = document.InlineKind
	TaskState                = document.TaskState
	Alignment                = document.Alignment
)

const (
	CommandUndo      = richtext.CommandUndo
	CommandRedo      = richtext.CommandRedo
	CommandCut       = richtext.CommandCut
	CommandCopy      = richtext.CommandCopy
	CommandPaste     = richtext.CommandPaste
	CommandDelete    = richtext.CommandDelete
	CommandSelectAll = richtext.CommandSelectAll
	CommandBold      = richtext.CommandBold
	CommandItalic    = richtext.CommandItalic
	CommandUnderline = richtext.CommandUnderline
	CommandStrike    = richtext.CommandStrike
	CommandCode      = richtext.CommandCode

	Paragraph   = document.Paragraph
	Heading     = document.Heading
	CodeBlock   = document.CodeBlock
	Rule        = document.Rule
	Quote       = document.Quote
	BulletList  = document.BulletList
	OrderedList = document.OrderedList
	ListItem    = document.ListItem
	Table       = document.Table
	TableRow    = document.TableRow
	TableCell   = document.TableCell
	HTMLBlock   = document.HTMLBlock

	AttrBold      = document.AttrBold
	AttrItalic    = document.AttrItalic
	AttrStrike    = document.AttrStrike
	AttrCode      = document.AttrCode
	AttrLink      = document.AttrLink
	AttrUnderline = document.AttrUnderline

	MarkOff   = document.MarkOff
	MarkOn    = document.MarkOn
	MarkMixed = document.MarkMixed

	NotTask       = document.NotTask
	TaskUnchecked = document.TaskUnchecked
	TaskChecked   = document.TaskChecked

	AlignDefault = document.AlignDefault
	AlignLeft    = document.AlignLeft
	AlignCenter  = document.AlignCenter
	AlignRight   = document.AlignRight

	ImageInline = document.ImageInline
	RawInline   = document.RawInline
	LinkInline  = document.LinkInline
	ObjectText  = document.ObjectText
)

// Element style names are shared with the imperative control.
const (
	StyleQuote          = richtext.StyleQuote
	StyleCodeBlock      = richtext.StyleCodeBlock
	StyleRule           = richtext.StyleRule
	StyleLink           = richtext.StyleLink
	StyleInlineCode     = richtext.StyleInlineCode
	StyleImageSelection = richtext.StyleImageSelection
	StyleImageRetry     = richtext.StyleImageRetry
	StyleTable          = richtext.StyleTable
	StyleHeading        = richtext.StyleHeading
	StyleTask           = richtext.StyleTask
)

// NewDocument assigns missing node identities, validates structure and copies
// the supplied nodes using the imperative document constructor.
func NewDocument(nodes ...Node) (Document, error) { return document.New(nodes...) }

// Color constructs an explicit document color.
func Color(c color.NRGBA) TextColor { return document.Color(c) }

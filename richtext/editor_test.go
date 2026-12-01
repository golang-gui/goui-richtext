package richtext

import (
	"errors"
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/platform/typography"
	"github.com/golang-gui/goui/style"
)

func TestLeadingRuleAndEmptyParagraphMeasureWithoutLayout(t *testing.T) {
	for _, kind := range []document.Kind{document.Rule, document.Paragraph} {
		doc, err := document.New(document.Node{Kind: kind}, document.Node{Kind: document.Paragraph, Text: "body"})
		if err != nil {
			t.Fatal(err)
		}
		w := New()
		if err := w.SetDocument(doc); err != nil {
			t.Fatal(err)
		}
		m := w.Measure(layout.Unbounded())
		if m.Height <= 0 {
			t.Fatal("empty/rule document lost its extent")
		}
		if len(w.blocks) != 2 || w.blocks[1].Start != 1 {
			t.Fatal("empty block positions collided", w.blocks)
		}
	}
}

func TestContainerProjectionAndOwnerIsolation(t *testing.T) {
	doc, err := document.New(document.Node{Kind: document.Quote, Children: []document.Node{{Kind: document.OrderedList, Start: 7, Tight: true, Children: []document.Node{{Kind: document.ListItem, Children: []document.Node{{Kind: document.Heading, Level: 2, Text: "title"}, {Kind: document.Paragraph, Text: "continuation"}}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	if w.blocks[0].Kind != document.Heading || !w.blocks[0].Marker || w.blocks[0].Index != 7 || w.blocks[1].Marker || w.blocks[1].QuoteDepth != 1 {
		t.Fatal("projection lost independent heading/list/quote structure", w.blocks)
	}
	copy := w.Document()
	copy.Children[0].Children = nil
	if len(w.Document().Children[0].Children) != 1 {
		t.Fatal("widget exposed mutable document")
	}
}

type fontLayout struct {
	typography.TextLayout
	fonts []typography.FontInfo
}

func (l *fontLayout) SetTextFont(_, _ int, f typography.FontInfo) { l.fonts = append(l.fonts, f) }
func TestOverlappingMarksCombineNativeFonts(t *testing.T) {
	l := &fontLayout{}
	applySpanLayout(l, "abcd", []document.Span{{Start: 0, End: 4, Bold: true}, {Start: 1, End: 3, Italic: true}}, typography.TextFormat{Font: typography.FontInfo{Size: 18}}, defaultLinkColor, nil)
	if len(l.fonts) != 3 || l.fonts[1].Weight != typography.FontWeightBold || l.fonts[1].Style != typography.FontStyleItalic || l.fonts[1].Size != 18 {
		t.Fatal("overlapping marks overwrote font attributes", l.fonts)
	}
}

type markerTypography struct {
	typography.Context
	formats []typography.TextFormat
}

func (c *markerTypography) NewTextLayout(_ string, f typography.TextFormat, _, _ float32) (typography.TextLayout, error) {
	c.formats = append(c.formats, f)
	return &fontLayout{}, nil
}

type typographyApplication struct {
	gui.Application
	context typography.Context
}

func (a typographyApplication) Typography() typography.Context { return a.context }
func (a typographyApplication) StyleSheet() style.StyleSheet   { return gui.DefaultStyleSheet() }

func TestListMarkerRetainsItsOwnFontWhenNumberRepeats(t *testing.T) {
	w := New()
	c := &markerTypography{}
	previous := gui.App
	gui.App = typographyApplication{context: c}
	t.Cleanup(func() { gui.App = previous })
	paragraph := w.markerLayout("1.", docBlock{Kind: document.Paragraph}, defaultLinkColor)
	heading := w.markerLayout("1.", docBlock{Kind: document.Heading, Level: 1}, defaultLinkColor)
	if paragraph == heading || len(c.formats) != 2 || c.formats[1].Font.Size != 2.25*c.formats[0].Font.Size || c.formats[1].Font.Weight != typography.FontWeightBold {
		t.Fatal("heading reused paragraph marker font", c.formats)
	}
	if w.markerLayout("1.", docBlock{Kind: document.Paragraph}, defaultLinkColor) != paragraph || len(c.formats) != 2 {
		t.Fatal("unchanged marker did not reuse its layout")
	}
}

type failingTypography struct{ typography.Context }

func (failingTypography) NewTextLayout(string, typography.TextFormat, float32, float32) (typography.TextLayout, error) {
	return nil, errors.New("injected layout failure")
}

func TestLayoutErrorCallbackCanReplaceDocument(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Kind: document.Paragraph, Text: "replacement"}, document.Node{Kind: document.Rule})
	if err != nil {
		t.Fatal(err)
	}
	previous := gui.App
	gui.App = typographyApplication{context: failingTypography{}}
	t.Cleanup(func() { gui.App = previous })
	w.ConnectError(func(error) {
		if err := w.SetDocument(doc); err != nil {
			t.Fatal(err)
		}
	})
	w.Measure(layout.Unbounded())
	if w.Text() != "replacement\n" || w.layoutReady {
		t.Fatal("outer layout published stale geometry after callback replaced document")
	}
}

// Ctrl+Tab 不能被表格导航或列表缩进截获，必须向宿主的标签快捷键冒泡。
func TestModifiedTabBubbles(t *testing.T) {
	doc, err := document.New(document.Node{Kind: document.Table, Alignments: []document.Alignment{document.AlignDefault}, Children: []document.Node{{Kind: document.TableRow, Children: []document.Node{{Kind: document.TableCell, Text: "cell"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	if !w.EditingState().InTable {
		t.Fatal("测试未处于表格")
	}
	for _, mods := range []events.Modifiers{events.ModifierControl, events.ModifierControl | events.ModifierShift, events.ModifierAlt} {
		if w.editingKey(events.KeyEvent{EventType: events.KeyDown, Key: events.KeyTab, Modifiers: mods}) {
			t.Fatal("修饰 Tab 被编辑器截获", mods)
		}
	}
}

func TestNativeInputContextSurvivesReadonlyTransitions(t *testing.T) {
	w := New()
	context := w.IMContext()
	if context == nil {
		t.Fatal("missing input context")
	}
	w.SetReadOnly(true)
	if w.IMContext() != context {
		t.Fatal("read-only change invalidated native focus binding")
	}
	before := w.Document()
	revision := w.Revision()
	w.onCommit(gui.IMCommit{Text: "blocked"})
	w.onPreedit("blocked", 0)
	if w.Revision() != revision || w.Text() != before.Project().Text {
		t.Fatal("read-only input changed the document")
	}
	w.SetReadOnly(false)
	if w.IMContext() != context {
		t.Fatal("editing did not reuse its input context")
	}
}

func TestDocumentImportHonorsReadOnlyAndClearsStructuralSelection(t *testing.T) {
	w := New()
	if err := w.InsertTable(1, 1); err != nil {
		t.Fatal(err)
	}
	if err := w.SelectTable(); err != nil {
		t.Fatal(err)
	}
	before, revision := w.Document(), w.Revision()
	replacement, _ := document.New(document.Node{Kind: document.Paragraph, Text: "imported"})
	w.SetReadOnly(true)
	if err := w.ReplaceDocument(replacement); err == nil || w.Revision() != revision || !reflect.DeepEqual(w.Document(), before) {
		t.Fatal("read-only import changed the document")
	}
	w.SetReadOnly(false)
	if err := w.ReplaceDocument(replacement); err != nil {
		t.Fatal(err)
	}
	if w.Text() != "imported" || w.EditingState().TableSelected {
		t.Fatal("import retained stale table selection")
	}
	if !w.Undo() || !reflect.DeepEqual(w.Document(), before) {
		t.Fatal("import undo lost table structure")
	}
}

package richtext

import (
	"reflect"
	"testing"

	"github.com/golang-gui/goui-richtext/document"
	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/gui/textedit"
	"github.com/golang-gui/goui/mlang"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/platform/typography"
)

func TestSharedCommandsFollowSelectionReadonlyAndHistory(t *testing.T) {
	w, clipboard := clipboardFixture(t)
	copy, cut, undo, redo := w.Command(CommandCopy), w.Command(CommandCut), w.Command(CommandUndo), w.Command(CommandRedo)
	if !copy.Enabled() || !cut.Enabled() || undo.Enabled() || redo.Enabled() {
		t.Fatal("initial command availability")
	}
	notifications := 0
	copy.ConnectEnabled(func(bool) { notifications++ })
	sel := w.Selection()
	caret := document.Selection{Anchor: sel.Caret, Caret: sel.Caret}
	if err := w.SetSelection(caret); err != nil {
		t.Fatal(err)
	}
	if copy.Enabled() || cut.Enabled() || notifications != 1 {
		t.Fatal("selection-only changes did not update borrowed commands")
	}
	copy.Activate()
	if clipboard.writes != 0 {
		t.Fatal("disabled copy touched clipboard")
	}
	if err := w.SetSelection(sel); err != nil {
		t.Fatal(err)
	}
	cut.Activate()
	if w.Text() != "c" || clipboard.writes != 1 || !undo.Enabled() || copy.Enabled() {
		t.Fatal("shared cut lost selection, clipboard or history")
	}
	undo.Activate()
	if w.Text() != "abc" || w.Selection() != sel || !redo.Enabled() || w.Command(CommandCopy) != copy {
		t.Fatal("undo changed command identity or lost the selected document")
	}
	w.SetReadOnly(true)
	if !copy.Enabled() || cut.Enabled() || undo.Enabled() || redo.Enabled() || w.Command(CommandBold).Enabled() {
		t.Fatal("readonly command availability")
	}
	w.SetEnabled(false)
	if copy.Enabled() || clipboard.reads != 0 {
		t.Fatal("disabled commands or availability queried clipboard contents")
	}
}

func TestKeyboardAndMenusUseTheSameCommandWithoutDuplicateDispatch(t *testing.T) {
	w, _ := clipboardFixture(t)
	bold := w.Command(CommandBold)
	activations := 0
	bold.ConnectActivate(func() { activations++ })
	key := events.KeyEvent{EventType: events.KeyDown, Key: events.KeyB, Modifiers: primaryModifier}
	if !w.editingKey(key) || activations != 1 || w.EditingState().Bold != document.MarkOff {
		t.Fatal("native key map did not activate the shared command exactly once")
	}
	bold.Activate()
	if activations != 2 || w.EditingState().Bold != document.MarkOn {
		t.Fatal("menu command did not use the same operation")
	}
	if len(bold.Shortcuts()) != 1 || bold.Shortcuts()[0].Gesture().DisplayText() == "" {
		t.Fatal("format command has no native menu hint")
	}
	w.SetReadOnly(true)
	if !w.editingKey(key) || activations != 2 {
		t.Fatal("disabled formatting shortcut must be consumed without activation")
	}
	redo := w.Command(CommandRedo).Shortcuts()
	if len(redo) != 2 || redo[0].Gesture().Modifiers != gui.ModPrimary|gui.ModShift || redo[1].Gesture().Key != gui.KeyY {
		t.Fatal("redo lost its canonical hint or secondary keyboard binding")
	}
}

func TestCommandLifetimeAndContextEntryCleanup(t *testing.T) {
	w, clipboard := clipboardFixture(t)
	copy := w.Command(CommandCopy)
	w.handleUnmount()
	if copy.Enabled() || len(copy.Shortcuts()) != 0 {
		t.Fatal("unmounted editor left borrowed command enabled")
	}
	copy.Activate()
	if clipboard.writes != 0 {
		t.Fatal("unmounted command activated")
	}
	w.handleMount()
	if w.Command(CommandCopy) != copy || !copy.Enabled() {
		t.Fatal("remount replaced or did not restore command")
	}
	m := &editMenu{}
	item := m.appendCommand(gui.NewMenu(), "Copy", copy, copy.Activate)
	entry := item.Command()
	entry.Activate()
	if clipboard.writes != 1 || len(entry.Shortcuts()) != 1 {
		t.Fatal("context entry failed to delegate or omitted shortcut metadata")
	}
	m.releaseCommands()
	entry.Activate()
	if entry.Enabled() || len(entry.Shortcuts()) != 0 || clipboard.writes != 1 || !copy.Enabled() {
		t.Fatal("released context entry retained activation or damaged shared editor command")
	}
	w.releaseCommands()
	copy.Activate()
	if copy.Enabled() || len(copy.Shortcuts()) != 0 || clipboard.writes != 1 || w.Command(commandCount) != nil {
		t.Fatal("released command retained editor callback or invalid ID was accepted")
	}
}

func TestShortcutAssociationReentryCannotRetainAnUnmountedEditor(t *testing.T) {
	w, clipboard := clipboardFixture(t)
	copy := w.Command(CommandCopy)
	w.handleUnmount()
	interrupted := false
	handle := copy.ConnectShortcuts(func() {
		if !interrupted && len(copy.Shortcuts()) > 0 {
			interrupted = true
			w.handleUnmount()
		}
	})
	w.handleMount()
	copy.Activate()
	if !interrupted || !w.suspended || copy.Enabled() || len(copy.Shortcuts()) != 0 || clipboard.writes != 0 {
		t.Fatal("association callback left an unmounted command or reverse reference alive")
	}
	handle.Disconnect()
	w.handleMount()
	if w.Command(CommandCopy) != copy || !copy.Enabled() || len(copy.Shortcuts()) != 1 {
		t.Fatal("subsequent remount did not restore one binding on the same command")
	}
}

func TestMenuAvailabilityUsesEditingStateWithoutReadingClipboard(t *testing.T) {
	w, c := clipboardFixture(t)
	if !w.canCommand(commandCopy) || !w.canCommand(commandCut) || w.canCommand(commandUndo) {
		t.Fatal("initial availability")
	}
	w.SetReadOnly(true)
	for _, cmd := range []editCommand{commandCut, commandPaste, commandDelete, commandUndo, commandRedo} {
		if w.canCommand(cmd) {
			t.Fatal("readonly command enabled", cmd)
		}
		w.runCommand(cmd)
	}
	if !w.canCommand(commandCopy) || !w.canCommand(commandSelectAll) || c.reads != 0 || c.writes != 0 || w.Text() != "abc" {
		t.Fatal("availability fetched clipboard or changed content")
	}
	w.SetEnabled(false)
	for cmd := commandUndo; cmd <= commandSelectAll; cmd++ {
		if w.canCommand(cmd) {
			t.Fatal("disabled command enabled", cmd)
		}
	}
}

func TestSelectionHitUsesPaintedRectanglesIncludingTrailingHalf(t *testing.T) {
	w := New()
	doc, _ := document.New(document.Node{Kind: document.Paragraph, Text: "abcd"})
	if err := w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	var clusters []typography.TextCluster
	for i := range 4 {
		clusters = append(clusters, typography.TextCluster{Start: i, Length: 1, X: float32(i * 10), Width: 10, Height: 20})
	}
	w.displayBlocks = w.blocks
	w.origins = []geometry.Point{{X: 12, Y: 8}}
	w.slots = []geometry.Rectangle{geometry.Rect(0, 0, 100, 28)}
	w.caches[0].geom = textedit.NewGeometry([]typography.TextLine{{Length: 4, Height: 20, Width: 40}}, clusters, 4, 20)
	w.layoutReady = true
	w.selection = textedit.Selection{Anchor: 3, Caret: 1}
	for _, p := range []geometry.Point{{X: 22, Y: 18}, {X: 41.9, Y: 18}} {
		if !w.selectionContains(p) {
			t.Fatal("painted selection missed", p)
		}
	}
	for _, p := range []geometry.Point{{X: 42, Y: 18}, {X: 21.9, Y: 18}, {X: 30, Y: 29}} {
		if w.selectionContains(p) {
			t.Fatal("unpainted position matched", p)
		}
	}
}

func TestLinkRequestsRecheckAfterExternalCallbacks(t *testing.T) {
	w := New()
	doc, _ := document.New(document.Node{Kind: document.Paragraph, Text: "link", Spans: []document.Span{{Start: 0, End: 4, Link: "https://example.test"}}})
	_ = w.SetDocument(doc)
	link, _ := w.LinkAt(w.Selection().Caret)
	calls := 0
	w.ConnectOpenLink(func(document.Link) { calls++; _ = w.SetDocument(doc) })
	w.ConnectOpenLink(func(document.Link) { t.Fatal("request delivered after document reload") })
	w.openLink(link)
	if calls != 1 {
		t.Fatal("open request missing")
	}
	w.ConnectEditLink(func(document.Link) { calls++ })
	w.SetReadOnly(true)
	w.runLinkCommand(linkEdit, link)
	w.runLinkCommand(linkRemove, link)
	if calls != 1 || len(w.Document().Children[0].Spans) != 1 {
		t.Fatal("readonly link mutation")
	}
}

func TestMenuLabelsHaveAllSupportedTranslations(t *testing.T) {
	previous := mlang.Language()
	t.Cleanup(func() { _ = mlang.SetLanguage(previous) })
	for _, tag := range []string{"en", "zh-CN", "ja", "ko", "de", "fr", "ru", "ar"} {
		if err := mlang.SetLanguage(tag); err != nil {
			t.Fatal(err)
		}
		for _, labels := range [][]mlang.Getter{commandLabels[:], linkLabels[:], imageLabels[:], tableLabels[:], {imageRetryLabel, imagePlaceholderLabel, imageFailedLabel, imageLoadingLabel}} {
			seen := map[string]bool{}
			for _, label := range labels {
				value := label()
				if value == "" || seen[value] {
					t.Fatal("missing/duplicate label", tag, value)
				}
				seen[value] = true
			}
		}
	}
	_ = mlang.SetLanguage("zh-CN")
	if commandLabels[commandCopy]() != "复制" || linkLabels[linkEdit]() != "编辑链接" {
		t.Fatal("localized labels mismatch")
	}
}

func TestTableMenuCommandsRespectSelectionAndReadOnly(t *testing.T) {
	w := New()
	if err := w.InsertTable(2, 2); err != nil {
		t.Fatal(err)
	}
	original := w.Document()
	for _, c := range []tableCommand{tableRowBefore, tableRowDelete} {
		if w.canTableCommand(c) {
			t.Fatal("protected header command enabled", c)
		}
		w.runTableCommand(c)
	}
	w.runTableCommand(tableRowAfter)
	if len(w.Document().Children[0].Children) != 3 || !w.canTableCommand(tableRowBefore) {
		t.Fatal("insert row failed")
	}
	w.Undo()
	if !reflect.DeepEqual(original, w.Document()) {
		t.Fatal("table command undo lost structure")
	}
	for _, readonly := range []bool{true, false} {
		w.SetReadOnly(readonly)
		w.SetEnabled(readonly)
		rev := w.Revision()
		for c := tableRowBefore; c <= tableAlignRight; c++ {
			if w.canTableCommand(c) {
				t.Fatal("uneditable table command enabled", c)
			}
			w.runTableCommand(c)
		}
		if w.Revision() != rev {
			t.Fatal("uneditable menu changed history")
		}
	}
	w.SetEnabled(true)
	for _, c := range []tableCommand{tableAlignDefault, tableAlignLeft, tableAlignCenter, tableAlignRight} {
		w.runTableCommand(c)
		if w.Document().Children[0].Alignments[0] != document.Alignment(c-tableAlignDefault) {
			t.Fatal("wrong column alignment")
		}
	}
	cells := w.Document().Children[0].Children[0].Children
	if err := w.SetSelection(document.Selection{Anchor: document.Position{Node: cells[0].ID}, Caret: document.Position{Node: cells[1].ID}}); err != nil {
		t.Fatal(err)
	}
	for c := tableRowBefore; c <= tableAlignRight; c++ {
		if w.canTableCommand(c) {
			t.Fatal("cross-cell selection enabled", c)
		}
	}
}

func TestCodeSelectAllAndExitRespectLocalContext(t *testing.T) {
	w := New()
	doc, err := document.New(document.Node{Text: "Before"}, document.Node{Kind: document.CodeBlock, Info: "go", Text: "Alpha\nBeta\n"}, document.Node{Text: "Tail"})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SetDocument(doc); err != nil {
		t.Fatal(err)
	}
	n := w.Document().Project().Leaves[1].Node
	p := document.Position{Node: n.ID, Offset: 3}
	if err = w.SetSelection(document.Selection{Anchor: p, Caret: p}); err != nil {
		t.Fatal(err)
	}
	w.SelectAll()
	s := w.Selection()
	if s.Anchor.Node != n.ID || s.Caret.Node != n.ID || s.Anchor.Offset != 0 || s.Caret.Offset != len(n.Text) || w.EditingState().CanUndo {
		t.Fatal("code scope", s)
	}
	w.SelectAll()
	s = w.Selection()
	if s.Anchor.Node != n.ID || s.Caret.Node != n.ID {
		t.Fatal("second select all escaped code", s)
	}
	_ = w.SetSelection(document.Selection{Anchor: p, Caret: p})
	w.SelectAll()
	if err = w.InsertText("New"); err != nil {
		t.Fatal(err)
	}
	if w.Text() != "Before\nNew\nTail" {
		t.Fatal("replacement escaped code", w.Text())
	}
	if w.edit(w.model.InsertParagraphAfterCode) != nil || w.Selection().Caret.Node == n.ID {
		t.Fatal("code exit did not move to body")
	}
	if err = w.InsertText("After"); err != nil || w.Text() != "Before\nNew\nAfter\nTail" {
		t.Fatal("code exit changed block", err, w.Text())
	}
}

func TestClearTextFormattingCommandUsesSameKeyboardAndMenuAction(t *testing.T) {
	w := New()
	_ = w.InsertText("Alpha")
	p := w.Document().Project().Leaves[0].Node
	_ = w.SetSelection(document.Selection{Anchor: document.Position{Node: p.ID}, Caret: document.Position{Node: p.ID, Offset: 5}})
	_ = w.Toggle(document.AttrBold)
	op := w.Command(CommandClearTextFormatting)
	count := 0
	op.ConnectActivate(func() { count++ })
	if !w.editingKey(events.KeyEvent{Key: events.KeyBackslash, Modifiers: primaryModifier}) || count != 1 || w.EditingState().Bold != document.MarkOff {
		t.Fatal("key did not clear", count)
	}
	if !w.Undo() || w.EditingState().Bold != document.MarkOn {
		t.Fatal("history")
	}
	op.Activate()
	if count != 2 || w.EditingState().Bold != document.MarkOff {
		t.Fatal("menu did not clear")
	}
}

func TestTableSelectAllDistinguishesCellContentsAndDocument(t *testing.T) {
	w := New()
	_ = w.InsertTable(2, 2)
	_ = w.InsertText("Alpha")
	n := w.Document().Project().Leaves[0].Node
	p := document.Position{Node: n.ID, Offset: 2}
	_ = w.SetSelection(document.Selection{Anchor: p, Caret: p})
	w.SelectAll()
	s := w.Selection()
	if s.Anchor.Node != n.ID || s.Caret.Node != n.ID || s.Anchor.Offset != 0 || s.Caret.Offset != 5 || w.EditingState().TableSelected {
		t.Fatal("cell scope", s)
	}
	w.SelectAll()
	s = w.Selection()
	if s.Anchor.Node == s.Caret.Node || w.EditingState().TableSelected {
		t.Fatal("table contents scope", s)
	}
	if err := w.InsertText(""); err != nil {
		t.Fatal(err)
	}
	if w.Document().Children[0].Kind != document.Table || len(w.Document().Children[0].Children) != 2 {
		t.Fatal("text clear removed grid")
	}
}

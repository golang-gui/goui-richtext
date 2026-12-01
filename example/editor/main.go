package main

import (
	"log"

	"github.com/golang-gui/goui-richtext/document"
	richui "github.com/golang-gui/goui-richtext/ui"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
)

func main() {
	doc, err := document.New(
		document.Node{Kind: document.Heading, Level: 1, Text: "GOUI RichText"},
		document.Node{
			Text:  "Select text and press Ctrl+B or Cmd+B to change its weight.",
			Spans: []document.Span{{Start: 0, End: 11, Bold: true}},
		},
		document.Node{Kind: document.BulletList, Tight: true, Children: []document.Node{
			{Kind: document.ListItem, Children: []document.Node{{Text: "Press Enter to continue a list."}}},
		}},
		document.Node{Kind: document.BulletList, Tight: true, Children: []document.Node{
			{Kind: document.ListItem, Task: document.TaskUnchecked, Children: []document.Node{{Text: "Click the checkbox to complete this task."}}},
		}},
		document.Node{Kind: document.CodeBlock, Info: "go", Text: "fmt.Println(\"Hello, GOUI\")\n"},
	)
	if err != nil {
		log.Fatal(err)
	}

	err = ui.Run("org.golang-gui.goui-richtext.example", func(app ui.App) ui.RootView {
		editor := richui.Editor().Document(&doc).Padding(16).OnError(func(err error) {
			log.Print(err)
		})
		return ui.Root().StyleSheet(modern.FromSettings(app.Settings())).Windows(
			ui.Window("main").Title("GOUI RichText").Size(800, 560).Center(true).
				Content(ui.ScrollView(editor)),
		)
	})
	if err != nil {
		log.Fatal(err)
	}
}

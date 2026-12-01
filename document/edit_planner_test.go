package document

import (
	"reflect"
	"testing"
)

func TestEditPlannerPublishesOneUndoableEdit(t *testing.T) {
	e := editorFor(t, paragraph("first"), paragraph("second"))
	selectLeaf(t, e, 1, 0, 0)
	before, selection := e.Document(), e.Selection()
	pos := Position{Node: before.Children[0].ID, Offset: len("first")}
	wantSelection := Selection{Anchor: pos, Caret: pos}
	e.SetEditPlanner(func(req EditRequest) (*EditPlan, error) {
		if req.Action != EditBackspace || req.Selection != selection {
			t.Fatal("unexpected request", req.Action, req.Selection)
		}
		doc := req.Document()
		doc.Children = append(doc.Children[:1], paragraph("replacement"))
		return &EditPlan{Document: doc, Selection: wantSelection}, nil
	})
	must(t, e.Delete(false))
	after := e.Document()
	if after.Children[1].Text != "replacement" || after.Children[1].ID <= before.Children[1].ID || e.Selection() != wantSelection {
		t.Fatal("edit did not install the new content, identity and selection", after, e.Selection())
	}
	if !e.Undo() || !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.CanUndo() ||
		!e.Redo() || !reflect.DeepEqual(e.Document(), after) || e.Selection() != wantSelection {
		t.Fatal("edit did not use one undo entry with the complete selection")
	}
}

func TestEditPlannerRejectsInvalidSelectionBeforePublishing(t *testing.T) {
	e := editorFor(t, paragraph("first"))
	before, selection, revision := e.Document(), e.Selection(), e.Revision()
	e.SetEditPlanner(func(req EditRequest) (*EditPlan, error) {
		doc := req.Document()
		doc.Children[0].Text = "changed"
		return &EditPlan{Document: doc}, nil
	})
	if err := e.Split(); err == nil {
		t.Fatal("accepted invalid edit selection")
	}
	if !reflect.DeepEqual(e.Document(), before) || e.Selection() != selection || e.Revision() != revision || e.CanUndo() {
		t.Fatal("invalid plan published a change")
	}
}

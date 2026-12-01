package markdown

import "testing"

func TestListSpacingDoesNotSpreadOneGapToOtherItems(t *testing.T) {
	for _, raw := range []string{
		"- Alpha\n\n- Beta\n- Gamma\n",
		"+ Alpha\n\n+ Beta\n+ Gamma\n",
		"* Alpha\n\n* Beta\n* Gamma\n",
		"- [x] Alpha\n\n- [ ] Beta\n- [x] Gamma\n",
		"> - Alpha\n>\n> - Beta\n> - Gamma\n",
		"- Alpha\n\n- Beta\n\n- Gamma\n",
		"- Alpha\n\n  \n- Beta\n",
	} {
		d, err := ParseEditing([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		got, err := ExportEditingCanonical(d)
		if err != nil || got != raw {
			t.Fatalf("local list spacing changed: got %q want %q (%v)", got, raw, err)
		}
		parsed, err := ParseEditing([]byte(got))
		if err != nil || !EditingEquivalent(d, parsed) {
			t.Fatal("spacing changed the document", got, err)
		}
	}
}

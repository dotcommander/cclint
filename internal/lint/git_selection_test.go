package lint

import "testing"

func TestPendingSelectionUsesExplicitOverride(t *testing.T) {
	for _, tt := range []struct {
		name                    string
		override                bool
		selectedType            string
		wantBatch, wantSelected bool
	}{
		{"matching types retain batch", true, "agent", true, false},
		{"override wins mismatch", true, "command", false, true},
		{"failure mismatch is not override", false, "unknown", true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			selected := &LintSummary{Results: []LintResult{{File: "agents/alias.md", Type: tt.selectedType, typeOverride: tt.override}}}
			batch := &LintSummary{Results: []LintResult{{File: "agents/alias.md", Type: "agent"}, {File: "agents/other.md", Type: "agent"}}}
			pending := newPendingSelection(selected, "/project")
			pending.mergeBatch(batch)
			found := false
			for _, r := range batch.Results {
				if r.File == "agents/alias.md" {
					found = true
				}
			}
			if found != tt.wantBatch || (pending.summary() != nil) != tt.wantSelected {
				t.Fatalf("batch=%+v pending=%+v", batch.Results, pending.summary())
			}
		})
	}
}

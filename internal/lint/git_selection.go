package lint

import (
	"path/filepath"
	"slices"
)

// Keep selection order while matching project-relative batch filenames.
type pendingSelection struct {
	files   map[string]LintResult
	ordered []string
}

func newPendingSelection(selected *LintSummary, root string) pendingSelection {
	var pending pendingSelection
	if selected == nil {
		return pending
	}
	pending.files = make(map[string]LintResult, len(selected.Results))
	for _, r := range selected.Results {
		if filepath.IsAbs(r.File) {
			if rel, err := filepath.Rel(root, r.File); err == nil && filepath.IsLocal(rel) {
				r.File = filepath.ToSlash(rel)
			}
		}
		if _, exists := pending.files[r.File]; !exists {
			pending.files[r.File] = r
			pending.ordered = append(pending.ordered, r.File)
		}
	}
	return pending
}

func (p pendingSelection) mergeBatch(batch *LintSummary) {
	if len(p.files) == 0 {
		return
	}
	before := len(batch.Results)
	batch.Results = slices.DeleteFunc(batch.Results, func(r LintResult) bool {
		selected, ok := p.files[r.File]
		if !ok {
			return false
		}
		// An override wins. Otherwise keep the batch's additional cross-file checks.
		if selected.typeOverride && selected.Type != r.Type {
			return true
		}
		delete(p.files, r.File)
		return false
	})
	if len(batch.Results) != before {
		recalculateTotals(batch)
	}
}

func (p pendingSelection) summary() *LintSummary {
	if len(p.files) == 0 {
		return nil
	}
	s := &LintSummary{ComponentType: "selected"}
	for _, file := range p.ordered {
		if r, ok := p.files[file]; ok {
			s.Results = append(s.Results, r)
		}
	}
	recalculateTotals(s)
	return s
}

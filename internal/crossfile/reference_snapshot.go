package crossfile

import (
	"strings"

	"github.com/dotcommander/cclint/internal/discovery"
)

// referenceSnapshot holds only parsed trigger tables, not file contents. It is
// owned by one batch invocation; standalone validators never retain it.
type referenceSnapshot struct {
	root    string
	entries []referenceEntry
	err     error
}

type referenceEntry struct {
	refs     []TriggerRef
	mappings []TriggerMapping
}

// WithReferenceSnapshot returns an invocation-local validator sharing the
// component indexes but not mutable reference-file state with its parent.
// Callers should discard the returned validator after the batch completes.
func (v *CrossFileValidator) WithReferenceSnapshot(root string) *CrossFileValidator {
	batch := *v
	entries, err := v.readReferenceEntries(root)
	batch.referenceSnapshot = &referenceSnapshot{root: root, entries: entries, err: err}
	return &batch
}

func (v *CrossFileValidator) referenceEntries(root string) ([]referenceEntry, error) {
	if v.referenceSnapshot != nil && v.referenceSnapshot.root == root {
		return v.referenceSnapshot.entries, v.referenceSnapshot.err
	}
	return v.readReferenceEntries(root)
}

func (v *CrossFileValidator) readReferenceEntries(root string) ([]referenceEntry, error) {
	var entries []referenceEntry
	err := v.referenceDiscoverer(root).VisitFilesWithRegistry(referenceRegistry(), func(file discovery.File) error {
		if !IsTriggerMap(file.Contents) {
			return nil
		}
		entry := referenceEntry{
			refs:     ParseTriggerTable(file.RelPath, file.Contents),
			mappings: ParseTriggerMappings(file.RelPath, file.Contents),
		}
		// Parsed substrings must not pin the entire transient source.
		for i := range entry.refs {
			entry.refs[i].RefName = strings.Clone(entry.refs[i].RefName)
		}
		for i := range entry.mappings {
			m := &entry.mappings[i]
			m.Keyword, m.Target = strings.Clone(m.Keyword), strings.Clone(m.Target)
		}
		entries = append(entries, entry)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// ReferenceSnapshotError reports an incomplete batch reference scan.
func (v *CrossFileValidator) ReferenceSnapshotError() error {
	if v.referenceSnapshot == nil {
		return nil
	}
	return v.referenceSnapshot.err
}

package crossfile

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
	files, err := v.referenceDiscoverer(root).DiscoverFilesWithRegistry(referenceRegistry())
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		relPath, contents := file.RelPath, file.Contents
		if !IsTriggerMap(contents) {
			continue
		}
		entries = append(entries, referenceEntry{
			refs:     ParseTriggerTable(relPath, contents),
			mappings: ParseTriggerMappings(relPath, contents),
		})
	}
	return entries, nil
}

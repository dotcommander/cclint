package crossfile

import (
	"maps"
	"path"
	"slices"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/dotcommander/cclint/internal/discovery"
)

// ReferencePolicy carries the invocation's discovery policy into reference scans.
// Its zero value excludes descendant symlinks and permits only root-contained paths.
type ReferencePolicy struct {
	Exclude           []string
	FollowSymlinks    bool
	ObserveInput      func(string)
	DeletedReferences map[string]bool
}

// WithReferencePolicy returns a validator with independent reference discovery
// options. Changing policy invalidates any snapshot selected under the old policy.
func (v *CrossFileValidator) WithReferencePolicy(policy ReferencePolicy) *CrossFileValidator {
	configured := *v
	policy.Exclude = slices.Clone(policy.Exclude)
	policy.DeletedReferences = maps.Clone(policy.DeletedReferences)
	configured.referencePolicy = policy
	configured.referenceSnapshot = nil
	return &configured
}

func (v *CrossFileValidator) referenceDiscoverer(root string) *discovery.FileDiscovery {
	return discovery.NewFileDiscovery(root, v.referencePolicy.FollowSymlinks).
		WithExclude(v.referencePolicy.Exclude).WithOmittedPaths(v.referencePolicy.DeletedReferences).
		WithInputObserver(v.referencePolicy.ObserveInput)
}

func referenceRegistry() []discovery.FileTypeEntry {
	return []discovery.FileTypeEntry{{Type: discovery.FileTypeSkill, Patterns: referenceFileGlobs}}
}

// discoverReferenceFiles retains the standalone default-policy selection helper.
func discoverReferenceFiles(root string) []string {
	v := &CrossFileValidator{}
	files, _ := v.referenceDiscoverer(root).DiscoverPathsWithRegistry(referenceRegistry())
	var paths []string
	for _, file := range files {
		paths = append(paths, file.RelPath)
	}
	return paths
}

// observeInput records successful existence lookups as well as content reads.
func (v *CrossFileValidator) observeInput(path string) {
	if v.referencePolicy.ObserveInput != nil {
		v.referencePolicy.ObserveInput(path)
	}
}

// IsSkillReference identifies slash-separated reference inputs without requiring
// a file on disk. The trigger registry covers ordinary layouts. Individual skills
// also check direct references in nested and plugin layouts.
func IsSkillReference(relative string) bool {
	if path.Ext(relative) != ".md" || path.Base(path.Dir(relative)) != "references" {
		return false
	}
	for _, pattern := range referenceFileGlobs {
		if ok, _ := doublestar.Match(pattern, relative); ok {
			return true
		}
	}
	owner := path.Join(path.Dir(path.Dir(relative)), "SKILL.md")
	for _, entry := range discovery.DefaultFileTypes {
		if entry.Type != discovery.FileTypeSkill {
			continue
		}
		for _, pattern := range entry.Patterns {
			if ok, _ := doublestar.Match(pattern, owner); ok {
				return true
			}
		}
	}
	return false
}

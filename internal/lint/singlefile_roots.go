package lint

import (
	"path/filepath"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/project"
)

// Markers take precedence over component-like directory names. Without a
// marker, use the nearest layout that recognizes this file, not a basename
// fallback such as SKILL.md in an unrelated directory.
func findProjectRootForFile(absPath string) (string, error) {
	dir := filepath.Dir(absPath)
	root, found, err := project.LookupProjectRoot(dir)
	if err != nil || found {
		return root, err
	}
	for child := dir; ; child = filepath.Dir(child) {
		parent := filepath.Dir(child)
		if parent == child {
			return dir, nil
		}
		name := filepath.Base(child)
		switch name {
		case "agents", "commands", "skills", "rules", "output-styles":
			if kind, err := discovery.DetectFileType(absPath, parent); err == nil && discovery.Plural(kind) == name {
				return parent, nil
			}
		}
	}
}

// Entries follow result order. Failed requests already use the input path,
// not a project-relative name, so their display base is the working directory.
type selectedRoots struct {
	first string
	mixed bool
	bases []string
}

func (roots *selectedRoots) record(root string) {
	if roots.first == "" {
		roots.first = root
	} else if root != "" && root != roots.first {
		roots.mixed = true
	}
	roots.bases = append(roots.bases, root)
}

func (roots *selectedRoots) recordFailure(root, path string) {
	if root != "" {
		abs, _ := filepath.Abs(root)
		roots.record(abs)
		return
	}
	var inferred string
	if abs, err := filepath.Abs(path); err == nil {
		inferred, _ = findProjectRootForFile(abs)
	}
	roots.record(inferred)
	roots.bases[len(roots.bases)-1] = ""
}

func (roots *selectedRoots) apply(summary *LintSummary) {
	if !roots.mixed {
		summary.ProjectRoot = roots.first
		return
	}
	summary.mixedRoots = true
	summary.ProjectRoot = ""
	for i := range summary.Results {
		result := &summary.Results[i]
		path := result.File
		if !filepath.IsAbs(path) {
			path = filepath.Join(roots.bases[i], path)
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
		}
		result.File = filepath.ToSlash(path)
		for _, issues := range [][]cue.ValidationError{result.Errors, result.Warnings, result.Suggestions} {
			for j := range issues {
				name := issues[j].File
				if name == "" || roots.bases[i] == "" {
					issues[j].File = result.File
				} else if !filepath.IsAbs(name) {
					issues[j].File = filepath.ToSlash(filepath.Join(roots.bases[i], name))
				}
			}
		}
	}
}

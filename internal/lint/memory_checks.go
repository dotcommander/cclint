package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/textutil"
)

const (
	// CombinedMemorySizeWarningKB is the threshold for warning about combined memory size
	CombinedMemorySizeWarningKB = 20
)

// CheckClaudeLocalGitignore checks if CLAUDE.local.md exists and is in .gitignore
func CheckClaudeLocalGitignore(rootPath string) []cue.ValidationError {
	issues, _ := checkClaudeLocalGitignore(rootPath, nil)
	return issues
}

func checkClaudeLocalGitignore(rootPath string, inputs *runInputs) ([]cue.ValidationError, error) {
	var errors []cue.ValidationError

	localMdPath := filepath.Join(rootPath, "CLAUDE.local.md")
	if _, err := os.Stat(localMdPath); os.IsNotExist(err) {
		// CLAUDE.local.md doesn't exist, nothing to check
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	inputs.add(localMdPath)

	// Check if it's in .gitignore
	gitignorePath := filepath.Join(rootPath, ".gitignore")
	if _, err := os.Stat(gitignorePath); os.IsNotExist(err) {
		// No .gitignore exists
		errors = append(errors, cue.ValidationError{
			File:     "CLAUDE.local.md",
			Message:  "CLAUDE.local.md exists but no .gitignore found - this file should not be committed to version control",
			Severity: cue.SeverityWarning,
			Source:   cue.SourceAnthropicDocs,
		})
		return errors, nil
	} else if err != nil {
		return nil, err
	}

	inputs.add(gitignorePath)
	covered, err := readGitignore(gitignorePath, "CLAUDE.local.md")
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", gitignorePath, err)
	}
	if !covered {
		errors = append(errors, cue.ValidationError{
			File:     "CLAUDE.local.md",
			Message:  "CLAUDE.local.md exists but is not in .gitignore - add 'CLAUDE.local.md' to .gitignore to prevent committing personal preferences",
			Severity: cue.SeverityWarning,
			Source:   cue.SourceAnthropicDocs,
		})
	}

	return errors, nil
}

// isInGitignore checks if a filename is covered by any pattern in .gitignore.
// Evaluates each gitignore line as a glob pattern against the filename using
// filepath.Match. Handles negation patterns (!) and leading slash stripping.
func isInGitignore(gitignorePath, filename string) bool {
	matched, _ := readGitignore(gitignorePath, filename)
	return matched
}

func readGitignore(gitignorePath, filename string) (bool, error) {
	data, _, err := discovery.ReadRegularFileBounded(gitignorePath, discovery.MaxComponentFileBytes)
	if err != nil {
		return false, err
	}

	matched := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)

		// Skip comments and empty lines
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Handle negation patterns — un-ignores a previously matched file
		if strings.HasPrefix(line, "!") {
			pattern := strings.TrimPrefix(line, "!")
			pattern = strings.TrimPrefix(pattern, "/")
			if matchGitignorePattern(pattern, filename) {
				matched = false
			}
			continue
		}

		// Strip leading slash (root-anchored patterns)
		pattern := strings.TrimPrefix(line, "/")

		if matchGitignorePattern(pattern, filename) {
			matched = true
		}
	}

	return matched, nil
}

// matchGitignorePattern evaluates a gitignore-style pattern against a filename.
// Supports filepath.Match globs and exact string match as fallback.
func matchGitignorePattern(pattern, filename string) bool {
	// Try filepath.Match (handles *, ?, [])
	if ok, _ := filepath.Match(pattern, filename); ok {
		return true
	}
	// Exact string match (for patterns like "CLAUDE.local.md")
	return pattern == filename
}

// CheckCombinedMemorySize checks if total CLAUDE.md + always-loaded rules size exceeds threshold.
// Rules with paths: frontmatter are conditionally loaded and don't count toward the threshold.
func CheckCombinedMemorySize(_ string, files []discovery.File) []cue.ValidationError {
	var sizes memorySizes
	for _, file := range files {
		sizes.add(file)
	}
	return sizes.issues()
}

// combinedMemoryIssues reuses retained contents and visits only missing types.
func combinedMemoryIssues(fd *discovery.FileDiscovery, files []discovery.File, retained map[discovery.FileType]bool) ([]cue.ValidationError, error) {
	var sizes memorySizes
	for _, file := range files {
		sizes.add(file)
	}
	missing := make(map[discovery.FileType]bool)
	for _, fileType := range []discovery.FileType{discovery.FileTypeContext, discovery.FileTypeRule} {
		if retained != nil && !retained[fileType] {
			missing[fileType] = true
		}
	}
	if len(missing) > 0 {
		if err := fd.VisitFilesOfTypes(missing, func(file discovery.File) error {
			sizes.add(file)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return sizes.issues(), nil
}

type memorySizes struct {
	always, conditional int64
}

func (sizes *memorySizes) add(file discovery.File) {
	switch file.Type {
	case discovery.FileTypeContext:
		sizes.always += int64(len(file.Contents))
	case discovery.FileTypeRule:
		if ruleHasPathsConstraint(file.Contents) {
			sizes.conditional += int64(len(file.Contents))
		} else {
			sizes.always += int64(len(file.Contents))
		}
	}
}

func (sizes memorySizes) issues() []cue.ValidationError {
	threshold := int64(CombinedMemorySizeWarningKB * 1024)
	if sizes.always <= threshold {
		return nil
	}
	return []cue.ValidationError{{
		File:     ".claude/",
		Message:  formatSizeWarning(sizes.always, sizes.conditional, threshold),
		Severity: cue.SeverityWarning,
		Source:   cue.SourceCClintObserve,
	}}
}

// ruleHasPathsConstraint checks if a rule file has paths: frontmatter,
// meaning it's only loaded conditionally when working on matching files.
func ruleHasPathsConstraint(contents string) bool {
	fm, err := textutil.ParseYAMLFrontmatter(contents)
	if err != nil {
		return false
	}
	_, hasPaths := fm.Data["paths"]
	return hasPaths
}

func formatSizeWarning(alwaysLoaded, conditional, threshold int64) string {
	alwaysKB := float64(alwaysLoaded) / 1024
	thresholdKB := float64(threshold) / 1024

	msg := fmt.Sprintf(
		"Always-loaded memory (CLAUDE.md + global rules) is %.1fKB, exceeds %.0fKB threshold. "+
			"Large memory files increase token usage and may slow down Claude Code startup. "+
			"Consider: moving detailed docs to @imports, or adding paths: frontmatter to make rules conditional.",
		alwaysKB, thresholdKB)

	if conditional > 0 {
		conditionalKB := float64(conditional) / 1024
		msg += fmt.Sprintf(" (%.1fKB in conditional rules excluded from threshold)", conditionalKB)
	}

	return msg
}

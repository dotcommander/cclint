package lint

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// ValidateSkillDirectory checks the skill's directory structure per agentskills.io spec.
// This includes scripts/, references/, and assets/ subdirectories.
func ValidateSkillDirectory(skillPath, contents string) []cue.ValidationError {
	return NewSkillLinter().validateSkillDirectory(skillPath, contents)
}

// The same path policy applies to direct checks and the bundled text walk.
// A staged deletion is literal and must not become a glob exclusion.
func (l *SkillLinter) skipSkillPath(path string) bool {
	if l.RootPath == "" || (len(l.Exclude) == 0 && len(l.deletedReferences) == 0) {
		return false
	}
	root, err := filepath.Abs(l.RootPath)
	if err != nil {
		l.reportScanError(path, err)
		return true
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		l.reportScanError(path, err)
		return true
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		l.reportScanError(path, err)
		return true
	}
	if !filepath.IsLocal(rel) {
		return false
	}
	rel = filepath.ToSlash(rel)
	return l.deletedReferences[rel] || discovery.IsExcluded(rel, l.Exclude)
}

func (l *SkillLinter) reportScanError(path string, err error) {
	if err != nil && l.inputs != nil {
		l.inputs.recordFailure(fmt.Errorf("scan skill path %s: %w", path, err))
	}
}

func (l *SkillLinter) validateSkillDirectory(skillPath, contents string) []cue.ValidationError {
	var issues []cue.ValidationError

	skillDir := filepath.Dir(skillPath)

	// Check scripts/ directory
	scriptsDir := filepath.Join(skillDir, "scripts")
	if !l.skipSkillPath(scriptsDir) {
		if stat, err := os.Lstat(scriptsDir); err == nil {
			if stat.IsDir() {
				issues = append(issues, l.validateScriptsDirectory(scriptsDir)...)
			}
		} else if !os.IsNotExist(err) {
			l.reportScanError(scriptsDir, err)
		}
	}

	// Check for absolute paths in markdown links
	issues = append(issues, validateRelativePaths(contents, skillPath)...)

	// Check reference chain depth (markdown links to references that link to other references)
	issues = append(issues, l.validateReferenceDepth(contents, skillDir, skillPath)...)

	return issues
}

var skillScriptExts = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true,
	".py": true, ".python": true,
	".js": true, ".ts": true, ".mjs": true,
	".rb": true, ".pl": true, ".php": true,
}

// validateScriptsDirectory checks scripts for shebangs and basic structure.
func (l *SkillLinter) validateScriptsDirectory(scriptsDir string) []cue.ValidationError {
	var issues []cue.ValidationError

	entries, err := os.ReadDir(scriptsDir)
	l.reportScanError(scriptsDir, err)

	for _, entry := range entries {
		if entry.IsDir() || !entry.Type().IsRegular() {
			continue
		}

		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if !skillScriptExts[ext] && ext != "" {
			continue
		}

		scriptPath := filepath.Join(scriptsDir, entry.Name())
		if l.skipSkillPath(scriptPath) {
			continue
		}
		l.inputs.add(scriptPath)
		relPath := filepath.Join("scripts", entry.Name())

		// Read only the first 2 bytes to check for a shebang without loading large files.
		if header, err := readScriptPrefix(scriptPath); err != nil {
			l.reportScanError(scriptPath, err)
		} else if len(header) > 0 && !bytes.HasPrefix(header, []byte("#!")) {
			issues = append(issues, cue.ValidationError{
				File:     scriptPath,
				Message:  fmt.Sprintf("Script '%s' missing shebang (e.g., #!/usr/bin/env python3)", relPath),
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceAgentSkillsIO,
			})
		}

		// Check for executable permission on Unix-like systems
		info, err := entry.Info()
		if err != nil {
			l.reportScanError(scriptPath, err)
		} else {
			mode := info.Mode()
			if mode&0111 == 0 && skillScriptExts[ext] {
				issues = append(issues, cue.ValidationError{
					File:     scriptPath,
					Message:  fmt.Sprintf("Script '%s' is not executable (chmod +x)", relPath),
					Severity: cue.SeveritySuggestion,
					Source:   cue.SourceAgentSkillsIO,
				})
			}
		}
	}

	return issues
}

func readScriptPrefix(scriptPath string) ([]byte, error) {
	f, err := os.Open(scriptPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular script")
	}
	var buf [2]byte
	n, err := io.ReadFull(f, buf[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	return buf[:n], nil
}

// validateRelativePaths checks for absolute paths in markdown links.
func validateRelativePaths(contents, skillPath string) []cue.ValidationError {
	var issues []cue.ValidationError

	// Match markdown links: [text](path) or [text](path "title")
	linkPattern := regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	matches := linkPattern.FindAllStringSubmatch(contents, -1)

	for _, match := range matches {
		if len(match) < 3 {
			continue
		}
		linkPath := match[2]

		// Skip URLs
		if strings.HasPrefix(linkPath, "http://") || strings.HasPrefix(linkPath, "https://") {
			continue
		}

		// Check for absolute paths
		if strings.HasPrefix(linkPath, "/") || strings.HasPrefix(linkPath, "~") {
			line := findSubstringLine(contents, match[0])
			issues = append(issues, cue.ValidationError{
				File:     skillPath,
				Message:  fmt.Sprintf("Use relative path instead of absolute: '%s'", linkPath),
				Severity: cue.SeverityWarning,
				Source:   cue.SourceAgentSkillsIO,
				Line:     line,
			})
		}
	}

	return issues
}

// validateReferenceDepth checks for nested reference chains >1 level deep.
func (l *SkillLinter) validateReferenceDepth(contents string, skillDir, skillPath string) []cue.ValidationError {
	var issues []cue.ValidationError

	// Extract markdown links to local files
	linkPattern := regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	matches := linkPattern.FindAllStringSubmatch(contents, -1)

	for _, match := range matches {
		if len(match) < 3 {
			continue
		}
		linkPath := match[2]

		if !isLocalReferenceLink(linkPath) {
			continue
		}

		// Check if it's a reference to references/ directory
		if !strings.Contains(linkPath, "references/") {
			continue
		}

		// Check for nested references in the linked file
		if nestedIssues := l.checkNestedReferences(linkPath, skillDir, skillPath, linkPattern); len(nestedIssues) > 0 {
			issues = append(issues, nestedIssues...)
		}
	}

	return issues
}

// isLocalReferenceLink checks if a link is a local reference (not URL or anchor).
func isLocalReferenceLink(linkPath string) bool {
	return !strings.HasPrefix(linkPath, "http") && !strings.HasPrefix(linkPath, "#")
}

// isSubdirIndexFile returns true if linkPath points to a file inside a subdirectory
// of references/ (e.g. references/work-tasks/work-tasks.md). Such files are
// subdirectory index files whose own links are co-located siblings, not chains.
func isSubdirIndexFile(linkPath string) bool {
	// Normalize to forward slashes for consistent splitting
	normalized := filepath.ToSlash(linkPath)
	// Strip leading references/ prefix
	after, found := strings.CutPrefix(normalized, "references/")
	if !found {
		return false
	}
	// If there is still a "/" in the remainder, the file lives in a subdir
	return strings.Contains(after, "/")
}

// checkNestedReferences checks if a referenced file contains links to other references/.
// Returns validation errors for each nested reference chain found.
func (l *SkillLinter) checkNestedReferences(linkPath, skillDir, skillPath string, linkPattern *regexp.Regexp) []cue.ValidationError {
	var issues []cue.ValidationError

	// Files inside references/<subdir>/ are subdirectory index files. Their own
	// links are co-located siblings and should not be flagged as reference chains.
	if isSubdirIndexFile(linkPath) {
		return issues
	}

	// Reject links that escape skillDir lexically or via symlinks.
	if filepath.IsAbs(linkPath) {
		return issues
	}
	cleanLink := filepath.Clean(filepath.FromSlash(linkPath))
	if !filepath.IsLocal(cleanLink) {
		return issues
	}
	fullPath := filepath.Join(skillDir, cleanLink)
	if l.skipSkillPath(fullPath) {
		return issues
	}
	current := skillDir
	for _, part := range strings.Split(cleanLink, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if current != fullPath && l.skipSkillPath(current) {
			return issues
		}
		info, err := os.Lstat(current)
		if err != nil {
			if !os.IsNotExist(err) {
				l.reportScanError(current, err)
			}
			return issues
		}
		if info.Mode()&os.ModeSymlink != 0 || (current == fullPath && !info.Mode().IsRegular()) {
			return issues
		}
	}

	l.inputs.add(fullPath)
	refContent, _, err := discovery.ReadRegularFileBounded(fullPath, discovery.MaxComponentFileBytes)
	if err != nil {
		l.reportScanError(fullPath, err)
		return issues
	}

	// Check for nested references/
	nestedMatches := linkPattern.FindAllStringSubmatch(string(refContent), -1)
	for _, nested := range nestedMatches {
		if len(nested) < 3 {
			continue
		}
		nestedPath := nested[2]

		if !isLocalReferenceLink(nestedPath) {
			continue
		}

		// Check if it links to another references/ file
		if hasNestedReferenceLink(nestedPath) {
			issues = append(issues, cue.ValidationError{
				File:     skillPath,
				Message:  fmt.Sprintf("Reference chain detected: SKILL.md → %s → %s (keep references 1 level deep)", linkPath, nestedPath),
				Severity: cue.SeveritySuggestion,
				Source:   cue.SourceAgentSkillsIO,
			})
			break // Only report once per referenced file
		}
	}

	return issues
}

// hasNestedReferenceLink checks if a link path indicates a nested reference.
// Only flags actual cross-directory reference chains (links into references/ subdirs),
// not co-located .md files in the same directory.
func hasNestedReferenceLink(nestedPath string) bool {
	return strings.Contains(nestedPath, "references/")
}

// findSubstringLine finds the line number of a substring in content.
func findSubstringLine(content, substr string) int {
	idx := strings.Index(content, substr)
	if idx == -1 {
		return 0
	}
	return strings.Count(content[:idx], "\n") + 1
}

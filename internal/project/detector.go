package project

import (
	"os"
	"path/filepath"
)

// FindProjectRoot returns the nearest project root or the absolute start path
// when no marker exists.
func FindProjectRoot(startPath string) (string, error) {
	root, _, err := LookupProjectRoot(startPath)
	return root, err
}

// LookupProjectRoot distinguishes a marker in the starting directory from the
// fallback to that same directory. An unreadable marker is not a missing one.
func LookupProjectRoot(startPath string) (root string, found bool, err error) {
	start, err := filepath.Abs(startPath)
	if err != nil {
		return "", false, err
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		found, err := isProjectRoot(dir)
		if err != nil {
			return "", false, err
		}
		if found {
			return dir, true, nil
		}
		if filepath.Dir(dir) == dir {
			return start, false, nil
		}
	}
}

// Test all markers at each level so a nested plugin takes precedence over
// the enclosing repository.
func isProjectRoot(path string) (bool, error) {
	for _, marker := range []string{".claude-plugin/plugin.json", ".git", ".claude", "package.json", "go.mod"} {
		if _, err := os.Stat(filepath.Join(path, marker)); err == nil {
			return true, nil
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return false, nil
}

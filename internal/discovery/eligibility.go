package discovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AllowsPath applies exclusions and symlink policy, suppressing inspection errors.
func (fd *FileDiscovery) AllowsPath(relative string) bool {
	ok, _ := fd.CheckPath(relative)
	return ok
}

// CheckPath applies exclusions and symlink containment, reporting inspection errors.
func (fd *FileDiscovery) CheckPath(relative string) (bool, error) {
	if !filepath.IsLocal(relative) {
		return false, nil
	}
	relative = filepath.ToSlash(filepath.Clean(relative))
	if fd.omitted[relative] || IsExcluded(relative, fd.exclude) {
		return false, nil
	}
	root, err := filepath.Abs(fd.rootPath)
	if err != nil {
		return false, fmt.Errorf("inspect discovery root %s: %w", fd.rootPath, err)
	}
	path := filepath.Join(root, filepath.FromSlash(relative))
	if relative != "." {
		current := root
		for _, part := range strings.Split(filepath.FromSlash(relative), string(filepath.Separator)) {
			current = filepath.Join(current, part)
			info, err := os.Lstat(current)
			if err != nil {
				return false, fmt.Errorf("inspect %s: %w", current, err)
			}
			if info.Mode()&os.ModeSymlink != 0 && !fd.followSymlinks {
				return false, nil
			}
		}
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, fmt.Errorf("resolve %s: %w", root, err)
	}
	canonicalPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, fmt.Errorf("resolve %s: %w", path, err)
	}
	rel, err := filepath.Rel(canonicalRoot, canonicalPath)
	if err != nil {
		return false, fmt.Errorf("compare %s: %w", path, err)
	}
	return !outsideRoot(rel) && !fd.omitted[filepath.ToSlash(rel)] && !IsExcluded(filepath.ToSlash(rel), fd.exclude), nil
}

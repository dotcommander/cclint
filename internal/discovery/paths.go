package discovery

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// DiscoverPathsWithRegistry finds files without loading their contents. It uses
// the same registry order, exclusions and symlink policy as full discovery.
// Access and descriptor inspection failures are returned to the caller.
func (fd *FileDiscovery) DiscoverPathsWithRegistry(registry []FileTypeEntry) ([]File, error) {
	return fd.discoverWithRegistry(registry, false)
}

// DiscoverPathsOfTypes scans selected types in canonical registry order,
// returning metadata only. Full lint discovery still loads Contents.
func (fd *FileDiscovery) DiscoverPathsOfTypes(types map[FileType]bool) ([]File, error) {
	registry := make([]FileTypeEntry, 0, len(types))
	for _, entry := range DefaultFileTypes {
		if types[entry.Type] {
			registry = append(registry, entry)
		}
	}
	return fd.DiscoverPathsWithRegistry(registry)
}

// DiscoverPaths scans all default types without reading file contents.
func (fd *FileDiscovery) DiscoverPaths() ([]File, error) {
	return fd.DiscoverPathsWithRegistry(DefaultFileTypes)
}

func (fd *FileDiscovery) discoverWithRegistry(registry []FileTypeEntry, loadContents bool) ([]File, error) {
	// Reusing a discoverer for an independent snapshot starts a new budget.
	if loadContents && fd.budget == nil {
		scoped := *fd
		fd = scoped.WithSourceBudget(nil)
	}
	var files []File

	for _, ftc := range registry {
		discovered, err := fd.findFilesByPatternMode(ftc.Patterns, ftc.Type, loadContents)
		if err != nil {
			return nil, fmt.Errorf("error discovering %s files: %w", ftc.Type.String(), err)
		}
		files = append(files, discovered...)
	}

	return files, nil
}

func (fd *FileDiscovery) findFilesByPatternMode(patterns []string, fileType FileType, loadContents bool) ([]File, error) {
	var files []File

	canonicalRoot, err := filepath.EvalSymlinks(fd.rootPath)
	if err != nil {
		return nil, fmt.Errorf("cannot resolve discovery root %s: %w", fd.rootPath, err)
	}
	info, err := os.Stat(canonicalRoot)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("discovery root is not an accessible directory: %s", fd.rootPath)
	}
	for _, pattern := range patterns {
		if fd.followSymlinks {
			matches, err := fd.boundedFollowWalkMode(pattern, canonicalRoot, info, fileType, loadContents)
			if err != nil {
				return nil, err
			}
			files = append(files, matches...)
			continue
		}
		if strings.HasPrefix(pattern, "**/") {
			// A **-leading glob full-walks the root; bound it. All default
			// registry patterns are literal-prefixed, so this guard only
			// protects future registry entries from unbounded walks.
			matches, err := fd.boundedStarWalkMode(pattern, fileType, loadContents)
			if err != nil {
				return nil, err
			}
			files = append(files, matches...)
			continue
		}
		// Use doublestar for glob matching with ** patterns
		matches, err := doublestar.Glob(excludedFS{FS: os.DirFS(fd.rootPath), patterns: fd.exclude}, pattern, doublestar.WithNoFollow(), doublestar.WithFailOnIOErrors())
		if err != nil {
			return nil, fmt.Errorf("error evaluating pattern %s: %w", pattern, err)
		}

		for _, match := range matches {
			f, ok, err := fd.processMatchMode(match, fileType, loadContents)
			if err != nil {
				return nil, err
			}
			if ok {
				files = append(files, f)
			}
		}
	}

	return files, nil
}

func (fd *FileDiscovery) boundedStarWalkMode(pattern string, fileType FileType, loadContents bool) ([]File, error) {
	var files []File
	err := fs.WalkDir(os.DirFS(fd.rootPath), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walk %s: %w", filepath.Join(fd.rootPath, p), err)
		}
		if IsExcluded(p, fd.exclude) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if pruneDirNames[d.Name()] || pathDepth(p) >= maxWalkDepth {
				return fs.SkipDir
			}
			return nil
		}
		if ok, matchErr := doublestar.Match(pattern, p); matchErr == nil && ok {
			f, found, err := fd.processMatchMode(p, fileType, loadContents)
			if err != nil {
				return err
			}
			if found {
				files = append(files, f)
			}
		}
		return nil
	})
	return files, err
}

func (fd *FileDiscovery) boundedFollowWalkMode(pattern, canonicalRoot string, rootInfo os.FileInfo, fileType FileType, loadContents bool) ([]File, error) {
	var files []File
	var walk func(dirPath, relDir string, depth int, ancestors []os.FileInfo) error
	walk = func(dirPath, relDir string, depth int, ancestors []os.FileInfo) error {
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return fmt.Errorf("read directory %s: %w", dirPath, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			relPath := name
			if relDir != "" {
				relPath = relDir + "/" + name
			}
			fullPath := filepath.Join(dirPath, name)
			if !patternMayContain(pattern, relPath) {
				continue
			}
			if fd.omitted[relPath] || IsExcluded(relPath, fd.exclude) {
				continue
			}
			linfo, err := os.Lstat(fullPath)
			if err != nil {
				return fmt.Errorf("inspect %s: %w", fullPath, err)
			}

			isDir := linfo.IsDir()
			dirInfo := linfo
			if linfo.Mode()&os.ModeSymlink != 0 {
				resolved, evalErr := filepath.EvalSymlinks(fullPath)
				if os.IsNotExist(evalErr) {
					continue // Broken links do not select a component.
				}
				if evalErr != nil {
					return fmt.Errorf("resolve %s: %w", fullPath, evalErr)
				}
				sinfo, statErr := os.Stat(resolved)
				if statErr != nil {
					return fmt.Errorf("inspect symlink %s: %w", fullPath, statErr)
				}
				cRel, relErr := filepath.Rel(canonicalRoot, resolved)
				if relErr != nil || outsideRoot(cRel) || IsExcluded(filepath.ToSlash(cRel), fd.exclude) {
					continue
				}
				isDir = sinfo.IsDir()
				dirInfo = sinfo
			}

			if isDir {
				if pruneDirNames[name] || depth+1 >= maxWalkDepth {
					continue
				}
				if hasSameFileAncestor(ancestors, dirInfo) {
					continue
				}
				if err := walk(fullPath, relPath, depth+1, append(ancestors, dirInfo)); err != nil {
					return err
				}
				continue
			}

			if ok, matchErr := doublestar.Match(pattern, relPath); matchErr == nil && ok {
				f, found, err := fd.processMatchMode(relPath, fileType, loadContents)
				if err != nil {
					return err
				}
				if found {
					files = append(files, f)
				}
			}
		}
		return nil
	}
	if err := walk(fd.rootPath, "", 0, []os.FileInfo{rootInfo}); err != nil {
		return nil, err
	}
	return files, nil
}

// patternMayContain reports whether a path is a complete match or a directory
// prefix that could contain a match. A ** segment consumes any number of path
// segments; other segments use doublestar's ordinary segment matcher.
func patternMayContain(pattern, relPath string) bool {
	patternParts := strings.Split(pattern, "/")
	pathParts := strings.Split(relPath, "/")
	type state struct{ pattern, path int }
	seen := make(map[state]bool)
	var match func(int, int) bool
	match = func(i, j int) bool {
		key := state{i, j}
		if seen[key] {
			return false
		}
		seen[key] = true
		if j == len(pathParts) {
			return true
		}
		if i == len(patternParts) {
			return false
		}
		if patternParts[i] == "**" {
			return match(i+1, j) || match(i, j+1)
		}
		ok, err := doublestar.Match(patternParts[i], pathParts[j])
		return err == nil && ok && match(i+1, j+1)
	}
	return match(0, 0)
}

// InspectPath applies the discovery policy and checks a component descriptor
// without retaining its contents. The returned file has an unknown type.
func (fd *FileDiscovery) InspectPath(relative string) (File, bool, error) {
	return fd.processMatchMode(relative, FileTypeUnknown, false)
}

func hasSameFileAncestor(ancestors []os.FileInfo, candidate os.FileInfo) bool {
	for _, anc := range ancestors {
		if os.SameFile(anc, candidate) {
			return true
		}
	}
	return false
}

func (fd *FileDiscovery) processMatchMode(match string, fileType FileType, loadContents bool) (File, bool, error) {
	allowed, err := fd.CheckPath(match)
	if err != nil {
		return File{}, false, err
	}
	if !allowed {
		return File{}, false, nil
	}
	fullPath := filepath.Join(fd.rootPath, match)
	preInfo, err := os.Stat(fullPath)
	if err != nil {
		return File{}, false, fmt.Errorf("inspect %s: %w", fullPath, err)
	}
	if preInfo.IsDir() {
		return File{}, false, nil
	}
	if !preInfo.Mode().IsRegular() {
		return File{}, false, fmt.Errorf("%w: %s", ErrNonRegularFile, fullPath)
	}
	if fd.inputObserver != nil {
		fd.inputObserver(fullPath)
	}
	var info os.FileInfo
	var contents string
	if loadContents {
		data, statInfo, err := ReadRegularFileBounded(fullPath, MaxComponentFileBytes)
		if err != nil {
			return File{}, false, fmt.Errorf("read %s: %w", fullPath, err)
		}
		if fd.budget != nil {
			if err := fd.budget.Retain(fullPath, int64(len(data))); err != nil {
				return File{}, false, err
			}
		}
		info, contents = statInfo, string(data)
	} else {
		file, err := os.Open(fullPath)
		if err != nil {
			return File{}, false, fmt.Errorf("open %s: %w", fullPath, err)
		}
		statInfo, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil {
			return File{}, false, fmt.Errorf("inspect open file %s: %w", fullPath, statErr)
		}
		if closeErr != nil {
			return File{}, false, fmt.Errorf("close %s: %w", fullPath, closeErr)
		}
		if !statInfo.Mode().IsRegular() {
			return File{}, false, fmt.Errorf("%w: %s", ErrNonRegularFile, fullPath)
		}
		if statInfo.Size() > MaxComponentFileBytes {
			return File{}, false, fmt.Errorf("%w: %s (%d bytes > %d)", ErrFileTooLarge, fullPath, statInfo.Size(), MaxComponentFileBytes)
		}
		info = statInfo
	}
	return File{Path: fullPath, RelPath: match, Size: info.Size(), Type: fileType, Contents: contents}, true, nil
}

// excludedFS hides policy-excluded paths before glob traversal can open them.
type excludedFS struct {
	fs.FS
	patterns []string
}

// Stat must not fall back to fs.Open. Literal registry entries can be FIFOs.
func (e excludedFS) Stat(name string) (fs.FileInfo, error) {
	if IsExcluded(name, e.patterns) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return fs.Stat(e.FS, name)
}

func (e excludedFS) Open(name string) (fs.File, error) {
	if IsExcluded(name, e.patterns) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return e.FS.Open(name)
}

func (e excludedFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if IsExcluded(name, e.patterns) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	entries, err := fs.ReadDir(e.FS, name)
	if err != nil {
		return nil, err
	}
	filtered := entries[:0]
	for _, entry := range entries {
		if !IsExcluded(path.Join(name, entry.Name()), e.patterns) {
			filtered = append(filtered, entry)
		}
	}
	return filtered, nil
}

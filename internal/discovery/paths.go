package discovery

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// DiscoverPathsWithRegistry finds files without loading their contents. It uses
// the same registry order, exclusions and symlink policy as full discovery.
// Files that cannot be opened are omitted, as in full discovery. Failures
// encountered only while reading contents remain the consumer's responsibility.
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
		matches, err := doublestar.Glob(os.DirFS(fd.rootPath), pattern, doublestar.WithNoFollow())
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
			return nil // skip unreadable entries, keep walking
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
			return nil // skip unreadable entries, keep walking
		}
		for _, entry := range entries {
			name := entry.Name()
			relPath := name
			if relDir != "" {
				relPath = relDir + "/" + name
			}
			fullPath := filepath.Join(dirPath, name)
			linfo, err := os.Lstat(fullPath)
			if err != nil {
				continue
			}

			isDir := linfo.IsDir()
			dirInfo := linfo
			if linfo.Mode()&os.ModeSymlink != 0 {
				resolved, evalErr := filepath.EvalSymlinks(fullPath)
				if evalErr != nil {
					continue
				}
				sinfo, statErr := os.Stat(resolved)
				if statErr != nil {
					continue
				}
				cRel, relErr := filepath.Rel(canonicalRoot, resolved)
				if relErr != nil || outsideRoot(cRel) || IsExcluded(filepath.ToSlash(cRel), fd.exclude) {
					continue
				}
				isDir = sinfo.IsDir()
				dirInfo = sinfo
			}

			if isDir {
				if pruneDirNames[name] || depth+1 >= maxWalkDepth || IsExcluded(relPath, fd.exclude) {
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

func hasSameFileAncestor(ancestors []os.FileInfo, candidate os.FileInfo) bool {
	for _, anc := range ancestors {
		if os.SameFile(anc, candidate) {
			return true
		}
	}
	return false
}

func (fd *FileDiscovery) processMatchMode(match string, fileType FileType, loadContents bool) (File, bool, error) {
	if !fd.AllowsPath(match) {
		return File{}, false, nil
	}
	fullPath := filepath.Join(fd.rootPath, match)

	var (
		info     os.FileInfo
		contents string
	)
	if loadContents {
		if preInfo, err := os.Stat(fullPath); err != nil || preInfo.IsDir() {
			return File{}, false, nil
		}
		data, statInfo, err := ReadRegularFileBounded(fullPath, MaxComponentFileBytes)
		if err != nil {
			if errors.Is(err, ErrNonRegularFile) || errors.Is(err, ErrFileTooLarge) {
				return File{}, false, err
			}
			return File{}, false, nil
		}
		info = statInfo
		contents = string(data)
	} else {
		// Check regularity before Open so pre-existing FIFOs never block.
		preInfo, err := os.Stat(fullPath)
		if err != nil || preInfo.IsDir() {
			return File{}, false, nil
		}
		if !preInfo.Mode().IsRegular() {
			return File{}, false, fmt.Errorf("%w: %s", ErrNonRegularFile, fullPath)
		}
		// Preserve discovery omission for files that cannot be opened, without
		// loading their contents merely to select them for formatting.
		file, err := os.Open(fullPath)
		if err != nil {
			return File{}, false, nil
		}
		statInfo, statErr := file.Stat()
		_ = file.Close()
		if statErr != nil || statInfo.IsDir() {
			return File{}, false, nil
		}
		if !statInfo.Mode().IsRegular() {
			return File{}, false, fmt.Errorf("%w: %s", ErrNonRegularFile, fullPath)
		}
		info = statInfo
	}

	relPath := match
	return File{
		Path:     fullPath,
		RelPath:  relPath,
		Size:     info.Size(),
		Type:     fileType,
		Contents: contents,
	}, true, nil
}

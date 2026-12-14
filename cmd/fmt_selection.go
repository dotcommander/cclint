package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alecthomas/kong"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/format"
)

// collectFilesToFormat determines which files to format based on args and flags.
func collectFilesToFormat(cmd *fmtCommand, rootPath, selectionRoot string, exclude []string) ([]string, error) {
	return collectFilesToFormatWithPolicy(cmd, rootPath, selectionRoot, exclude, false)
}

func collectFilesToFormatWithPolicy(cmd *fmtCommand, rootPath, selectionRoot string, exclude []string, followSymlinks bool) ([]string, error) {
	// 1. Explicit --file flag
	if len(cmd.Files) > 0 {
		// Preserve --file's historical cwd/tilde expansion without allowing
		// Kong's path mapper to anchor root-relative flags before config loads.
		if selectionRoot == "" {
			selectionRoot = "."
		}
		paths := make([]string, len(cmd.Files))
		for i, path := range cmd.Files {
			if strings.HasPrefix(path, "~/") {
				path = kong.ExpandPath(path)
			}
			paths[i] = path
		}
		return resolveFmtSelectionPaths(paths, selectionRoot)
	}

	// 2. Check args for file paths
	var pathArgs []string
	var componentTypeArgs []string

	for _, arg := range cmd.Args {
		if format.CanFormatComponent(arg) {
			componentTypeArgs = append(componentTypeArgs, arg)
			continue
		}

		// Otherwise treat as file/directory path
		pathArgs = append(pathArgs, arg)
	}

	// 3. If we have path args, use them
	if len(pathArgs) > 0 {
		paths, err := resolveFmtSelectionPaths(pathArgs, selectionRoot)
		if err != nil {
			return nil, err
		}
		resolved, err := resolvePathArgsWithPolicy(paths, rootPath, exclude, followSymlinks)
		if err != nil {
			return nil, err
		}
		return resolved, nil
	}

	// 4. Discovery-based selection honors the exclude config, matching lint
	// discovery (explicit --file/arg selections are deliberate and stay
	// unfiltered). A --type filter narrows discovery to one supported component
	// type so the later per-file force cannot apply its fields to unrelated
	// discovered components; positional component types must agree with it
	// after alias normalization or selection fails before any formatting.
	if len(componentTypeArgs) > 0 || cmd.Type != "" {
		requestedTypes := componentTypeArgs
		if cmd.Type != "" {
			targetType, err := parseFormattableType(cmd.Type)
			if err != nil {
				return nil, err
			}
			for _, componentType := range componentTypeArgs {
				// Positional types passed CanFormatComponent above.
				positionalType, _ := discovery.ParseFileType(componentType)
				if positionalType != targetType {
					return nil, fmt.Errorf(
						"component type %s conflicts with --type %s", componentType, cmd.Type)
				}
			}
			requestedTypes = []string{cmd.Type}
		}
		return discoverFilesByType(rootPath, exclude, followSymlinks, requestedTypes...)
	}

	// 5. No args: discover all component files
	return discoverAllFiles(rootPath, exclude, followSymlinks)
}

// resolveFmtSelectionPaths applies only an explicit project root to selections.
// Absolute results prevent later validation from interpreting them against cwd.
func resolveFmtSelectionPaths(paths []string, rootPath string) ([]string, error) {
	if rootPath == "" {
		return paths, nil
	}
	resolved := make([]string, 0, len(paths))
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			absolutePath, err := filepath.Abs(filepath.Join(rootPath, path))
			if err != nil {
				return nil, fmt.Errorf("cannot resolve %s: %w", path, err)
			}
			path = absolutePath
		}
		resolved = append(resolved, path)
	}
	return resolved, nil
}

// resolvePathArgs expands a list of file/directory paths into individual file paths.
func resolvePathArgs(paths []string) ([]string, error) {
	return resolvePathArgsWithPolicy(paths, "", nil, false)
}

func resolvePathArgsWithPolicy(paths []string, rootPath string, exclude []string, followSymlinks bool) ([]string, error) {
	var files []string
	for _, path := range paths {
		// Stat the lexically-resolved absolute path so cwd-relative paths with
		// ".." segments survive symlinked-cwd divergence (see expandDirectoriesAtRoot).
		absolutePath, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve %s: %w", path, err)
		}
		info, err := os.Stat(absolutePath)
		if err != nil {
			return nil, fmt.Errorf("cannot access %s: %w", path, err)
		}

		if !info.IsDir() {
			files = append(files, path)
			continue
		}

		dirFiles, err := discoverFilesInDirWithPolicy(absolutePath, rootPath, exclude, followSymlinks)
		if err != nil {
			return nil, err
		}
		files = append(files, dirFiles...)
	}
	return files, nil
}

// discoverFilesInDir finds all .md files in a directory.
func discoverFilesInDir(dirPath string) ([]string, error) {
	return discoverFilesInDirWithPolicy(dirPath, "", nil, false)
}

func discoverFilesInDirWithPolicy(dirPath, rootPath string, exclude []string, followSymlinks bool) ([]string, error) {
	boundaryRoot := dirPath
	if rootPath != "" {
		if absRoot, err := filepath.Abs(rootPath); err == nil {
			if rel, relErr := filepath.Rel(absRoot, dirPath); relErr == nil && filepath.IsLocal(rel) {
				boundaryRoot = absRoot
			}
		}
	}
	selector := discovery.NewFileDiscovery(boundaryRoot, followSymlinks).WithExclude(exclude)

	var files []string
	err := filepath.WalkDir(dirPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(boundaryRoot, path)
		inBoundary := relErr == nil && filepath.IsLocal(rel)
		if d.IsDir() {
			if path != dirPath && strings.HasPrefix(d.Name(), ".") && d.Name() != ".claude" && d.Name() != ".claude-plugin" {
				return filepath.SkipDir
			}
			if path != dirPath && (d.Name() == "node_modules" || d.Name() == "vendor") {
				return filepath.SkipDir
			}
			if inBoundary && len(exclude) > 0 && discovery.IsExcluded(filepath.ToSlash(rel), exclude) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(path), ".md") {
			return nil
		}
		if !followSymlinks && !d.Type().IsRegular() {
			return nil
		}
		if !inBoundary || !selector.AllowsPath(filepath.ToSlash(rel)) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files, err
}

func parseFormattableType(name string) (discovery.FileType, error) {
	fileType, err := discovery.ParseFileType(name)
	if err != nil || !format.CanFormatComponent(name) {
		return discovery.FileTypeUnknown, fmt.Errorf("unknown component type: %s", name)
	}
	return fileType, nil
}

// discoverFilesByType selects requested component types in one discovery pass.
func discoverFilesByType(rootPath string, exclude []string, followSymlinks bool, componentTypes ...string) ([]string, error) {
	targetTypes := make(map[discovery.FileType]bool, len(componentTypes))
	for _, componentType := range componentTypes {
		targetType, err := parseFormattableType(componentType)
		if err != nil {
			return nil, err
		}
		targetTypes[targetType] = true
	}

	discoverer := discovery.NewFileDiscovery(rootPath, followSymlinks).WithExclude(exclude)
	allFiles, err := discoverer.DiscoverPathsOfTypes(targetTypes)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, f := range allFiles {
		if targetTypes[f.Type] {
			files = append(files, f.Path)
		}
	}

	return files, nil
}

// discoverAllFiles discovers all component files.
func discoverAllFiles(rootPath string, exclude []string, followSymlinks bool) ([]string, error) {
	discoverer := discovery.NewFileDiscovery(rootPath, followSymlinks).WithExclude(exclude)
	allFiles, err := discoverer.DiscoverPaths()
	if err != nil {
		return nil, err
	}

	var files []string
	for _, f := range allFiles {
		// Only format markdown files
		if strings.HasSuffix(strings.ToLower(f.Path), ".md") {
			files = append(files, f.Path)
		}
	}

	return files, nil
}

package discovery

import "fmt"

// DiscoverFilesOfTypes scans only selected types, in canonical registry order.
// Callers needing cross-type context should continue to use DiscoverFiles.
func (fd *FileDiscovery) DiscoverFilesOfTypes(types map[FileType]bool) ([]File, error) {
	registry := make([]FileTypeEntry, 0, len(types))
	for _, entry := range DefaultFileTypes {
		if types[entry.Type] {
			registry = append(registry, entry)
		}
	}
	return fd.DiscoverFilesWithRegistry(registry)
}

// VisitFilesOfTypes reads each selected file in registry order without retaining
// or charging its contents. The visitor must not retain Contents itself.
func (fd *FileDiscovery) VisitFilesOfTypes(types map[FileType]bool, visit func(File) error) error {
	registry := make([]FileTypeEntry, 0, len(types))
	for _, entry := range DefaultFileTypes {
		if types[entry.Type] {
			registry = append(registry, entry)
		}
	}
	return fd.VisitFilesWithRegistry(registry, visit)
}

// VisitFilesWithRegistry visits transient component bodies in registry order.
func (fd *FileDiscovery) VisitFilesWithRegistry(registry []FileTypeEntry, visit func(File) error) error {
	files, err := fd.DiscoverPathsWithRegistry(registry)
	if err != nil {
		return err
	}
	for _, file := range files {
		data, info, err := ReadRegularFileBounded(file.Path, MaxComponentFileBytes)
		if err != nil {
			return fmt.Errorf("read %s: %w", file.Path, err)
		}
		file.Size, file.Contents = info.Size(), string(data)
		if err := visit(file); err != nil {
			return err
		}
	}
	return nil
}

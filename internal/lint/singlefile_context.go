package lint

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// NewSingleFileLinterContext creates a context for linting a single file.
//
// This function performs comprehensive path validation and type detection:
//   - Resolves absolute path
//   - Validates file exists and is readable
//   - Detects project root
//   - Determines component type from path
//   - Reads file contents
//
// Parameters:
//   - filePath: Path to the file (absolute or relative)
//   - rootPath: Project root (empty to auto-detect)
//   - typeOverride: Force component type (empty to auto-detect)
//   - quiet: Suppress non-essential output
//   - verbose: Enable verbose output
//
// Returns an error with actionable message for any validation failure.
func NewSingleFileLinterContext(filePath, rootPath, typeOverride string, quiet, verbose bool) (*SingleFileLinterContext, error) {
	return newSingleFileLinterContext(SingleFileRequest{
		FilePath:     filePath,
		RootPath:     rootPath,
		TypeOverride: typeOverride,
		Quiet:        quiet,
		Verbose:      verbose,
	})
}

func newSingleFileLinterContext(req SingleFileRequest) (*SingleFileLinterContext, error) {
	// Validate file path (checks existence, not dir, not binary, etc.)
	//
	// Resolve a relative file path against an explicitly-set --root (default is ""),
	// so `cclint --root /DIR ./file.md` finds the file under /DIR, not cwd.
	filePath := req.FilePath
	if req.RootPath != "" && !filepath.IsAbs(filePath) {
		filePath = filepath.Join(req.RootPath, filePath)
	}
	logicalPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("invalid path %q: %w", filePath, err)
	}
	if req.invocation != nil {
		req.invocation.inputs.add(logicalPath)
	}
	absPath, err := discovery.ValidateFilePath(filePath)
	if err != nil {
		return nil, err
	}
	if req.invocation != nil {
		req.invocation.inputs.add(absPath)
	}

	// Find project root if not provided
	rootPath := req.RootPath
	if rootPath == "" {
		rootPath, err = findProjectRootForFile(absPath)
		if err != nil {
			return nil, fmt.Errorf("cannot determine project root: %w", err)
		}
	} else {
		// Resolve provided root to absolute
		rootPath, err = filepath.Abs(rootPath)
		if err != nil {
			return nil, fmt.Errorf("invalid root path: %w", err)
		}
	}

	identityPath := absPath
	if req.gitSelection {
		rel, relErr := filepath.Rel(rootPath, logicalPath)
		if relErr != nil || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("selected path outside project root: %s", logicalPath)
		}
		allowed, checkErr := discovery.NewFileDiscovery(rootPath, req.invocation.policy.FollowSymlinks).WithExclude(req.Exclude).CheckPath(filepath.ToSlash(rel))
		if checkErr != nil {
			return nil, checkErr
		}
		if !allowed {
			return nil, fmt.Errorf("selected path is excluded or outside project root: %s", logicalPath)
		}
		identityPath = logicalPath
	}

	// Determine file type
	var fileType discovery.FileType
	if req.TypeOverride != "" {
		fileType, err = discovery.ParseFileType(req.TypeOverride)
		if err != nil {
			return nil, err
		}
	} else {
		fileType, err = discovery.DetectFileType(identityPath, rootPath)
		if err != nil {
			return nil, err
		}
	}

	// Read file contents (bounded regular file)
	contents, info, err := discovery.ReadRegularFileBounded(absPath, discovery.MaxComponentFileBytes)
	if err != nil {
		return nil, fmt.Errorf("cannot read file %s: %w", absPath, err)
	}

	// Compute relative path for display
	relPath, err := filepath.Rel(rootPath, identityPath)
	if err != nil {
		relPath = filepath.Base(identityPath)
	}
	relPath = filepath.ToSlash(relPath) // Normalize for display

	file := discovery.File{
		Path:     absPath,
		RelPath:  relPath,
		Size:     info.Size(),
		Type:     fileType,
		Contents: string(contents),
	}

	// Schema load is shared only within a LintFiles invocation. Each file still
	// receives its own warning when that load fails. An intentional skip
	// (schemas.enabled=false) leaves the validator nil without a warning;
	// extension load failures fail context creation with the file named.
	var validator *cue.Validator
	var warnings []cue.ValidationError
	switch {
	case req.SkipSchemaValidation:
		// Intentional skip: Go-based checks still run.
	case req.invocation != nil:
		schema := req.invocation.cueValidator(rootPath)
		if schema.extensionErr != nil {
			return nil, fmt.Errorf("load schema extensions: %w", schema.extensionErr)
		}
		validator = schema.validator
		if schemaErr := schema.schemaErr; schemaErr != nil {
			warnings = append(warnings, cue.ValidationError{
				File:     relPath,
				Message:  fmt.Sprintf("CUE schemas not loaded, using Go validation: %v", schemaErr),
				Severity: cue.SeverityWarning,
				Source:   cue.SourceCClintObserve,
			})
		}
	default:
		validator = cue.NewValidator()
		if schemaErr := validator.LoadSchemas(); schemaErr != nil {
			warnings = append(warnings, cue.ValidationError{
				File:     relPath,
				Message:  fmt.Sprintf("CUE schemas not loaded, using Go validation: %v", schemaErr),
				Severity: cue.SeverityWarning,
				Source:   cue.SourceCClintObserve,
			})
		} else if len(req.SchemaExtensions) > 0 {
			if err := validator.LoadExtensions(rootPath, req.SchemaExtensions); err != nil {
				return nil, fmt.Errorf("load schema extensions: %w", err)
			}
		}
	}

	return &SingleFileLinterContext{
		RootPath:       rootPath,
		File:           file,
		Quiet:          req.Quiet,
		Verbose:        req.Verbose,
		Validator:      validator,
		Warnings:       warnings,
		discoveryCache: req.DiscoveryCache,
		invocation:     req.invocation,
		Exclude:        slices.Clone(req.Exclude),
	}, nil
}

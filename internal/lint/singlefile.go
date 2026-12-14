// Package cli provides single-file linting capabilities for cclint.
//
// This file implements the single-file linting mode, which allows users to
// lint individual files directly (e.g., `cclint ./agents/my-agent.md`)
// rather than running discovery across all component types.
//
// # Design Principles
//
//   - Unambiguous CLI: File paths clearly distinguished from subcommands
//   - Pattern-based type detection: Uses glob matching for reliability
//   - Fail-fast with clear errors: Every edge case has an actionable message
//   - Cross-file aware: Validates outgoing refs, skips orphan detection
//   - Reuses existing validation: Same logic as batch mode
//
// # Usage
//
//	// Lint a single file
//	summary, err := LintSingleFile("./agents/my-agent.md", "", false, false)
//
//	// Lint multiple files
//	summary, err := LintFiles([]string{"a.md", "b.md"}, "", "", false, false, false, nil)
package lint

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/dotcommander/cclint/internal/crossfile"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
)

// SingleFileLinterContext holds state for single-file linting operations.
//
// Unlike LinterContext which discovers all files upfront, this context
// is optimized for linting individual files. Cross-file validation
// is lazy-loaded only when needed.
type SingleFileLinterContext struct {
	RootPath  string
	File      discovery.File
	Quiet     bool
	Verbose   bool
	Validator *cue.Validator
	Warnings  []cue.ValidationError

	// Lazy-loaded for cross-file validation
	crossValidator *crossfile.CrossFileValidator
	crossLoaded    bool
	crossLoadErr   error

	// LintFiles shares invocation state across its selected files.
	discoveryCache *DiscoveryCache
	invocation     *singleFileInvocation
	Exclude        []string
}

// SingleFileRequest groups the inputs needed for a single-file lint run.
type SingleFileRequest struct {
	FilePath       string
	RootPath       string
	TypeOverride   string
	Quiet          bool
	Verbose        bool
	DiscoveryCache *DiscoveryCache
	// SkipSchemaValidation leaves the context without a CUE validator
	// (schemas.enabled=false); SchemaExtensions are unified with the embedded
	// schemas before validation runs.
	SkipSchemaValidation bool
	SchemaExtensions     map[string]any
	Exclude              []string
	invocation           *singleFileInvocation
	gitSelection         bool
	explicitOverride     bool
}

// EnsureCrossFileValidator lazy-loads the cross-file validator.
//
// This discovers agents, commands and skills to build the indexes needed
// for cross-file validation (agent→skill, command→agent, etc.).
// The result is cached for subsequent calls.
//
// LintFiles shares discovery and reference indexes per root for one invocation.
// Standalone callers can optionally share discovery through DiscoveryCache.
//
// Returns nil on discovery failure. The caller reports crossLoadErr.
func (ctx *SingleFileLinterContext) EnsureCrossFileValidator() *crossfile.CrossFileValidator {
	if ctx.crossLoaded {
		return ctx.crossValidator
	}

	if ctx.invocation != nil {
		ctx.crossValidator, ctx.crossLoadErr = ctx.invocation.crossFileValidator(ctx.RootPath)
		ctx.crossLoaded = true
		return ctx.crossValidator
	}

	// Use shared cache if available, otherwise discover directly
	var files []discovery.File
	var err error
	if ctx.discoveryCache != nil {
		files, err = ctx.discoveryCache.Get(ctx.RootPath)
	} else {
		discoverer := discovery.NewFileDiscovery(ctx.RootPath, false)
		files, err = discoverer.DiscoverFilesOfTypes(referenceTypes())
	}

	if err == nil {
		ctx.crossValidator = crossfile.NewCrossFileValidator(files, ctx.RootPath)
	} else {
		ctx.crossLoadErr = err
	}
	ctx.crossLoaded = true

	return ctx.crossValidator
}

// LintSingleFile lints a single file and returns a summary.
//
// This is the main entry point for single-file linting. It:
//  1. Creates a SingleFileLinterContext with full validation
//  2. Routes to the appropriate type-specific linter
//  3. Returns a LintSummary compatible with existing output formatters
//
// Parameters:
//   - filePath: Path to the file (absolute or relative)
//   - rootPath: Project root (empty to auto-detect)
//   - typeOverride: Force component type (empty to auto-detect)
//   - quiet: Suppress non-essential output
//   - verbose: Enable verbose output
//
// Returns a summary and error; it does not exit. The CLI uses exit code 1 for
// invocation errors or results meeting its --fail-on threshold, and 0 otherwise.
func LintSingleFile(filePath, rootPath, typeOverride string, quiet, verbose bool) (*LintSummary, error) {
	inputs := LinterOptions{}.inputsOrDefault()
	summary, err := lintSingleFileRequest(SingleFileRequest{
		invocation: &singleFileInvocation{
			inputs: inputs,
			policy: crossfile.ReferencePolicy{ObserveInput: inputs.add},
		},
		explicitOverride: typeOverride != "",
		FilePath:         filePath,
		RootPath:         rootPath,
		TypeOverride:     typeOverride,
		Quiet:            quiet,
		Verbose:          verbose,
	})
	return summary, errors.Join(err, inputs.scanFailure())
}

// lintSingleFileRequest is the internal implementation of LintSingleFile.
func lintSingleFileRequest(req SingleFileRequest) (*LintSummary, error) {
	ctx, err := newSingleFileLinterContext(req)
	if err != nil {
		return nil, err
	}

	summary := &LintSummary{
		ProjectRoot: ctx.RootPath,
		TotalFiles:  1,
		StartTime:   time.Now(),
	}

	entry, ok := LinterForType(ctx.File.Type)
	if !ok {
		return nil, fmt.Errorf("unsupported file type: %s", ctx.File.Type.String())
	}
	linter := entry.New(ctx.RootPath)
	if req.invocation != nil {
		summary.inputs = req.invocation.inputs
	}
	var deleted map[string]bool
	if req.invocation != nil {
		deleted = req.invocation.policy.DeletedReferences
	}
	observeDependencies(linter, summary.inputs, ctx.Exclude, deleted)
	result := lintComponent(ctx, linter)
	result.typeOverride = req.explicitOverride || (req.invocation == nil && req.TypeOverride != "")
	if ctx.crossLoadErr != nil {
		summary.operationalErr = fmt.Errorf("%s: cross-file discovery: %w", ctx.File.RelPath, ctx.crossLoadErr)
	}
	result.Warnings = append(result.Warnings, ctx.Warnings...)
	result.Success = len(result.Errors) == 0

	// Update summary
	applyResultToSummary(summary, result)
	summary.Results = []LintResult{result}
	summary.Duration = time.Since(summary.StartTime).Milliseconds()

	return summary, nil
}

// LintFiles lints multiple files and returns a combined summary.
//
// Each file is validated independently; failures for one file do not
// prevent linting of other files. The summary aggregates all results.
//
// Parameters:
//   - filePaths: Paths to files (absolute or relative)
//   - rootPath: Project root (empty to auto-detect per file)
//   - typeOverride: Force component type (empty to auto-detect)
//   - quiet: Suppress non-essential output
//   - verbose: Enable verbose output
//   - skipSchemaValidation: skip CUE schema validation (schemas.enabled=false)
//   - schemaExtensions: CUE extension files unified with the embedded schemas
func LintFiles(filePaths []string, rootPath, typeOverride string, quiet, verbose bool, skipSchemaValidation bool, schemaExtensions map[string]any) (*LintSummary, error) {
	return LintFilesWithOptions(filePaths, rootPath, typeOverride, LinterOptions{
		Quiet: quiet, Verbose: verbose, SkipSchemaValidation: skipSchemaValidation, SchemaExtensions: schemaExtensions,
	})
}

// LintFilesWithOptions uses the same reference discovery policy as batch lint.
func LintFilesWithOptions(filePaths []string, rootPath, typeOverride string, opts LinterOptions) (*LintSummary, error) {
	if len(filePaths) == 0 {
		return nil, fmt.Errorf("no files specified")
	}

	expanded, err := expandDirectoriesWithPolicy(filePaths, rootPath, typeOverride, opts.Exclude, opts.FollowSymlinks)
	if err != nil {
		return nil, err
	}
	if len(expanded) == 0 {
		return nil, fmt.Errorf("no lintable files found")
	}

	inputs := opts.inputsOrDefault()
	summary := &LintSummary{
		StartTime: time.Now(),
		inputs:    inputs,
	}

	// Discovery, reference indexes and extended schemas are scoped by root.
	invocation := &singleFileInvocation{
		inputs:           inputs,
		policy:           crossfile.ReferencePolicy{Exclude: opts.Exclude, FollowSymlinks: opts.FollowSymlinks, ObserveInput: inputs.add, DeletedReferences: opts.DeletedReferences},
		skipSchema:       opts.SkipSchemaValidation,
		schemaExtensions: opts.SchemaExtensions,
	}

	var roots selectedRoots

	for _, fh := range expanded {
		// Use per-file type hint if available, otherwise the global typeOverride
		effectiveType := typeOverride
		if fh.TypeHint != "" {
			effectiveType = fh.TypeHint
		}
		result, err := lintSingleFileRequest(SingleFileRequest{
			FilePath:             fh.Path,
			RootPath:             rootPath,
			TypeOverride:         effectiveType,
			Quiet:                opts.Quiet,
			Verbose:              opts.Verbose,
			SkipSchemaValidation: opts.SkipSchemaValidation,
			SchemaExtensions:     opts.SchemaExtensions,
			Exclude:              opts.Exclude,
			invocation:           invocation,
			gitSelection:         opts.GitSelection,
			explicitOverride:     typeOverride != "",
		})
		if err != nil {
			roots.recordFailure(rootPath, fh.Path)
			name := fh.Path
			if opts.GitSelection {
				if rel, relErr := filepath.Rel(rootPath, name); relErr == nil && filepath.IsLocal(rel) {
					name = filepath.ToSlash(rel)
				}
			}
			summary.operationalErr = errors.Join(summary.operationalErr, fmt.Errorf("%s: %w", name, err))
			summary.Results = append(summary.Results, LintResult{
				File:    name,
				Type:    "unknown",
				Success: false,
				Errors: []cue.ValidationError{{
					File:     name,
					Message:  err.Error(),
					Severity: cue.SeverityError,
				}},
			})
			summary.TotalFiles++
			summary.FailedFiles++
			summary.TotalErrors++
			continue
		}

		if result.operationalErr != nil {
			summary.operationalErr = errors.Join(summary.operationalErr, result.operationalErr)
		}
		roots.record(result.ProjectRoot)

		// Merge results — lintSingleFileRequest always produces exactly one result
		summary.TotalFiles += result.TotalFiles
		applyResultToSummary(summary, result.Results[0])
		summary.Results = append(summary.Results, result.Results...)
	}

	roots.apply(summary)
	summary.Duration = time.Since(summary.StartTime).Milliseconds()

	return summary, inputs.scanFailure()
}

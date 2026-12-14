// Package cli provides generic linting infrastructure for cclint.
//
// This file implements the Generic Single-File Linter and Generic Batch Linter
// patterns, extracting common logic from the six component-specific linters.
//
// # Design Principles
//
//   - Interface-driven: ComponentLinter interface for type-specific logic
//   - DRY: Common linting logic extracted to lintComponent()
//   - Extensible: New component types only need to implement ComponentLinter
//   - ISP-compliant: Core interface is minimal; optional behaviors via separate interfaces
package lint

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/dotcommander/cclint/internal/crossfile"
	"github.com/dotcommander/cclint/internal/cue"
	"github.com/dotcommander/cclint/internal/discovery"
	"github.com/dotcommander/cclint/internal/scoring"
	"github.com/dotcommander/cclint/internal/textutil"
)

// =============================================================================
// Interface Segregation: Core interface + optional capability interfaces
// =============================================================================

// ComponentLinter defines the minimal interface for type-specific linting logic.
// Each component type (agent, command, skill, etc.) implements this interface.
//
// For optional behaviors (scoring, improvements, cross-file validation), implement
// the corresponding capability interface (Scorable, Improvable, CrossFileValidatable).
type ComponentLinter interface {
	// Type returns the component type name (e.g., "agent", "command")
	Type() string

	// FileType returns the discovery.FileType for filtering
	FileType() discovery.FileType

	// ParseContent parses the file content and returns frontmatter data and body.
	// For JSON files, body may be empty.
	ParseContent(contents string) (data map[string]any, body string, err error)

	// ValidateCUE runs CUE schema validation if applicable.
	// Returns nil if CUE validation is not used for this type.
	ValidateCUE(validator *cue.Validator, data map[string]any) ([]cue.ValidationError, error)

	// ValidateSpecific runs component-specific validation rules.
	ValidateSpecific(data map[string]any, filePath, contents string) []cue.ValidationError
}

// PreValidator is an optional interface for linters that need pre-validation checks.
// Implement this for components with special filename requirements or empty content checks.
type PreValidator interface {
	// PreValidate runs any pre-validation checks (e.g., filename, empty content).
	// Returns errors that should abort further validation.
	PreValidate(filePath, contents string) []cue.ValidationError
}

// BestPracticeValidator is an optional interface for linters with best practice checks.
type BestPracticeValidator interface {
	// ValidateBestPractices runs best practice checks beyond basic validation.
	ValidateBestPractices(filePath, contents string, data map[string]any) []cue.ValidationError
}

// CrossFileValidatable is an optional interface for linters that validate cross-file references.
type CrossFileValidatable interface {
	// ValidateCrossFile runs cross-file validation (e.g., agent→skill references).
	ValidateCrossFile(crossValidator *crossfile.CrossFileValidator, filePath, contents string, data map[string]any) []cue.ValidationError
}

// Scorable is an optional interface for linters that provide quality scores.
type Scorable interface {
	// Score returns the quality score for the component.
	Score(contents string, data map[string]any, body string) *scoring.QualityScore
}

// Improvable is an optional interface for linters that provide improvement recommendations.
type Improvable interface {
	// GetImprovements returns improvement recommendations with point values.
	GetImprovements(contents string, data map[string]any) []textutil.ImprovementRecommendation
}

// PostProcessable is an optional interface for linters needing result post-processing.
type PostProcessable interface {
	// PostProcess allows type-specific post-processing of results.
	PostProcess(result *LintResult)
}

// lintFileCore contains the shared linting logic for both single-file and batch modes.
// It validates a file using the provided ComponentLinter and returns the result.
// crossValidator may be nil if cross-file validation should be skipped.
func lintFileCore(filePath, contents string, linter ComponentLinter, validator *cue.Validator, crossValidator *crossfile.CrossFileValidator) LintResult {
	result := LintResult{
		File:    filePath,
		Type:    linter.Type(),
		Success: true,
	}

	// Pre-validation checks (filename, empty content, etc.) - optional capability
	if shouldAbort := runPreValidation(&result, filePath, contents, linter); shouldAbort {
		return result
	}

	// Parse content
	data, body, parseErr := linter.ParseContent(contents)
	if parseErr != nil {
		result.Errors = append(result.Errors, cue.ValidationError{
			File:     filePath,
			Message:  parseErr.Error(),
			Severity: cue.SeverityError,
		})
		result.Success = false
		return result
	}

	// Check for swallowed frontmatter fields (block scalar absorbed siblings)
	swallowedWarnings := DetectSwallowedFields(contents, filePath, linter.Type())
	categorizeIssues(&result, swallowedWarnings)

	// Run all validation steps
	runCUEValidation(&result, filePath, linter, validator, data)
	runComponentSpecificValidation(&result, linter, data, filePath, contents)
	runBestPracticeValidation(&result, linter, filePath, contents, data)
	runCrossFileValidation(crossFileValidationParams{
		result:         &result,
		linter:         linter,
		crossValidator: crossValidator,
		filePath:       filePath,
		contents:       contents,
		data:           data,
	})

	// Secrets detection (common to all types)
	secretWarnings := textutil.DetectSecrets(contents, filePath)
	result.Warnings = append(result.Warnings, secretWarnings...)

	// Quality scoring - optional capability
	if sc, ok := linter.(Scorable); ok {
		if score := sc.Score(contents, data, body); score != nil {
			result.Quality = score
		}
	}
	capScoreForLoadBlocking(&result)

	// Improvement recommendations - optional capability
	if imp, ok := linter.(Improvable); ok {
		if improvements := imp.GetImprovements(contents, data); improvements != nil {
			result.Improvements = improvements
		}
	}

	// Allow type-specific post-processing - optional capability
	if pp, ok := linter.(PostProcessable); ok {
		pp.PostProcess(&result)
	}

	result.Success = len(result.Errors) == 0
	return result
}

// loadBlockingScoreCap is the maximum Overall quality score for a component
// carrying a load-blocking error. 59 lands in tier C: a component Claude Code
// refuses to load cannot score into a passing tier (B starts at 70).
const loadBlockingScoreCap = 59

// capScoreForLoadBlocking caps result.Quality.Overall at loadBlockingScoreCap
// when any collected issue is load-blocking (Claude Code will not load the
// component, so a high tier would misrepresent it) and recomputes the tier.
// Results without a score or without such an issue are left untouched. Paths
// that abort before scoring never reach this helper and stay score-less.
func capScoreForLoadBlocking(result *LintResult) {
	if result.Quality == nil || !hasLoadBlockingIssue(result) {
		return
	}
	result.Quality.Overall = min(result.Quality.Overall, loadBlockingScoreCap)
	result.Quality.Tier = scoring.TierFromScore(result.Quality.Overall)
}

// hasLoadBlockingIssue reports whether any issue collected on result is
// load-blocking. Producers currently set LoadBlocking only on SeverityError
// issues (which categorize into Errors), but every issue collection is
// scanned so a future producer on another severity still takes effect.
func hasLoadBlockingIssue(result *LintResult) bool {
	for _, issues := range [][]cue.ValidationError{result.Errors, result.Warnings, result.Suggestions} {
		for _, issue := range issues {
			if issue.LoadBlocking {
				return true
			}
		}
	}
	return false
}

// runPreValidation runs pre-validation checks and returns true if validation should abort.
func runPreValidation(result *LintResult, filePath, contents string, linter ComponentLinter) bool {
	pv, ok := linter.(PreValidator)
	if !ok {
		return false
	}

	preErrors := pv.PreValidate(filePath, contents)
	if len(preErrors) == 0 {
		return false
	}

	categorizeIssues(result, preErrors)

	// Check if any are fatal (should abort further validation). The Abort
	// flag is the typed contract — producers set it on errors that must
	// short-circuit downstream checks (e.g. empty-file errors that would
	// generate noise from CUE/cross-file validators).
	for _, e := range preErrors {
		if e.Severity == cue.SeverityError && e.Abort {
			result.Success = len(result.Errors) == 0
			return true
		}
	}
	return false
}

// runCUEValidation runs CUE schema validation.
func runCUEValidation(result *LintResult, filePath string, linter ComponentLinter, validator *cue.Validator, data map[string]any) {
	// Nil validator means schema validation was intentionally skipped
	// (schemas.enabled=false); implementations dereference the validator.
	if validator == nil {
		return
	}
	cueErrors, cueErr := linter.ValidateCUE(validator, data)
	if cueErr != nil {
		result.Errors = append(result.Errors, cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("Validation error: %v", cueErr),
			Severity: cue.SeverityError,
		})
	} else if cueErrors != nil {
		for i := range cueErrors {
			cueErrors[i].File = filePath
		}
		categorizeIssues(result, cueErrors)
	}
}

// runComponentSpecificValidation runs component-specific validation rules.
func runComponentSpecificValidation(result *LintResult, linter ComponentLinter, data map[string]any, filePath, contents string) {
	specificErrors := linter.ValidateSpecific(data, filePath, contents)
	categorizeIssues(result, specificErrors)
}

// runBestPracticeValidation runs best practice checks.
func runBestPracticeValidation(result *LintResult, linter ComponentLinter, filePath, contents string, data map[string]any) {
	bpv, ok := linter.(BestPracticeValidator)
	if !ok {
		return
	}

	if bpIssues := bpv.ValidateBestPractices(filePath, contents, data); bpIssues != nil {
		categorizeIssues(result, bpIssues)
	}
}

// crossFileValidationParams groups parameters for cross-file validation.
type crossFileValidationParams struct {
	result         *LintResult
	linter         ComponentLinter
	crossValidator *crossfile.CrossFileValidator
	filePath       string
	contents       string
	data           map[string]any
}

// runCrossFileValidation runs cross-file validation checks.
func runCrossFileValidation(params crossFileValidationParams) {
	if params.crossValidator == nil {
		return
	}

	cfv, ok := params.linter.(CrossFileValidatable)
	if !ok {
		return
	}

	if crossErrors := cfv.ValidateCrossFile(params.crossValidator, params.filePath, params.contents, params.data); crossErrors != nil {
		categorizeIssues(params.result, crossErrors)
	}
}

// categorizeIssues distributes validation issues into errors, warnings, or suggestions.
func categorizeIssues(result *LintResult, issues []cue.ValidationError) {
	for _, issue := range issues {
		switch issue.Severity {
		case cue.SeveritySuggestion:
			result.Suggestions = append(result.Suggestions, issue)
		case cue.SeverityInfo:
			result.Suggestions = append(result.Suggestions, issue)
		case cue.SeverityWarning:
			result.Warnings = append(result.Warnings, issue)
		default:
			result.Errors = append(result.Errors, issue)
		}
	}
}

// lintComponent is the generic single-file linting function.
// It orchestrates the linting pipeline using a ComponentLinter.
func lintComponent(ctx *SingleFileLinterContext, linter ComponentLinter) LintResult {
	if _, ok := linter.(CrossFileValidatable); !ok {
		return lintFileCore(ctx.File.RelPath, ctx.File.Contents, linter, ctx.Validator, nil)
	}
	crossValidator := ctx.EnsureCrossFileValidator()
	result := lintFileCore(ctx.File.RelPath, ctx.File.Contents, linter, ctx.Validator, crossValidator)

	// Discovery failures are operational errors attributed to the selected file.
	if crossValidator == nil {
		message := "Cross-file validation skipped (could not discover project files)"
		if ctx.crossLoadErr != nil {
			message = fmt.Sprintf("Cross-file validation skipped: %v", ctx.crossLoadErr)
		}
		result.Errors = append(result.Errors, cue.ValidationError{
			File:     ctx.File.RelPath,
			Message:  message,
			Severity: cue.SeverityError,
			Source:   cue.SourceCClintObserve,
		})
	}

	return result
}

// BatchPostProcessor is an optional interface for post-processing batch results.
// Component linters can implement this for operations like cycle detection.
type BatchPostProcessor interface {
	PostProcessBatch(ctx *LinterContext, summary *LintSummary)
}

// lintBatch is the generic batch linting function.
// It orchestrates batch linting using a ComponentLinter.
func lintBatch(ctx *LinterContext, linter ComponentLinter) *LintSummary {
	observeDependencies(linter, ctx.inputs, ctx.Exclude, ctx.deletedReferences)
	files := ctx.FilterFilesByType(linter.FileType())
	summary := ctx.NewSummary(len(files))
	summary.ComponentType = linter.Type()

	var results []LintResult
	if ctx.Parallel && ctx.Concurrency > 1 && len(files) > 1 {
		results = lintBatchParallel(ctx, files, linter)
	} else {
		results = make([]LintResult, 0, len(files))
		for _, file := range files {
			results = append(results, lintBatchFile(ctx, file, linter))
		}
	}

	// Apply in input order so parallel runs produce identical summaries.
	for _, result := range results {
		applyResultToSummary(summary, result)

		summary.Results = append(summary.Results, result)
	}

	// Call post-processor if the linter implements it
	if pp, ok := linter.(BatchPostProcessor); ok {
		pp.PostProcessBatch(ctx, summary)
	}

	if err := ctx.inputs.scanFailure(); err != nil {
		summary.operationalErr = errors.Join(summary.operationalErr, err)
	}
	recalculateTotals(summary)
	return summary
}

// lintBatchFile lints a single file in batch mode.
// Delegates to lintFileCore for the actual validation logic.
func lintBatchFile(ctx *LinterContext, file discovery.File, linter ComponentLinter) LintResult {
	return lintFileCore(file.RelPath, file.Contents, linter, ctx.Validator, ctx.CrossValidator)
}

// =============================================================================
// Shared Utility Functions
// =============================================================================

// semverPattern is the compiled regex for semver validation.
// Extracted to avoid recompilation on each call.
var semverPattern = regexp.MustCompile(`^\d+\.\d+\.\d+(-[a-zA-Z0-9.-]+)?(\+[a-zA-Z0-9.-]+)?$`)

// ValidateSemver checks if a version string follows semver format.
// Returns nil if valid, or a ValidationError if invalid.
func ValidateSemver(version, filePath string, line int) *cue.ValidationError {
	if !semverPattern.MatchString(version) {
		return &cue.ValidationError{
			File:     filePath,
			Message:  fmt.Sprintf("Version '%s' should follow semver format (e.g., '1.0.0')", version),
			Severity: cue.SeverityWarning,
			Source:   cue.SourceCClintObserve,
			Line:     line,
		}
	}
	return nil
}

// parseFrontmatter parses YAML frontmatter from markdown content.
// Returns (data, body, error).
func parseFrontmatter(contents string) (map[string]any, string, error) {
	fm, err := textutil.ParseYAMLFrontmatter(contents)
	if err != nil {
		return nil, "", fmt.Errorf("error parsing frontmatter: %v", err)
	}
	return fm.Data, fm.Body, nil
}

// parseJSONContent parses JSON content into a map.
// Returns (data, "", error) - body is empty for JSON.
func parseJSONContent(contents string) (map[string]any, string, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(contents), &data); err != nil {
		return nil, "", fmt.Errorf("invalid JSON: %v", err)
	}
	return data, "", nil
}
